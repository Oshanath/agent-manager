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

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/dberr"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/dbx"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

// oauth2KeySecretOwner is the secrets.owner_kind of an OAuth2 key's registration access token.
const oauth2KeySecretOwner = "oauth2_key"

// OAuth2KeyRepository persists an organization's OAuth2 keys. Reads fill the key's token IdP handle
// and name, and leave Secret empty except GetWithSecret.
//
//go:generate moq -rm -fmt goimports -skip-ensure -pkg repomocks -out repomocks/oauth2_key_repository_mock.go . OAuth2KeyRepository:OAuth2KeyRepositoryMock
type OAuth2KeyRepository interface {
	// List returns the organization's OAuth2 keys, newest first.
	List(ctx context.Context, ouID string) ([]models.OAuth2Key, error)
	// Get returns the OAuth2 key with the given handle, or utils.ErrOAuth2KeyNotFound.
	Get(ctx context.Context, ouID, handle string) (*models.OAuth2Key, error)
	// GetWithSecret is Get with Secret loaded.
	GetWithSecret(ctx context.Context, ouID, handle string) (*models.OAuth2Key, error)
	// Create stores a new OAuth2 key and its Secret, if any. A handle already in use is
	// utils.ErrOAuth2KeyHandleTaken; a client already recorded for the token IdP is
	// utils.ErrOAuth2KeyClientTaken.
	Create(ctx context.Context, key *models.OAuth2Key) error
	// SetRegistration replaces the key's registration details and access token; an empty
	// Secret removes the stored token.
	SetRegistration(ctx context.Context, key *models.OAuth2Key) error
	// Delete removes the OAuth2 key and its stored token, or returns utils.ErrOAuth2KeyNotFound.
	Delete(ctx context.Context, ouID string, id uuid.UUID) error
}

type oauth2KeyRepository struct {
	db      *gorm.DB
	secrets *SecretStore
}

// NewOAuth2KeyRepository creates an OAuth2KeyRepository.
func NewOAuth2KeyRepository(db *gorm.DB, secrets *SecretStore) OAuth2KeyRepository {
	return &oauth2KeyRepository{db: db, secrets: secrets}
}

// withTokenIdp selects the keys with their token IdP's handle and name.
func (r *oauth2KeyRepository) withTokenIdp(ctx context.Context, ouID string) *gorm.DB {
	return r.db.WithContext(ctx).Table("oauth2_keys").
		Select("oauth2_keys.*, token_idps.handle AS token_idp_handle, token_idps.display_name AS token_idp_name").
		Joins("JOIN token_idps ON token_idps.org_id = oauth2_keys.org_id AND token_idps.id = oauth2_keys.token_idp_id").
		Where("oauth2_keys.org_id = ?", ouID)
}

func (r *oauth2KeyRepository) List(ctx context.Context, ouID string) ([]models.OAuth2Key, error) {
	keys := []models.OAuth2Key{}
	if err := r.withTokenIdp(ctx, ouID).Order("oauth2_keys.created_at DESC").Find(&keys).Error; err != nil {
		return nil, fmt.Errorf("failed to list OAuth2 keys: %w", err)
	}
	return keys, nil
}

func (r *oauth2KeyRepository) Get(ctx context.Context, ouID, handle string) (*models.OAuth2Key, error) {
	var key models.OAuth2Key
	err := r.withTokenIdp(ctx, ouID).Where("oauth2_keys.handle = ?", handle).Take(&key).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, utils.ErrOAuth2KeyNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get OAuth2 key %q: %w", handle, err)
	}
	return &key, nil
}

func (r *oauth2KeyRepository) GetWithSecret(ctx context.Context, ouID, handle string) (*models.OAuth2Key, error) {
	key, err := r.Get(ctx, ouID, handle)
	if err != nil {
		return nil, err
	}
	secret, err := r.secrets.Get(r.db.WithContext(ctx), key.SecretID)
	if err != nil {
		return nil, fmt.Errorf("read OAuth2 key registration token: %w", err)
	}
	key.Secret = secret
	return key, nil
}

func (r *oauth2KeyRepository) Create(ctx context.Context, key *models.OAuth2Key) error {
	now := dbx.Now()
	key.CreatedAt, key.UpdatedAt = now, now
	if key.ID == uuid.Nil {
		key.ID = NewID()
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		secretID, err := r.secrets.Put(tx, key.OUID, oauth2KeySecretOwner, key.ID, nil, key.Secret)
		if err != nil {
			return err
		}
		key.SecretID = secretID
		return tx.Create(key).Error
	})
	if dberr.IsDuplicateKey(err) {
		if _, getErr := r.Get(ctx, key.OUID, key.Handle); getErr == nil {
			return utils.ErrOAuth2KeyHandleTaken
		}
		return utils.ErrOAuth2KeyClientTaken
	}
	if err != nil {
		return fmt.Errorf("failed to create OAuth2 key %q: %w", key.Handle, err)
	}
	return nil
}

func (r *oauth2KeyRepository) SetRegistration(ctx context.Context, key *models.OAuth2Key) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var stored models.OAuth2Key
		err := tx.Where("org_id = ? AND id = ?", key.OUID, key.ID).Take(&stored).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return utils.ErrOAuth2KeyNotFound
		}
		if err != nil {
			return err
		}
		secretID, err := r.secrets.Put(tx, key.OUID, oauth2KeySecretOwner, key.ID, stored.SecretID, key.Secret)
		if err != nil {
			return err
		}
		key.SecretID, key.UpdatedAt = secretID, dbx.Now()
		if err := tx.Model(&models.OAuth2Key{}).Where("org_id = ? AND id = ?", key.OUID, key.ID).
			Select("config", "secret_id", "updated_at").UpdateColumns(key).Error; err != nil {
			return err
		}
		if secretID == nil {
			// After the row: its foreign key referred to the secret.
			return ReleaseSecret(tx, stored.SecretID)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to update the registration of OAuth2 key %q: %w", key.Handle, err)
	}
	return nil
}

func (r *oauth2KeyRepository) Delete(ctx context.Context, ouID string, id uuid.UUID) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var key models.OAuth2Key
		err := tx.Where("org_id = ? AND id = ?", ouID, id).Take(&key).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return utils.ErrOAuth2KeyNotFound
		}
		if err != nil {
			return err
		}
		if err := tx.Where("org_id = ? AND id = ?", ouID, id).Delete(&models.OAuth2Key{}).Error; err != nil {
			return err
		}
		// After the row: the key's foreign key refers to the secret.
		return ReleaseSecret(tx, key.SecretID)
	})
	if err != nil {
		return fmt.Errorf("failed to delete OAuth2 key %s: %w", id, err)
	}
	return nil
}
