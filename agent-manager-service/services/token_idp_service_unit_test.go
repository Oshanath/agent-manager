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

package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wso2/agent-manager/agent-manager-service/clients/keymanager"
	"github.com/wso2/agent-manager/agent-manager-service/config"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/httpx"
	"github.com/wso2/agent-manager/agent-manager-service/repositories/repomocks"
	"github.com/wso2/agent-manager/agent-manager-service/spec"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

const tokenIdpTestOU = "01900000-0000-7000-8000-0000000000aa"

// tokenIdpTestRepo records what the service stores and serves it back.
func tokenIdpTestRepo(stored *models.TokenIdp) (*repomocks.TokenIdpRepositoryMock, *[]models.TokenIdp) {
	var writes []models.TokenIdp
	repo := &repomocks.TokenIdpRepositoryMock{
		CreateFunc: func(_ context.Context, idp *models.TokenIdp) error {
			idp.ID = uuid.Must(uuid.NewV7())
			idp.CreatedAt, idp.UpdatedAt = time.Now(), time.Now()
			if idp.Secret != "" {
				id := uuid.Must(uuid.NewV7())
				idp.SecretID = &id
			}
			writes = append(writes, *idp)
			return nil
		},
		UpdateFunc: func(_ context.Context, idp *models.TokenIdp) error {
			if idp.Secret != "" && idp.SecretID == nil {
				id := uuid.Must(uuid.NewV7())
				idp.SecretID = &id
			}
			writes = append(writes, *idp)
			return nil
		},
		GetByHandleFunc: func(_ context.Context, _, handle string) (*models.TokenIdp, error) {
			if stored == nil || stored.Handle != handle {
				return nil, utils.ErrTokenIdpNotFound
			}
			c := *stored
			return &c, nil
		},
		DeleteFunc: func(context.Context, string, uuid.UUID) error { return nil },
	}
	return repo, &writes
}

// newTokenIdpTestService builds the service. Tests not about the SSRF checks allow private
// endpoints, so example.com hosts are not resolved.
func newTokenIdpTestService(repo *repomocks.TokenIdpRepositoryMock, allowPrivate bool) TokenIdpService {
	return NewTokenIdpService(repo, config.Config{TokenIdpAllowPrivateEndpoints: allowPrivate}, discardLogger())
}

func ccProvisioning(typ string) *spec.TokenIdpProvisioning {
	return &spec.TokenIdpProvisioning{
		Type:                 typ,
		RegistrationEndpoint: "https://idp.example.com/oauth2/register",
		Auth: spec.TokenIdpProvisioningAuth{
			Method: keymanager.AuthClientCredentials, ClientId: strPtr("admin-client"), ClientSecret: strPtr("s3cret"),
			Scopes: []string{"internal_dcr_create", " ", "internal_dcr_create"},
		},
	}
}

// storedSpec is the spec of storedCC as its document reads it back, with provisioning to send.
func storedSpec(p *spec.TokenIdpProvisioning) *spec.TokenIdpSpec {
	return &spec.TokenIdpSpec{DisplayName: "Prod", TokenEndpoint: "https://idp.example.com/oauth2/token", Provisioning: p}
}

// storedCC is a registered client_credentials token IdP as the repository returns it.
func storedCC(typ string) *models.TokenIdp {
	secretID := uuid.Must(uuid.NewV7())
	return &models.TokenIdp{
		ID: uuid.Must(uuid.NewV7()), OUID: tokenIdpTestOU, Handle: "prod", DisplayName: "Prod", Enabled: true,
		DriverType: typ, SecretID: &secretID, UpdatedAt: time.Now(),
		Config: models.TokenIdpConfig{
			TokenEndpoint:        "https://idp.example.com/oauth2/token",
			RegistrationEndpoint: "https://idp.example.com/oauth2/register",
			AuthMethod:           keymanager.AuthClientCredentials, ClientID: "admin-client",
		},
	}
}

