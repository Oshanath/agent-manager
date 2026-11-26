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

package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wso2/agent-manager/agent-manager-service/config"
	"github.com/wso2/agent-manager/agent-manager-service/db"
	"github.com/wso2/agent-manager/agent-manager-service/middleware/jwtassertion"
	"github.com/wso2/agent-manager/agent-manager-service/rbac"
	"github.com/wso2/agent-manager/agent-manager-service/repositories"
	"github.com/wso2/agent-manager/agent-manager-service/spec"
	"github.com/wso2/agent-manager/agent-manager-service/tests/apitestutils"
	"github.com/wso2/agent-manager/agent-manager-service/wiring"
)

// dcrServer is an RFC 7591/7592 identity server. It takes the platform's API key at the
// registration endpoint, rotates each client's registration access token on every call, as
// Keycloak does, answers a client that no longer exists with 401, as RFC 7592 §2 says, and reads a
// client back with members of its own beside the ones registered.
type dcrServer struct {
	*httptest.Server
	mu      sync.Mutex
	clients map[string]*dcrClient
	next    int
}

type dcrClient struct {
	secret, rat string
	metadata    map[string]any
}

// dcrJWT is a JWT-shaped access token: {"alg":"RS256","typ":"JWT"}.{"sub":"c"}.signature
const dcrJWT = "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJjIn0.c2lnbmF0dXJl"

