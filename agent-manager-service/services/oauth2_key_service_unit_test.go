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
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wso2/agent-manager/agent-manager-service/audit"
	"github.com/wso2/agent-manager/agent-manager-service/clients/keymanager"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/httpx"
	"github.com/wso2/agent-manager/agent-manager-service/repositories/repomocks"
	"github.com/wso2/agent-manager/agent-manager-service/spec"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

// fakeIdentityServer is a ThunderID-shaped token IdP: a token endpoint for the platform's
// provisioning credential and for developers, and RFC 7591/7592 client registration.
// testAccessJWT is a JWT-shaped access token: {"alg":"RS256","typ":"JWT"}.{"sub":"client-1"}.signature
const testAccessJWT = "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJjbGllbnQtMSJ9.c2lnbmF0dXJl"

type fakeIdentityServer struct {
	*httptest.Server
	mu sync.Mutex
	// What the registered client declares when read back.
	authMethod string
	grants     []string
	// Answers to the client configuration endpoint.
	clientGone, regTokenStale bool
	// Issue opaque access tokens instead of JWTs.
	opaqueTokens bool
	// Refuse a client secret sent in the Authorization header.
	postOnly bool
	// What was received.
	registered    map[string]any
	reads         []string // Authorization header of each read
	deletes       int
	tokenRequests []*http.Request
}