func TestTokenIdpCreateProvisionType(t *testing.T) {
	repo, writes := tokenIdpTestRepo(nil)
	svc := newTokenIdpTestService(repo, true)

	resp, err := svc.Create(auditableCtx(t), tokenIdpTestOU, "asgardeo", &spec.TokenIdpSpec{
		DisplayName: "  Asgardeo  ", TokenEndpoint: "https://api.asgardeo.io/t/acme/oauth2/token",
	})
	require.NoError(t, err)
	require.Len(t, *writes, 1)

	// No provisioning: the platform registers nothing, so there is no endpoint or credential to keep.
	stored := (*writes)[0]
	assert.Equal(t, models.TokenIdpDriverProvision, stored.DriverType)
	assert.Equal(t, models.TokenIdpConfig{TokenEndpoint: "https://api.asgardeo.io/t/acme/oauth2/token"}, stored.Config)
	assert.Empty(t, stored.Secret)
	assert.True(t, stored.Enabled, "enabled defaults to true")

	assert.Equal(t, utils.DocumentGroupVersion, resp.ApiVersion)
	assert.Equal(t, utils.KindTokenIdp, resp.Kind)
	assert.Equal(t, "asgardeo", resp.Metadata.Name)
	assert.Equal(t, "Asgardeo", resp.Spec.DisplayName)
	assert.Equal(t, models.TokenIdpDriverProvision, resp.Status.Type)
	assert.False(t, resp.Status.CanGenerateKeys)
	assert.Nil(t, resp.Spec.Provisioning)
}

func TestTokenIdpCreateKeepsSecretOutOfConfigAndResponse(t *testing.T) {
	repo, writes := tokenIdpTestRepo(nil)
	svc := newTokenIdpTestService(repo, true)

	resp, err := svc.Create(auditableCtx(t), tokenIdpTestOU, "thunder-prod", &spec.TokenIdpSpec{
		DisplayName: "ThunderID", TokenEndpoint: "https://idp.example.com/oauth2/token",
		Provisioning: ccProvisioning("thunderid"),
	})
	require.NoError(t, err)

	stored := (*writes)[0]
	assert.Equal(t, "s3cret", stored.Secret, "the credential goes to the repository, which seals it in the secret store")
	config, err := json.Marshal(stored.Config)
	require.NoError(t, err)
	assert.NotContains(t, string(config), "s3cret", "the secret never goes into the readable JSON")

	assert.Equal(t, "thunder-prod", resp.Metadata.Name)
	assert.Equal(t, "thunderid", resp.Status.Type)
	assert.True(t, resp.Status.CanGenerateKeys)
	assert.True(t, resp.Status.CredentialStored)
	require.NotNil(t, resp.Spec.Provisioning)
	assert.Equal(t, []string{"internal_dcr_create"}, resp.Spec.Provisioning.Auth.Scopes, "blank and repeated scopes are dropped")

	body, err := json.Marshal(resp)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "s3cret", "no secret in the response")
}

