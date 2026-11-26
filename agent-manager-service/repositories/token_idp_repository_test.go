//go:build integration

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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wso2/agent-manager/agent-manager-service/db"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/httpx"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

func registeringTokenIdp(ouID, handle string) *models.TokenIdp {
	return &models.TokenIdp{
		OUID: ouID, Handle: handle, DisplayName: "Registering " + handle, Enabled: true, DriverType: "thunderid",
		Config: models.TokenIdpConfig{
			TokenEndpoint:        "https://idp.example.com/oauth2/token",
			RegistrationEndpoint: "https://idp.example.com/oauth2/register",
			AuthMethod:           "client_credentials", ClientID: "admin", Scopes: []string{"dcr"},
		},
		Secret: "secret-1",
	}
}

func TestTokenIdpRepositoryLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := NewTokenIdpRepository(db.GetDB(), testSecrets(t))
	ouID := newOrg(t)

	idp := registeringTokenIdp(ouID, "thunder")
	require.NoError(t, repo.Create(ctx, idp))
	require.NotNil(t, idp.SecretID, "the credential is kept in the secrets table")

	provision := &models.TokenIdp{
		OUID: ouID, Handle: "imported", DisplayName: "Imported", Enabled: true,
		DriverType: models.TokenIdpDriverProvision, Config: models.TokenIdpConfig{TokenEndpoint: "https://other.example.com/token"},
	}
	require.NoError(t, repo.Create(ctx, provision))
	assert.Nil(t, provision.SecretID)

	// More than one per organization, and the handle is unique within it.
	list, err := repo.List(ctx, ouID)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.ErrorIs(t, repo.Create(ctx, registeringTokenIdp(ouID, "thunder")), utils.ErrTokenIdpHandleTaken)
	// The same handle is free in another organization.
	other := registeringTokenIdp(newOrg(t), "thunder")
	require.NoError(t, repo.Create(ctx, other))
	t.Cleanup(func() { assert.NoError(t, repo.Delete(ctx, other.OUID, other.ID)) })

	// Reads never carry the credential, except GetWithSecret.
	got, err := repo.GetByHandle(ctx, ouID, "thunder")
	require.NoError(t, err)
	assert.Empty(t, got.Secret)
	assert.Equal(t, idp.Config, got.Config, "the configuration round-trips through the JSON column")
	withSecret, err := repo.GetWithSecret(ctx, ouID, "thunder")
	require.NoError(t, err)
	assert.Equal(t, "secret-1", withSecret.Secret)

	// An update without a new secret keeps it; one with a new secret replaces it in place.
	got.Enabled = false
	require.NoError(t, repo.Update(ctx, got))
	withSecret, err = repo.GetWithSecret(ctx, ouID, "thunder")
	require.NoError(t, err)
	assert.False(t, withSecret.Enabled)
	assert.Equal(t, "secret-1", withSecret.Secret)
	secretID := *withSecret.SecretID

	withSecret.Secret = "secret-2"
	withSecret.Handle = "thunder-renamed"
	require.NoError(t, repo.Update(ctx, withSecret))
	rotated, err := repo.GetWithSecret(ctx, ouID, "thunder")
	require.NoError(t, err, "the handle is fixed at creation and not written")
	assert.Equal(t, "secret-2", rotated.Secret)
	assert.Equal(t, secretID, *rotated.SecretID, "the secret row is rewritten, not replaced")

	// A write based on a stale read is refused rather than undoing the newer one.
	stale := *got
	stale.DisplayName = "Stale"
	assert.ErrorIs(t, repo.Update(ctx, &stale), httpx.ErrConflict)

	// Delete removes the row and its credential.
	require.NoError(t, repo.Delete(ctx, ouID, idp.ID))
	var secrets int64
	require.NoError(t, db.GetDB().Model(&models.Secret{}).Where("id = ?", secretID).Count(&secrets).Error)
	assert.Zero(t, secrets)
	assert.ErrorIs(t, repo.Delete(ctx, ouID, idp.ID), utils.ErrTokenIdpNotFound)
	require.NoError(t, repo.Delete(ctx, ouID, provision.ID))
}