func newFakeIdentityServer(t *testing.T) *fakeIdentityServer {
	f := &fakeIdentityServer{authMethod: "client_secret_basic", grants: []string{"client_credentials"}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeIdentityServer) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(status int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	switch {
	case r.URL.Path == "/token":
		_ = r.ParseForm()
		if user, pass, ok := r.BasicAuth(); ok && user == "platform" && pass == "platform-secret" {
			reply(http.StatusOK, map[string]any{"access_token": "provisioning-token", "expires_in": 3600})
			return
		}
		f.tokenRequests = append(f.tokenRequests, r)
		clientID, secret, ok := r.BasicAuth()
		if ok && f.postOnly {
			reply(http.StatusUnauthorized, map[string]any{"error": "unauthorized_client", "error_description": "use client_secret_post"})
			return
		}
		if !ok {
			clientID, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
		}
		if clientID != "client-1" || secret != "client-secret" {
			reply(http.StatusUnauthorized, map[string]any{"error": "invalid_client"})
			return
		}
		accessToken := testAccessJWT
		if f.opaqueTokens {
			accessToken = "opaque-access-1"
		}
		reply(http.StatusOK, map[string]any{"access_token": accessToken, "token_type": "Bearer", "expires_in": 600, "scope": r.PostForm.Get("scope")})
	case r.URL.Path == "/register" && r.Method == http.MethodPost:
		if r.Header.Get("Authorization") != "Bearer provisioning-token" {
			reply(http.StatusUnauthorized, nil)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&f.registered)
		reply(http.StatusCreated, map[string]any{
			"client_id": "client-1", "client_secret": "client-secret", "client_name": f.registered["client_name"],
			"registration_access_token": "registration-token", "registration_client_uri": f.URL + "/register/client-1",
		})
	case r.URL.Path == "/register/client-1":
		auth := r.Header.Get("Authorization")
		if f.regTokenStale && auth == "Bearer registration-token" {
			reply(http.StatusUnauthorized, nil)
			return
		}
		if f.clientGone {
			reply(http.StatusNotFound, nil)
			return
		}
		if r.Method == http.MethodDelete {
			f.deletes++
			w.WriteHeader(http.StatusNoContent)
			return
		}
		f.reads = append(f.reads, auth)
		grants := make([]any, 0, len(f.grants))
		for _, g := range f.grants {
			grants = append(grants, g)
		}
		reply(http.StatusOK, map[string]any{
			"client_id": "client-1", "client_name": "Orders", "token_endpoint_auth_method": f.authMethod, "grant_types": grants,
		})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// oauth2KeyTestRepo keeps keys in memory by handle, as the database would.
func oauth2KeyTestRepo() (*repomocks.OAuth2KeyRepositoryMock, map[string]models.OAuth2Key) {
	keys := map[string]models.OAuth2Key{}
	get := func(handle string) (*models.OAuth2Key, error) {
		k, ok := keys[handle]
		if !ok {
			return nil, utils.ErrOAuth2KeyNotFound
		}
		return &k, nil
	}
	return &repomocks.OAuth2KeyRepositoryMock{
		CreateFunc: func(_ context.Context, key *models.OAuth2Key) error {
			key.CreatedAt, key.UpdatedAt = time.Now(), time.Now()
			keys[key.Handle] = *key
			return nil
		},
		ListFunc: func(context.Context, string) ([]models.OAuth2Key, error) {
			out := []models.OAuth2Key{}
			for _, k := range keys {
				out = append(out, k)
			}
			return out, nil
		},
		GetFunc:           func(_ context.Context, _, handle string) (*models.OAuth2Key, error) { return get(handle) },
		GetWithSecretFunc: func(_ context.Context, _, handle string) (*models.OAuth2Key, error) { return get(handle) },
		SetRegistrationFunc: func(_ context.Context, key *models.OAuth2Key) error {
			keys[key.Handle] = *key
			return nil
		},
		DeleteFunc: func(_ context.Context, _ string, id uuid.UUID) error {
			for handle, k := range keys {
				if k.ID == id {
					delete(keys, handle)
				}
			}
			return nil
		},
	}, keys
}

// newOAuth2KeyTestService builds the service over an enabled ThunderID token IdP at srv, or a
// provision one when srv is nil. The returned token IdP is the stored one.
func newOAuth2KeyTestService(t *testing.T, srv *fakeIdentityServer) (OAuth2KeyService, *models.TokenIdp, map[string]models.OAuth2Key) {
	t.Helper()
	svc, idp, _, keys := newOAuth2KeyTestServiceWithRepo(t, srv)
	return svc, idp, keys
}

func newOAuth2KeyTestServiceWithRepo(t *testing.T, srv *fakeIdentityServer) (OAuth2KeyService, *models.TokenIdp, *repomocks.OAuth2KeyRepositoryMock, map[string]models.OAuth2Key) {
	t.Helper()
	idp := &models.TokenIdp{
		ID: uuid.Must(uuid.NewV7()), OUID: tokenIdpTestOU, Handle: "thunder", DisplayName: "Thunder", Enabled: true,
		DriverType: models.TokenIdpDriverProvision, Config: models.TokenIdpConfig{TokenEndpoint: "https://idp.example.com/token"},
	}
	if srv != nil {
		idp.DriverType, idp.Secret = "thunderid", "platform-secret"
		idp.Config = models.TokenIdpConfig{
			TokenEndpoint: srv.URL + "/token", RegistrationEndpoint: srv.URL + "/register",
			AuthMethod: "client_credentials", ClientID: "platform",
		}
	}
	idps, _ := tokenIdpTestRepo(idp)
	idps.GetWithSecretFunc = idps.GetByHandleFunc
	repo, keys := oauth2KeyTestRepo()
	svc := NewOAuth2KeyService(repo, newTokenIdpTestService(idps, true), discardLogger())
	return svc, idp, repo, keys
}

func createTestKey(t *testing.T, svc OAuth2KeyService) *spec.OAuth2KeyDocument {
	t.Helper()
	key, err := svc.Create(auditableCtx(t), tokenIdpTestOU, "orders", &spec.OAuth2KeySpec{
		TokenIdp: "thunder", Properties: map[string]any{"client_name": "Orders", "token_endpoint_auth_method": "client_secret_post"},
	})
	require.NoError(t, err)
	return key
}

func TestOAuth2KeyCreateRegistersClientAndReturnsSecretOnce(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, keys := newOAuth2KeyTestService(t, srv)

	key := createTestKey(t, svc)

	assert.Equal(t, utils.KindOAuth2Key, key.Kind)
	assert.Equal(t, "orders", key.Metadata.Name)
	assert.Equal(t, "client-1", key.Status.ClientId)
	assert.Equal(t, "Orders", key.Status.DisplayName)
	assert.Equal(t, "thunder", key.Spec.TokenIdp)
	require.NotNil(t, key.Status.ClientSecret)
	assert.Equal(t, "client-secret", *key.Status.ClientSecret)
	assert.Equal(t, []any{"client_credentials"}, srv.registered["grant_types"], "registered for client credentials only")

	stored := keys[key.Metadata.Name]
	assert.Equal(t, srv.URL+"/register/client-1", stored.Config.RegistrationClientURI)
	assert.Equal(t, "registration-token", stored.Secret, "the registration token goes to the repository, which seals it")

	list, err := svc.List(context.Background(), tokenIdpTestOU)
	require.NoError(t, err)
	require.Len(t, list.List, 1)
	assert.Nil(t, list.List[0].Status.ClientSecret, "the secret is never returned again")

	_, err = svc.Create(auditableCtx(t), tokenIdpTestOU, "orders", &spec.OAuth2KeySpec{
		TokenIdp: "thunder", Properties: map[string]any{"client_name": "Again"},
	})
	assert.ErrorIs(t, err, utils.ErrOAuth2KeyHandleTaken)
	assert.Equal(t, "Orders", srv.registered["client_name"], "a taken name registers nothing more")
}

func TestOAuth2KeyCreateRefusesBeforeRegistering(t *testing.T) {
	cases := map[string]struct {
		enabled    bool
		handle     string
		properties map[string]any
		want       error
	}{
		"undeclared property": {true, "k", map[string]any{"client_name": "x", "redirect_uris": []any{"https://a"}}, nil},
		"missing name":        {true, "k", map[string]any{}, nil},
		"unknown option":      {true, "k", map[string]any{"client_name": "x", "token_endpoint_auth_method": "private_key_jwt"}, nil},
		"disabled token IdP":  {false, "k", map[string]any{"client_name": "x"}, utils.ErrTokenIdpDisabled},
		"missing handle":      {true, " ", map[string]any{"client_name": "x"}, nil},
		"bad handle":          {true, "has space", map[string]any{"client_name": "x"}, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := newFakeIdentityServer(t)
			svc, idp, repo, _ := newOAuth2KeyTestServiceWithRepo(t, srv)
			idp.Enabled = tc.enabled
			_, err := svc.Create(auditableCtx(t), tokenIdpTestOU, tc.handle, &spec.OAuth2KeySpec{TokenIdp: "thunder", Properties: tc.properties})
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			} else {
				assert.NotNil(t, httpx.IsValidationError(err), "got %v", err)
			}
			assert.Nil(t, srv.registered, "nothing was registered")
			assert.Empty(t, repo.CreateCalls())
		})
	}
}

func TestOAuth2KeyCreateWithoutAuditRecorderRegistersNothing(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, _ := newOAuth2KeyTestService(t, srv)
	_, err := svc.Create(context.Background(), tokenIdpTestOU, "orders", &spec.OAuth2KeySpec{
		TokenIdp: "thunder", Properties: map[string]any{"client_name": "Orders"},
	})
	require.ErrorIs(t, err, audit.ErrRecorderUnavailable)
	assert.Nil(t, srv.registered)
}

func TestOAuth2KeyCreateRollsBackClientWhenItCannotBeRecorded(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, repo, _ := newOAuth2KeyTestServiceWithRepo(t, srv)
	repo.CreateFunc = func(context.Context, *models.OAuth2Key) error { return errors.New("database down") }

	_, err := svc.Create(auditableCtx(t), tokenIdpTestOU, "orders", &spec.OAuth2KeySpec{
		TokenIdp: "thunder", Properties: map[string]any{"client_name": "Orders"},
	})
	require.Error(t, err)
	assert.Equal(t, 1, srv.deletes, "the unrecorded client is deleted at the token IdP")
}

func TestOAuth2KeyGenerateTokenPresentsSecretTheWayTheClientDeclares(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, _ := newOAuth2KeyTestService(t, srv)
	key := createTestKey(t, svc)
	srv.authMethod = "client_secret_post"

	resp, err := svc.GenerateToken(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name, &spec.OAuth2KeyTokenRequest{
		ClientSecret: "client-secret", Scopes: []string{"orders:read", " orders:read "},
	})
	require.NoError(t, err)
	assert.Equal(t, testAccessJWT, resp.AccessToken)
	assert.Equal(t, int32(600), resp.ExpiresIn)
	assert.Equal(t, []string{"orders:read"}, resp.Scopes)
	require.Len(t, srv.tokenRequests, 1)
	_, _, basic := srv.tokenRequests[0].BasicAuth()
	assert.False(t, basic, "client_secret_post sends the secret in the body")
	assert.Equal(t, []string{"Bearer registration-token"}, srv.reads, "the client is read with its own registration token")

	_, err = svc.GenerateToken(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name, &spec.OAuth2KeyTokenRequest{ClientSecret: "wrong"})
	assert.True(t, hasReason(err, "token_request_rejected"), "got %v", err)
}

func TestOAuth2KeyGenerateTokenRefusesClientWithoutClientCredentialsGrant(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, _ := newOAuth2KeyTestService(t, srv)
	key := createTestKey(t, svc)
	srv.grants = []string{"authorization_code"}

	_, err := svc.GenerateToken(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name, &spec.OAuth2KeyTokenRequest{ClientSecret: "client-secret"})
	assert.ErrorIs(t, err, utils.ErrOAuth2KeyCannotGetToken)
	assert.Empty(t, srv.tokenRequests)
}

func TestOAuth2KeyGenerateTokenRefusesOpaqueToken(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, _ := newOAuth2KeyTestService(t, srv)
	key := createTestKey(t, svc)
	srv.opaqueTokens = true

	resp, err := svc.GenerateToken(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name, &spec.OAuth2KeyTokenRequest{ClientSecret: "client-secret"})
	assert.ErrorIs(t, err, utils.ErrOAuth2KeyCannotGetToken)
	assert.ErrorContains(t, err, "opaque access token")
	assert.Nil(t, resp, "the opaque token is not handed out")
}

func TestOAuth2KeyGetReturnsOnlyTheDeclaredProperties(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, _ := newOAuth2KeyTestService(t, srv)
	key := createTestKey(t, svc)

	got, err := svc.Get(context.Background(), tokenIdpTestOU, key.Metadata.Name)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"client_name": "Orders", "token_endpoint_auth_method": "client_secret_basic"}, got.Spec.Properties,
		"grant_types and client_id come back from the token IdP, but the type declares neither")
}