func TestTokenIdpCreateRejectsInvalidInput(t *testing.T) {
	strict, dev := false, true
	cases := []struct {
		name         string
		allowPrivate bool
		handle       string
		req          spec.TokenIdpSpec
	}{
		{"missing display name", dev, "x", spec.TokenIdpSpec{TokenEndpoint: "https://idp.example.com/token"}},
		{"missing token endpoint", dev, "x", spec.TokenIdpSpec{DisplayName: "x"}},
		{"http refused by default", strict, "x", spec.TokenIdpSpec{DisplayName: "x", TokenEndpoint: "http://idp.example.com/token"}},
		{"private literal refused by default", strict, "x", spec.TokenIdpSpec{DisplayName: "x", TokenEndpoint: "https://10.1.2.3/token"}},
		{"metadata literal refused by default", strict, "x", spec.TokenIdpSpec{DisplayName: "x", TokenEndpoint: "https://169.254.169.254/token"}},
		{"not a URL", dev, "x", spec.TokenIdpSpec{DisplayName: "x", TokenEndpoint: "ftp://idp.example.com/token"}},
		{"missing handle", dev, " ", spec.TokenIdpSpec{DisplayName: "x", TokenEndpoint: "https://idp.example.com/token"}},
		{"bad handle", dev, "has space", spec.TokenIdpSpec{DisplayName: "x", TokenEndpoint: "https://idp.example.com/token"}},
		{"reserved handle", dev, "types", spec.TokenIdpSpec{DisplayName: "x", TokenEndpoint: "https://idp.example.com/token"}},
		{"unknown driver", dev, "x", spec.TokenIdpSpec{DisplayName: "x", TokenEndpoint: "https://idp.example.com/token", Provisioning: ccProvisioning("okta")}},
		{"provision driver in a provisioning block", dev, "x", spec.TokenIdpSpec{DisplayName: "x", TokenEndpoint: "https://idp.example.com/token", Provisioning: ccProvisioning("provision")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, writes := tokenIdpTestRepo(nil)
			svc := newTokenIdpTestService(repo, tc.allowPrivate)
			_, err := svc.Create(auditableCtx(t), tokenIdpTestOU, tc.handle, &tc.req)
			require.Error(t, err)
			assert.NotNil(t, httpx.IsValidationError(err), "a 400, not a server error: %v", err)
			assert.Empty(t, *writes, "nothing is stored for a rejected request")
		})
	}
}

func TestTokenIdpEndpointRefusalsSayWhichRuleFailed(t *testing.T) {
	strict, dev := false, true
	for _, tc := range []struct {
		name, endpoint string
		allowPrivate   bool
		message        string
	}{
		{"not http", "ftp://idp.example.com/token", dev, "The tokenEndpoint field is not a usable URL: url must use http or https."},
		{"credentials in it", "https://u:p@idp.example.com/token", dev, "The tokenEndpoint field is not a usable URL: url must not include user information."},
		{"not a URL", "not a url", dev, "The tokenEndpoint field is not a usable URL: it is not an absolute URL."},
		{"http where https is required", "http://idp.example.com/token", strict, "The tokenEndpoint field must be an https URL."},
		{"a private address", "https://10.1.2.3/token", strict, "The tokenEndpoint field must be on a public address that resolves."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, _ := tokenIdpTestRepo(nil)
			_, err := newTokenIdpTestService(repo, tc.allowPrivate).Create(auditableCtx(t), tokenIdpTestOU, "x",
				&spec.TokenIdpSpec{DisplayName: "x", TokenEndpoint: tc.endpoint})
			validation := httpx.IsValidationError(err)
			require.NotNil(t, validation, "%v", err)
			assert.Equal(t, tc.message, validation.Message)
			assert.Empty(t, validation.Reason)
		})
	}
}

func TestTokenIdpCreateRejectsIncompleteCredential(t *testing.T) {
	repo, writes := tokenIdpTestRepo(nil)
	svc := newTokenIdpTestService(repo, true)

	p := ccProvisioning("thunderid")
	p.Auth.ClientSecret = nil
	_, err := svc.Create(auditableCtx(t), tokenIdpTestOU, "x", &spec.TokenIdpSpec{
		DisplayName: "x", TokenEndpoint: "https://idp.example.com/token", Provisioning: p,
	})
	require.Error(t, err)
	assert.Contains(t, httpx.IsValidationError(err).Message, "auth.clientSecret")

	p = ccProvisioning("thunderid")
	p.Auth = spec.TokenIdpProvisioningAuth{Method: keymanager.AuthAPIKey, ApiKey: strPtr("k"), HeaderName: strPtr("Bad Header")}
	_, err = svc.Create(auditableCtx(t), tokenIdpTestOU, "x", &spec.TokenIdpSpec{
		DisplayName: "x", TokenEndpoint: "https://idp.example.com/token", Provisioning: p,
	})
	require.Error(t, err)
	assert.NotNil(t, httpx.IsValidationError(err))
	assert.Empty(t, *writes)
}

