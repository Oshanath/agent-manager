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
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

func TestOAuth2KeyRepositoryLifecycle(t *testing.T) {
	ctx := context.Background()
	idps := NewTokenIdpRepository(db.GetDB(), testSecrets(t))
	repo := NewOAuth2KeyRepository(db.GetDB(), testSecrets(t))
	ouID := newOrg(t)
	idp := registeringTokenIdp(ouID, "thunder")
	require.NoError(t, idps.Create(ctx, idp))

	key := &models.OAuth2Key{
		OUID: ouID, Handle: "orders", TokenIdpID: idp.ID, DisplayName: "Orders", ClientID: "client-1",
		Config: models.OAuth2KeyConfig{RegistrationClientURI: "https://idp.example.com/oauth2/register/client-1"},
		Secret: "registration-token-1",
	}
	require.NoError(t, repo.Create(ctx, key))
	require.NotNil(t, key.SecretID, "the registration token is kept in the secrets table")
	assert.ErrorIs(t, repo.Create(ctx, &models.OAuth2Key{OUID: ouID, Handle: "again", TokenIdpID: idp.ID, DisplayName: "Again", ClientID: "client-1"}),
		utils.ErrOAuth2KeyClientTaken, "a client is recorded once per token IdP")
	assert.ErrorIs(t, repo.Create(ctx, &models.OAuth2Key{OUID: ouID, Handle: "orders", TokenIdpID: idp.ID, DisplayName: "Orders 2", ClientID: "client-2"}),
		utils.ErrOAuth2KeyHandleTaken, "a name is used once per organization")

	// Reads carry the token IdP, and no token except GetWithSecret.
	list, err := repo.List(ctx, ouID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "thunder", list[0].TokenIdpHandle)
	assert.Equal(t, idp.DisplayName, list[0].TokenIdpName)
	assert.Equal(t, key.Config, list[0].Config)
	assert.Empty(t, list[0].Secret)
	got, err := repo.GetWithSecret(ctx, ouID, key.Handle)
	require.NoError(t, err)
	assert.Equal(t, "registration-token-1", got.Secret)
	_, err = repo.Get(ctx, newOrg(t), key.Handle)
	assert.ErrorIs(t, err, utils.ErrOAuth2KeyNotFound, "another organization cannot read it")

	// A token IdP with keys cannot be deleted.
	assert.ErrorIs(t, idps.Delete(ctx, ouID, idp.ID), utils.ErrTokenIdpHasOAuth2Keys)

	// A rotated token is rewritten; an empty one removes the secret.
	got.Secret = "registration-token-2"
	require.NoError(t, repo.SetRegistration(ctx, got))
	rotated, err := repo.GetWithSecret(ctx, ouID, key.Handle)
	require.NoError(t, err)
	assert.Equal(t, "registration-token-2", rotated.Secret)
	assert.Equal(t, *key.SecretID, *rotated.SecretID)
	rotated.Secret = ""
	require.NoError(t, repo.SetRegistration(ctx, rotated))
	cleared, err := repo.GetWithSecret(ctx, ouID, key.Handle)
	require.NoError(t, err)
	assert.Nil(t, cleared.SecretID)
	var secrets int64
	require.NoError(t, db.GetDB().Model(&models.Secret{}).Where("id = ?", *key.SecretID).Count(&secrets).Error)
	assert.Zero(t, secrets)

	require.NoError(t, repo.Delete(ctx, ouID, key.ID))
	assert.ErrorIs(t, repo.Delete(ctx, ouID, key.ID), utils.ErrOAuth2KeyNotFound)
	require.NoError(t, idps.Delete(ctx, ouID, idp.ID), "free to delete once its keys are gone")
}