func TestOAuth2KeyGenerateTokenForAClientThatIsGoneIsNotFound(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, _ := newOAuth2KeyTestService(t, srv)
	key := createTestKey(t, svc)
	srv.clientGone = true

	_, err := svc.GenerateToken(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name, &spec.OAuth2KeyTokenRequest{ClientSecret: "client-secret"})
	assert.True(t, hasReason(err, keymanager.ReasonClientNotFound), "%v", err)
	assert.Empty(t, srv.tokenRequests, "not asked for a token, whose invalid_client would read as a wrong secret")
}

func TestOAuth2KeyGenerateTokenRefusesAValidityPeriodBelowOneSecond(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, _ := newOAuth2KeyTestService(t, srv)
	key := createTestKey(t, svc)

	for _, period := range []int32{0, -5} {
		_, err := svc.GenerateToken(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name,
			&spec.OAuth2KeyTokenRequest{ClientSecret: "client-secret", ValidityPeriod: &period})
		assert.ErrorIs(t, err, httpx.ErrInvalidInput, "validityPeriod %d", period)
	}
	assert.Empty(t, srv.tokenRequests)
}

func TestOAuth2KeyGenerateTokenTriesTheBodyForAClientItCannotRead(t *testing.T) {
	srv := newFakeIdentityServer(t)
	srv.postOnly = true
	svc, idp, _ := newOAuth2KeyTestService(t, nil)
	idp.Config.TokenEndpoint = srv.URL + "/token"
	_, err := svc.Create(auditableCtx(t), tokenIdpTestOU, "direct", &spec.OAuth2KeySpec{
		TokenIdp: "thunder", Properties: map[string]any{"client_name": "Direct", "client_id": "client-1"},
	})
	require.NoError(t, err)

	resp, err := svc.GenerateToken(auditableCtx(t), tokenIdpTestOU, "direct", &spec.OAuth2KeyTokenRequest{ClientSecret: "client-secret"})
	require.NoError(t, err)
	assert.Equal(t, testAccessJWT, resp.AccessToken)
	require.Len(t, srv.tokenRequests, 2, "Basic first, as a server assumes, then the body")
	assert.Empty(t, srv.tokenRequests[1].Header.Get("Authorization"))

	_, err = svc.GenerateToken(auditableCtx(t), tokenIdpTestOU, "direct", &spec.OAuth2KeyTokenRequest{ClientSecret: "wrong"})
	assert.True(t, hasReason(err, keymanager.ReasonTokenRequestRejected), "%v", err)
	var callErr *keymanager.CallError
	require.ErrorAs(t, err, &callErr)
	assert.Contains(t, callErr.Message, "use client_secret_post", "the first answer is kept")
}