func TestTokenIdpUpdateKeepsWhatItLeavesOut(t *testing.T) {
	existing := storedCC("thunderid")
	repo, writes := tokenIdpTestRepo(existing)
	svc := newTokenIdpTestService(repo, true)

	// Provisioning left out keeps the stored block, credential included.
	update := storedSpec(nil)
	update.Enabled = new(bool)
	resp, err := svc.Update(auditableCtx(t), tokenIdpTestOU, "prod", update)
	require.NoError(t, err)
	require.Len(t, *writes, 1)

	stored := (*writes)[0]
	assert.False(t, stored.Enabled)
	assert.Equal(t, existing.DisplayName, stored.DisplayName)
	assert.Equal(t, existing.Config, stored.Config)
	assert.Empty(t, stored.Secret, "no new secret: the stored one is kept")
	assert.Equal(t, existing.UpdatedAt, stored.UpdatedAt, "the revision read is what the repository checks against")
	assert.True(t, resp.Status.CredentialStored)
}

func TestTokenIdpUpdateKeepsSecretWhileMethodIsUnchanged(t *testing.T) {
	repo, writes := tokenIdpTestRepo(storedCC("thunderid"))
	svc := newTokenIdpTestService(repo, true)

	p := ccProvisioning("thunderid")
	p.Auth.ClientSecret = nil
	_, err := svc.Update(auditableCtx(t), tokenIdpTestOU, "prod", storedSpec(p))
	require.NoError(t, err)
	assert.Empty(t, (*writes)[0].Secret)

	// Switching method needs the new method's credential: the stored one belongs to the old method.
	p.Auth = spec.TokenIdpProvisioningAuth{Method: keymanager.AuthBasic, Username: strPtr("admin")}
	_, err = svc.Update(auditableCtx(t), tokenIdpTestOU, "prod", storedSpec(p))
	require.Error(t, err)
	assert.Contains(t, httpx.IsValidationError(err).Message, "auth.password")
}

func TestTokenIdpUpdateRefusesWhatIsFixedAtCreation(t *testing.T) {
	provision := &models.TokenIdp{
		ID: uuid.Must(uuid.NewV7()), OUID: tokenIdpTestOU, Handle: "imported", DisplayName: "Imported",
		DriverType: models.TokenIdpDriverProvision, Config: models.TokenIdpConfig{TokenEndpoint: "https://idp.example.com/token"},
	}
	cases := []struct {
		name     string
		existing *models.TokenIdp
		req      *spec.TokenIdpSpec
	}{
		{"driver change", storedCC("thunderid"), storedSpec(ccProvisioning("custom"))},
		{"provisioning added to a provision token IdP", provision, storedSpec(ccProvisioning("thunderid"))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, writes := tokenIdpTestRepo(tc.existing)
			svc := newTokenIdpTestService(repo, true)
			_, err := svc.Update(auditableCtx(t), tokenIdpTestOU, tc.existing.Handle, tc.req)
			require.Error(t, err)
			assert.ErrorIs(t, err, utils.ErrTokenIdpImmutable)
			assert.Nil(t, httpx.IsValidationError(err), "a conflict with the current state, not a malformed request")
			assert.Empty(t, *writes)
		})
	}

	// The unchanged type is accepted, so a read-modify-write round trip still works.
	repo, _ := tokenIdpTestRepo(storedCC("thunderid"))
	svc := newTokenIdpTestService(repo, true)
	_, err := svc.Update(auditableCtx(t), tokenIdpTestOU, "prod", storedSpec(ccProvisioning("thunderid")))
	require.NoError(t, err)
}