func newDCRServer(t *testing.T) *dcrServer {
	t.Helper()
	s := &dcrServer{clients: map[string]*dcrClient{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *dcrServer) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := func(status int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	auth := r.Header.Get("Authorization")
	switch {
	case r.URL.Path == "/.well-known/openid-configuration":
		reply(http.StatusOK, map[string]any{"issuer": s.URL, "token_endpoint": s.URL + "/token", "registration_endpoint": s.URL + "/register"})
	case r.URL.Path == "/register" && r.Method == http.MethodPost:
		if auth != "Bearer platform-key" {
			reply(http.StatusUnauthorized, map[string]any{"error": "invalid_token", "error_description": "the API key is not accepted"})
			return
		}
		var metadata map[string]any
		_ = json.NewDecoder(r.Body).Decode(&metadata)
		s.next++
		id := fmt.Sprintf("client-%d", s.next)
		c := &dcrClient{secret: "secret-" + id, rat: "rat-0", metadata: metadata}
		s.clients[id] = c
		reply(http.StatusCreated, s.describe(id, c, true))
	case r.URL.Path == "/register":
		// GET at the collection: not a client, but the platform's credential is fine here.
		if auth != "Bearer platform-key" {
			reply(http.StatusUnauthorized, nil)
			return
		}
		reply(http.StatusMethodNotAllowed, nil)
	case strings.HasPrefix(r.URL.Path, "/register/"):
		id := strings.TrimPrefix(r.URL.Path, "/register/")
		c, ok := s.clients[id]
		if !ok || (auth != "Bearer "+c.rat && auth != "Bearer platform-key") {
			reply(http.StatusUnauthorized, map[string]any{"error": "invalid_token"})
			return
		}
		if r.Method == http.MethodDelete {
			delete(s.clients, id)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		c.rat = c.rat + "+"
		reply(http.StatusOK, s.describe(id, c, false))
	case r.URL.Path == "/token":
		_ = r.ParseForm()
		id, secret, _ := r.BasicAuth()
		c, ok := s.clients[id]
		if !ok || c.secret != secret {
			reply(http.StatusUnauthorized, map[string]any{"error": "invalid_client", "error_description": "client authentication failed"})
			return
		}
		reply(http.StatusOK, map[string]any{"access_token": dcrJWT, "token_type": "Bearer", "expires_in": 300, "scope": r.PostForm.Get("scope")})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *dcrServer) describe(id string, c *dcrClient, withSecret bool) map[string]any {
	out := map[string]any{
		"client_id": id, "registration_client_uri": s.URL + "/register/" + id, "registration_access_token": c.rat,
		"subject_type": "public", "require_pushed_authorization_requests": false,
	}
	for k, v := range c.metadata {
		out[k] = v
	}
	if withSecret {
		out["client_secret"] = c.secret
	}
	return out
}

// forget drops a client, as an administrator deleting it at the identity server would.
func (s *dcrServer) forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.clients, id)
}

func (s *dcrServer) has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.clients[id]
	return ok
}

// tokenIdpWorld is the token IdP and OAuth2 key API over the real database, with endpoints on
// loopback allowed as a development install allows them. developer holds the read permissions
// only; stranger is an admin of another organization.
type tokenIdpWorld struct {
	admin, developer, stranger http.Handler
}

func newTokenIdpWorld(t *testing.T) tokenIdpWorld {
	t.Helper()
	cfg := config.GetConfig()
	prev := cfg.TokenIdpAllowPrivateEndpoints
	cfg.TokenIdpAllowPrivateEndpoints = true
	t.Cleanup(func() { cfg.TokenIdpAllowPrivateEndpoints = prev })
	org, handle := freshOrg()
	other, otherHandle := freshOrg()
	build := func(auth jwtassertion.Middleware) http.Handler {
		return apitestutils.MakeAppClientWithDeps(t, wiring.TestClients{
			PlatformRepository: repositories.NewPlatformRepo(db.GetDB()),
			SecretMgmtClient:   apitestutils.CreateMockSecretManagementClient(),
		}, auth)
	}
	return tokenIdpWorld{
		admin:     build(signedIn(org, handle, adminScopes())),
		developer: build(signedIn(org, handle, []rbac.Permission{rbac.TokenIdpRead, rbac.OAuth2KeyRead})),
		stranger:  build(signedIn(other, otherHandle, adminScopes())),
	}
}

func tokenIdpDoc(name string, spec map[string]any) map[string]any {
	return map[string]any{"apiVersion": "ai-control-plane.choreolabs.com/v1", "kind": "TokenIdp", "metadata": map[string]any{"name": name}, "spec": spec}
}

func oauth2KeyDoc(name, tokenIdp string, properties map[string]any) map[string]any {
	return map[string]any{
		"apiVersion": "ai-control-plane.choreolabs.com/v1", "kind": "OAuth2Key", "metadata": map[string]any{"name": name},
		"spec": map[string]any{"tokenIdp": tokenIdp, "properties": properties},
	}
}

// The token IdP and OAuth2 key routes end to end: a token IdP registered from its discovery
// document, keys registered on it over DCR and read back live, tokens issued with the secret
// shown once, the guards on who may do what, and a client deleted at the identity server.
func TestCoreTokenIdpsAndOAuth2KeysAPI(t *testing.T) {
	w := newTokenIdpWorld(t)
	idp := newDCRServer(t)
	const idps, keys = "/api/v1/token-idps", "/api/v1/oauth2-keys"

	t.Run("discovery fills the endpoints, and says why when it cannot", func(t *testing.T) {
		found := decodeAs[spec.TokenIdpDiscoveryResponse](t, mustCall(t, w.admin, http.StatusOK, http.MethodPost, idps+"/discovery", map[string]any{"url": idp.URL}))
		assert.Equal(t, idp.URL+"/token", *found.TokenEndpoint)
		assert.Equal(t, idp.URL+"/register", *found.RegistrationEndpoint)

		body := mustCall(t, w.admin, http.StatusBadRequest, http.MethodPost, idps+"/discovery", map[string]any{"url": idp.URL + "/nowhere"})
		assert.Contains(t, errorOf(t, body).Message, "discovery endpoint returned status 404")
		assert.Empty(t, errorOf(t, body).Reason)
		mustCall(t, w.developer, http.StatusForbidden, http.MethodPost, idps+"/discovery", map[string]any{"url": idp.URL})
	})

	custom := map[string]any{
		"displayName": "Corporate IdP", "tokenEndpoint": idp.URL + "/token",
		"provisioning": map[string]any{
			"type": "custom", "registrationEndpoint": idp.URL + "/register",
			"auth": map[string]any{"method": "api_key", "scheme": "Bearer", "apiKey": "platform-key"},
		},
	}
	t.Run("register token IdPs", func(t *testing.T) {
		created := mustCall(t, w.admin, http.StatusCreated, http.MethodPost, idps, tokenIdpDoc("corp", custom))
		assert.NotContains(t, string(created), "platform-key", "the credential is never returned")
		doc := decodeAs[spec.TokenIdpDocument](t, created)
		assert.True(t, doc.Status.CredentialStored)
		assert.True(t, doc.Status.CanGenerateKeys)

		mustCall(t, w.admin, http.StatusCreated, http.MethodPost, idps, tokenIdpDoc("partner", map[string]any{
			"displayName": "Partner", "tokenEndpoint": idp.URL + "/token",
		}))
		body := mustCall(t, w.admin, http.StatusConflict, http.MethodPost, idps, tokenIdpDoc("corp", custom))
		assert.Equal(t, "A token IdP with that name already exists in this organization.", errorOf(t, body).Message)
		mustCall(t, w.developer, http.StatusForbidden, http.MethodPost, idps, tokenIdpDoc("dev", custom))
		mustCall(t, w.stranger, http.StatusNotFound, http.MethodGet, idps+"/corp", nil)
	})

	t.Run("a replace keeps the credential and refuses a new type", func(t *testing.T) {
		renamed := tokenIdpDoc("corp", map[string]any{"displayName": "Corporate", "tokenEndpoint": idp.URL + "/token",
			"provisioning": map[string]any{"type": "custom", "registrationEndpoint": idp.URL + "/register", "auth": map[string]any{"method": "api_key", "scheme": "Bearer"}}})
		doc := decodeAs[spec.TokenIdpDocument](t, mustCall(t, w.admin, http.StatusOK, http.MethodPut, idps+"/corp", renamed))
		assert.Equal(t, "Corporate", doc.Spec.DisplayName)
		assert.True(t, doc.Status.CredentialStored, "a secret left out is kept")

		retyped := tokenIdpDoc("corp", map[string]any{"displayName": "Corporate", "tokenEndpoint": idp.URL + "/token",
			"provisioning": map[string]any{"type": "wso2is", "registrationEndpoint": idp.URL + "/register", "auth": map[string]any{"method": "api_key", "scheme": "Bearer"}}})
		mustCall(t, w.admin, http.StatusConflict, http.MethodPut, idps+"/corp", retyped)
	})

	var key spec.OAuth2KeyDocument
	t.Run("a key is registered, its secret shown once", func(t *testing.T) {
		key = decodeAs[spec.OAuth2KeyDocument](t, mustCall(t, w.admin, http.StatusCreated, http.MethodPost, keys,
			oauth2KeyDoc("orders", "corp", map[string]any{"client_name": "Orders", "scope": []any{"read"}})))
		require.NotNil(t, key.Status.ClientSecret)
		assert.Equal(t, "secret-"+key.Status.ClientId, *key.Status.ClientSecret)
		assert.Equal(t, idp.URL+"/token", *key.Status.TokenEndpoint)
		assert.True(t, idp.has(key.Status.ClientId))

		list := decodeAs[spec.OAuth2KeyListResponse](t, mustCall(t, w.developer, http.StatusOK, http.MethodGet, keys, nil))
		require.Len(t, list.List, 1)
		assert.Nil(t, list.List[0].Status.ClientSecret)
		mustCall(t, w.developer, http.StatusForbidden, http.MethodPost, keys, oauth2KeyDoc("dev", "corp", map[string]any{"client_name": "x"}))
	})

	t.Run("key refusals name the problem", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			properties map[string]any
			status     int
			message    string
		}{
			{"required when", map[string]any{"client_name": "x", "token_endpoint_auth_method": "private_key_jwt"}, http.StatusBadRequest,
				"jwks_uri is required when token_endpoint_auth_method is private_key_jwt."},
			{"wrong type", map[string]any{"client_name": "x", "scope": "read write"}, http.StatusBadRequest, "The scope property must be a list of strings."},
			{"undeclared", map[string]any{"client_name": "x", "colour": "red"}, http.StatusBadRequest, "This token IdP does not accept the properties: colour."},
			{"taken name", map[string]any{"client_name": "x"}, http.StatusConflict, "An OAuth2 key with that name already exists in this organization."},
		} {
			t.Run(tc.name, func(t *testing.T) {
				name := "orders"
				if tc.status != http.StatusConflict {
					name = "refused"
				}
				body := mustCall(t, w.admin, tc.status, http.MethodPost, keys, oauth2KeyDoc(name, "corp", tc.properties))
				assert.Equal(t, tc.message, errorOf(t, body).Message)
			})
		}
		mustCall(t, w.admin, http.StatusNotFound, http.MethodPost, keys, oauth2KeyDoc("nowhere", "absent", map[string]any{"client_name": "x"}))
	})

	t.Run("a key is read back live, with only the declared properties", func(t *testing.T) {
		for range 2 { // the registration access token rotates on each read
			got := decodeAs[spec.OAuth2KeyDocument](t, mustCall(t, w.developer, http.StatusOK, http.MethodGet, keys+"/orders", nil))
			assert.Equal(t, "Orders", got.Spec.Properties["client_name"])
			assert.Equal(t, []any{"read"}, got.Spec.Properties["scope"])
			assert.NotContains(t, got.Spec.Properties, "subject_type", "the identity server's own members stay out")
		}
		mustCall(t, w.stranger, http.StatusNotFound, http.MethodGet, keys+"/orders", nil)
	})

	t.Run("tokens", func(t *testing.T) {
		secret := *key.Status.ClientSecret
		token := decodeAs[spec.OAuth2KeyTokenResponse](t, mustCall(t, w.developer, http.StatusOK, http.MethodPost, keys+"/orders/token",
			map[string]any{"clientSecret": secret, "scopes": []string{"read"}}))
		assert.Equal(t, dcrJWT, token.AccessToken)
		assert.Equal(t, []string{"read"}, token.Scopes)

		body := mustCall(t, w.developer, http.StatusBadRequest, http.MethodPost, keys+"/orders/token", map[string]any{"clientSecret": "wrong"})
		assert.Contains(t, errorOf(t, body).Message, "invalid_client: client authentication failed")
		mustCall(t, w.developer, http.StatusBadRequest, http.MethodPost, keys+"/orders/token", map[string]any{"clientSecret": secret, "validityPeriod": 0})
		mustCall(t, w.stranger, http.StatusNotFound, http.MethodPost, keys+"/orders/token", map[string]any{"clientSecret": secret})
	})

	t.Run("a disabled token IdP issues nothing but keeps its keys readable", func(t *testing.T) {
		disabled := tokenIdpDoc("corp", map[string]any{"displayName": "Corporate", "enabled": false, "tokenEndpoint": idp.URL + "/token",
			"provisioning": map[string]any{"type": "custom", "registrationEndpoint": idp.URL + "/register", "auth": map[string]any{"method": "api_key", "scheme": "Bearer"}}})
		mustCall(t, w.admin, http.StatusOK, http.MethodPut, idps+"/corp", disabled)
		mustCall(t, w.admin, http.StatusConflict, http.MethodPost, keys, oauth2KeyDoc("later", "corp", map[string]any{"client_name": "x"}))
		mustCall(t, w.admin, http.StatusConflict, http.MethodPost, keys+"/orders/token", map[string]any{"clientSecret": *key.Status.ClientSecret})
		mustCall(t, w.admin, http.StatusOK, http.MethodGet, keys+"/orders", nil)
		disabled["spec"].(map[string]any)["enabled"] = true
		mustCall(t, w.admin, http.StatusOK, http.MethodPut, idps+"/corp", disabled)
	})

	t.Run("a provision token IdP records clients by ID", func(t *testing.T) {
		mustCall(t, w.admin, http.StatusCreated, http.MethodPost, keys, oauth2KeyDoc("partner-sync", "partner", map[string]any{"client_name": "Sync", "client_id": "p-1"}))
		mustCall(t, w.admin, http.StatusConflict, http.MethodPost, keys, oauth2KeyDoc("partner-again", "partner", map[string]any{"client_name": "Again", "client_id": "p-1"}))
		mustCall(t, w.admin, http.StatusNoContent, http.MethodDelete, keys+"/partner-sync", nil)
	})

	t.Run("a client deleted at the identity server", func(t *testing.T) {
		gone := decodeAs[spec.OAuth2KeyDocument](t, mustCall(t, w.admin, http.StatusCreated, http.MethodPost, keys,
			oauth2KeyDoc("gone", "corp", map[string]any{"client_name": "Gone"})))
		idp.forget(gone.Status.ClientId)

		body := mustCall(t, w.admin, http.StatusNotFound, http.MethodGet, keys+"/gone", nil)
		assert.Contains(t, errorOf(t, body).Message, "The client no longer exists at the token IdP. Delete this key")
		mustCall(t, w.admin, http.StatusNotFound, http.MethodPost, keys+"/gone/token", map[string]any{"clientSecret": *gone.Status.ClientSecret})
		mustCall(t, w.admin, http.StatusNoContent, http.MethodDelete, keys+"/gone", nil)
	})

	t.Run("deleting", func(t *testing.T) {
		body := mustCall(t, w.admin, http.StatusConflict, http.MethodDelete, idps+"/corp", nil)
		assert.Equal(t, "OAuth2 keys still use this token IdP. Delete them first.", errorOf(t, body).Message)
		mustCall(t, w.developer, http.StatusForbidden, http.MethodDelete, keys+"/orders", nil)

		mustCall(t, w.admin, http.StatusNoContent, http.MethodDelete, keys+"/orders", nil)
		assert.False(t, idp.has(key.Status.ClientId), "the client is deleted at the identity server first")
		mustCall(t, w.admin, http.StatusNotFound, http.MethodDelete, keys+"/orders", nil)

		mustCall(t, w.admin, http.StatusNoContent, http.MethodDelete, idps+"/corp", nil)
		mustCall(t, w.admin, http.StatusNoContent, http.MethodDelete, idps+"/partner", nil)
		mustCall(t, w.admin, http.StatusNotFound, http.MethodGet, idps+"/corp", nil)
	})
}