func TestOAuth2KeyGenerateTokenKeepsTheMethodAClientDeclares(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, _ := newOAuth2KeyTestService(t, srv)
	key := createTestKey(t, svc)
	srv.authMethod, srv.postOnly = "client_secret_basic", true

	_, err := svc.GenerateToken(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name, &spec.OAuth2KeyTokenRequest{ClientSecret: "client-secret"})
	assert.True(t, hasReason(err, keymanager.ReasonTokenRequestRejected), "%v", err)
	assert.Len(t, srv.tokenRequests, 1, "a client that says Basic is not retried another way")
}

func TestValidateKeyProperties(t *testing.T) {
	declared := []keymanager.Property{
		{Name: "client_name", Type: keymanager.PropertyTypeString, Required: true},
		{Name: "method", Type: keymanager.PropertyTypeSelect, Options: []keymanager.Option{{Value: "secret"}, {Value: "private_key_jwt"}}},
		{Name: "jwks_uri", Type: keymanager.PropertyTypeURI, RequiredWhen: &keymanager.RequiredWhen{Property: "method", AnyOf: []string{"private_key_jwt"}}},
		{Name: "scope", Type: keymanager.PropertyTypeStringList},
		{Name: "lifetime", Type: keymanager.PropertyTypeNumber},
		{Name: "public", Type: keymanager.PropertyTypeBoolean},
	}
	valid := map[string]any{
		"client_name": "x", "method": "private_key_jwt", "jwks_uri": "https://idp.example.com/jwks",
		"scope": []any{"read"}, "lifetime": float64(600), "public": false,
	}
	require.NoError(t, validateKeyProperties(declared, valid))

	for name, tc := range map[string]struct {
		change  map[string]any
		message string
	}{
		"required when another holds a value": {map[string]any{"jwks_uri": nil}, "jwks_uri is required when method is private_key_jwt."},
		"a string":                            {map[string]any{"client_name": 42.0}, "The client_name property must be a string."},
		"a select is a string":                {map[string]any{"method": []any{"secret"}}, "The method property must be a string."},
		"an absolute URL":                     {map[string]any{"jwks_uri": "not a uri"}, "The jwks_uri property must be an absolute http(s) URL."},
		"a list, not a string":                {map[string]any{"scope": "read write"}, "The scope property must be a list of strings."},
		"a list of strings":                   {map[string]any{"scope": []any{"read", 1.0}}, "The scope property must be a list of strings."},
		"a number":                            {map[string]any{"lifetime": "600"}, "The lifetime property must be a number."},
		"a boolean":                           {map[string]any{"public": "no"}, "The public property must be true or false."},
	} {
		t.Run(name, func(t *testing.T) {
			submitted := maps.Clone(valid)
			maps.Copy(submitted, tc.change)
			validation := httpx.IsValidationError(validateKeyProperties(declared, submitted))
			require.NotNil(t, validation)
			assert.Equal(t, tc.message, validation.Message)
		})
	}
	assert.NoError(t, validateKeyProperties(declared, map[string]any{"client_name": "x", "method": "secret"}),
		"jwks_uri is optional for any other method")
}