func TestTokenIdpUnknownHandleIsNotFound(t *testing.T) {
	repo, _ := tokenIdpTestRepo(nil)
	svc := newTokenIdpTestService(repo, true)
	_, err := svc.Get(context.Background(), tokenIdpTestOU, "nope")
	assert.ErrorIs(t, err, utils.ErrTokenIdpNotFound)
	_, err = svc.Update(auditableCtx(t), tokenIdpTestOU, "nope", storedSpec(nil))
	assert.ErrorIs(t, err, utils.ErrTokenIdpNotFound)
	assert.ErrorIs(t, svc.Delete(auditableCtx(t), tokenIdpTestOU, "nope"), utils.ErrTokenIdpNotFound)
}

func TestTokenIdpDeleteRefusesWithoutAuditRecorder(t *testing.T) {
	repo, _ := tokenIdpTestRepo(storedCC("thunderid"))
	svc := newTokenIdpTestService(repo, true)
	err := svc.Delete(context.Background(), tokenIdpTestOU, "prod")
	require.Error(t, err, "a credential change must not happen unrecorded")
	assert.Empty(t, repo.DeleteCalls())
}

func TestTokenIdpDiscover(t *testing.T) {
	doc := `{"issuer":"https://idp","token_endpoint":"https://idp.example.com/oauth2/token",` +
		`"authorization_endpoint":"https://idp.example.com/oauth2/authorize"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(doc))
		case "/other/.well-known/openid-configuration":
			_, _ = w.Write([]byte(`{"hello":"world"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	repo, _ := tokenIdpTestRepo(nil)
	// The test server is plain http on loopback, which only allowPrivate reaches.
	svc := newTokenIdpTestService(repo, true)
	resp, err := svc.Discover(context.Background(), srv.URL+"/.well-known/openid-configuration")
	require.NoError(t, err)
	assert.Equal(t, "https://idp.example.com/oauth2/token", *resp.TokenEndpoint)
	assert.Nil(t, resp.RegistrationEndpoint, "an endpoint the document does not declare is left out")

	// Each failure says what went wrong, in words that name nothing about the network.
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	for url, cause := range map[string]string{
		srv.URL + "/other":   "the discovery document names no token or registration endpoint",
		srv.URL + "/missing": "discovery endpoint returned status 404",
		closed.URL:           "could not reach the discovery endpoint",
		"":                   "url is required",
		"ftp://idp.example":  "url must be an absolute http(s) URL",
	} {
		_, err = svc.Discover(context.Background(), url)
		validation := httpx.IsValidationError(err)
		require.NotNil(t, validation, "%q: a 400, not a server error: %v", url, err)
		assert.Equal(t, "The discovery document could not be read from that URL: "+cause+
			". Check the address, or enter the endpoints by hand.", validation.Message, url)
		assert.Empty(t, validation.Reason, "the message says it all")
	}

	strict := newTokenIdpTestService(repo, false)
	_, err = strict.Discover(context.Background(), srv.URL+"/.well-known/openid-configuration")
	require.Error(t, err, "the SSRF check refuses a loopback URL")
}

func TestTokenIdpTypes(t *testing.T) {
	repo, _ := tokenIdpTestRepo(nil)
	types := newTokenIdpTestService(repo, true).Types()
	byType := map[string]spec.TokenIdpType{}
	for _, typ := range types.List {
		byType[typ.Type] = typ
	}
	for _, typ := range []string{"provision", "thunderid", "wso2is", "asgardeo", "custom"} {
		assert.Contains(t, byType, typ)
	}
	assert.NotContains(t, byType, "keycloak", "keycloak is ported but not registered, as upstream")
	assert.Equal(t, keymanager.KeyCreationProvide, byType["provision"].KeyCreation)
	assert.Equal(t, keymanager.KeyCreationRegister, byType["thunderid"].KeyCreation)
	// The OAuth2 key form is built from these.
	require.NotEmpty(t, byType["thunderid"].KeyProperties)
	assert.Equal(t, "client_name", byType["thunderid"].KeyProperties[0].Name)
	assert.True(t, byType["thunderid"].KeyProperties[0].Required)
	assert.Equal(t, int32(len(types.List)), types.Count) //nolint:gosec // a handful of drivers
}
