// Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
//
// WSO2 LLC. licenses this file to you under the Apache License,
// Version 2.0 (the "License"); you may not use this file except
// in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/dberr"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/dbx"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/httpx"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

// tokenIdpSecretOwner is the secrets.owner_kind of a token IdP's provisioning credential.
const tokenIdpSecretOwner = "token_idp"

// TokenIdpRepository persists an organization's token IdPs. Reads leave Secret empty
// except GetWithSecret, so a credential is only in memory where a driver is built from it.
//
//go:generate moq -rm -fmt goimports -skip-ensure -pkg repomocks -out repomocks/token_idp_repository_mock.go . TokenIdpRepository:TokenIdpRepositoryMock
type TokenIdpRepository interface {
	// List returns the organization's token IdPs ordered by display name.
	List(ctx context.Context, ouID string) ([]models.TokenIdp, error)
	// GetByHandle returns the token IdP with the given handle, or utils.ErrTokenIdpNotFound.
	GetByHandle(ctx context.Context, ouID, handle string) (*models.TokenIdp, error)
	// GetWithSecret is GetByHandle with Secret loaded.
	GetWithSecret(ctx context.Context, ouID, handle string) (*models.TokenIdp, error)
	// Create stores a new token IdP and its Secret, if any. A taken handle is
	// utils.ErrTokenIdpHandleTaken.
	Create(ctx context.Context, idp *models.TokenIdp) error
	// Update writes idp's mutable fields; the handle and driver are fixed at creation. A non-empty
	// Secret replaces the stored credential; an empty one keeps it. Refused with httpx.ErrConflict
	// when the row changed since idp was read (idp.UpdatedAt is the revision read).
	Update(ctx context.Context, idp *models.TokenIdp) error
	// Delete removes the token IdP and its credential, or returns utils.ErrTokenIdpNotFound.
	Delete(ctx context.Context, ouID string, id uuid.UUID) error
}

type tokenIdpRepository struct {
	db      *gorm.DB
	secrets *SecretStore
}

// NewTokenIdpRepository creates a TokenIdpRepository.
func NewTokenIdpRepository(db *gorm.DB, secrets *SecretStore) TokenIdpRepository {
	return &tokenIdpRepository{db: db, secrets: secrets}
}

func (r *tokenIdpRepository) List(ctx context.Context, ouID string) ([]models.TokenIdp, error) {
	idps := []models.TokenIdp{}
	if err := r.db.WithContext(ctx).Where("org_id = ?", ouID).Order("display_name, handle").Find(&idps).Error; err != nil {
		return nil, fmt.Errorf("failed to list token IdPs: %w", err)
	}
	return idps, nil
}

func (r *tokenIdpRepository) GetByHandle(ctx context.Context, ouID, handle string) (*models.TokenIdp, error) {
	var idp models.TokenIdp
	err := r.db.WithContext(ctx).Where("org_id = ? AND handle = ?", ouID, handle).Take(&idp).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, utils.ErrTokenIdpNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get token IdP %q: %w", handle, err)
	}
	return &idp, nil
}

func (r *tokenIdpRepository) GetWithSecret(ctx context.Context, ouID, handle string) (*models.TokenIdp, error) {
	idp, err := r.GetByHandle(ctx, ouID, handle)
	if err != nil {
		return nil, err
	}
	secret, err := r.secrets.Get(r.db.WithContext(ctx), idp.SecretID)
	if err != nil {
		return nil, fmt.Errorf("read token IdP credential: %w", err)
	}
	idp.Secret = secret
	return idp, nil
}

func (r *tokenIdpRepository) Create(ctx context.Context, idp *models.TokenIdp) error {
	now := dbx.Now()
	idp.CreatedAt, idp.UpdatedAt = now, now
	if idp.ID == uuid.Nil {
		idp.ID = NewID()
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := EnsureOrg(ctx, tx, idp.OUID); err != nil {
			return err
		}
		secretID, err := r.secrets.Put(tx, idp.OUID, tokenIdpSecretOwner, idp.ID, nil, idp.Secret)
		if err != nil {
			return err
		}
		idp.SecretID = secretID
		return tx.Create(idp).Error
	})
	if dberr.IsDuplicateKey(err) {
		return utils.ErrTokenIdpHandleTaken
	}
	if err != nil {
		return fmt.Errorf("failed to create token IdP %q: %w", idp.Handle, err)
	}
	return nil
}

func (r *tokenIdpRepository) Update(ctx context.Context, idp *models.TokenIdp) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := dbx.LockRow(tx, "token_idps", "handle", "org_id = ? AND id = ?", idp.OUID, idp.ID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return utils.ErrTokenIdpNotFound
			}
			return err
		}
		var locked models.TokenIdp
		if err := tx.Where("org_id = ? AND id = ?", idp.OUID, idp.ID).Take(&locked).Error; err != nil {
			return err
		}
		// The caller read idp before this transaction; without this check its stale fields or secret
		// could undo a write made in between.
		if !locked.UpdatedAt.Equal(idp.UpdatedAt) {
			return fmt.Errorf("%w: token IdP changed; reload it before saving", httpx.ErrConflict)
		}
		idp.SecretID = locked.SecretID
		if idp.Secret != "" {
			secretID, err := r.secrets.Put(tx, idp.OUID, tokenIdpSecretOwner, idp.ID, locked.SecretID, idp.Secret)
			if err != nil {
				return err
			}
			idp.SecretID = secretID
		}
		// Advance the revision even for two writes in one clock tick, so the check above stays sound.
		idp.UpdatedAt = dbx.Now()
		if !idp.UpdatedAt.After(locked.UpdatedAt) {
			idp.UpdatedAt = locked.UpdatedAt.Add(time.Microsecond)
		}
		// handle and driver_type are fixed at creation and deliberately not written.
		return tx.Model(&models.TokenIdp{}).Where("org_id = ? AND id = ?", idp.OUID, idp.ID).
			Select("display_name", "enabled", "config", "secret_id", "updated_by", "updated_at").
			UpdateColumns(idp).Error
	})
	if err != nil {
		return fmt.Errorf("failed to update token IdP %q: %w", idp.Handle, err)
	}
	return nil
}

func (r *tokenIdpRepository) Delete(ctx context.Context, ouID string, id uuid.UUID) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var idp models.TokenIdp
		err := tx.Where("org_id = ? AND id = ?", ouID, id).Take(&idp).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return utils.ErrTokenIdpNotFound
		}
		if err != nil {
			return err
		}
		if err := tx.Where("org_id = ? AND id = ?", ouID, id).Delete(&models.TokenIdp{}).Error; err != nil {
			if dberr.IsForeignKeyViolation(err) {
				return utils.ErrTokenIdpHasOAuth2Keys
			}
			return err
		}
		// After the row: the token IdP's foreign key refers to the secret.
		return ReleaseSecret(tx, idp.SecretID)
	})
	if err != nil {
		return fmt.Errorf("failed to delete token IdP %s: %w", id, err)
	}
	return nil
}