func TestOAuth2KeyStaleRegistrationTokenFallsBackAndIsCleared(t *testing.T) {
	srv := newFakeIdentityServer(t)
	svc, _, keys := newOAuth2KeyTestService(t, srv)
	key := createTestKey(t, svc)
	srv.regTokenStale = true

	got, err := svc.Get(context.Background(), tokenIdpTestOU, key.Metadata.Name)
	require.NoError(t, err)
	assert.Equal(t, "Orders", got.Spec.Properties["client_name"])
	assert.Equal(t, []string{"Bearer provisioning-token"}, srv.reads, "retried with the provisioning credential")
	assert.Empty(t, keys[key.Metadata.Name].Secret, "the rejected token is no longer stored")
}

func TestOAuth2KeyDelete(t *testing.T) {
	t.Run("deletes the client, then the key", func(t *testing.T) {
		srv := newFakeIdentityServer(t)
		svc, _, keys := newOAuth2KeyTestService(t, srv)
		key := createTestKey(t, svc)
		require.NoError(t, svc.Delete(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name))
		assert.Equal(t, 1, srv.deletes)
		assert.Empty(t, keys)
	})
	t.Run("a client already gone still deletes the key", func(t *testing.T) {
		srv := newFakeIdentityServer(t)
		svc, _, keys := newOAuth2KeyTestService(t, srv)
		key := createTestKey(t, svc)
		srv.clientGone = true
		require.NoError(t, svc.Delete(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name))
		assert.Empty(t, keys)
	})
	t.Run("works through a disabled token IdP, which issues no tokens", func(t *testing.T) {
		srv := newFakeIdentityServer(t)
		svc, idp, keys := newOAuth2KeyTestService(t, srv)
		key := createTestKey(t, svc)
		idp.Enabled = false
		_, err := svc.GenerateToken(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name, &spec.OAuth2KeyTokenRequest{ClientSecret: "client-secret"})
		assert.ErrorIs(t, err, utils.ErrTokenIdpDisabled)
		require.NoError(t, svc.Delete(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name))
		assert.Empty(t, keys)
	})
	t.Run("an unknown name is not found", func(t *testing.T) {
		svc, _, _ := newOAuth2KeyTestService(t, nil)
		assert.ErrorIs(t, svc.Delete(auditableCtx(t), tokenIdpTestOU, "nope"), utils.ErrOAuth2KeyNotFound)
	})
}

func TestOAuth2KeyOnProvisionTokenIdpRecordsTheClient(t *testing.T) {
	svc, _, keys := newOAuth2KeyTestService(t, nil)
	key, err := svc.Create(auditableCtx(t), tokenIdpTestOU, "billing", &spec.OAuth2KeySpec{
		TokenIdp: "thunder", Properties: map[string]any{"client_name": "Billing", "client_id": " billing-client "},
	})
	require.NoError(t, err)
	assert.Equal(t, "billing-client", key.Status.ClientId)
	assert.Nil(t, key.Status.ClientSecret, "no secret is issued for a client created elsewhere")
	assert.Empty(t, keys[key.Metadata.Name].Secret)
	// The client was created elsewhere, so deleting the key leaves it there; nothing is dialled.
	require.NoError(t, svc.Delete(auditableCtx(t), tokenIdpTestOU, key.Metadata.Name))
	assert.Empty(t, keys)
}
