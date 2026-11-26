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

package drivers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wso2/agent-manager/agent-manager-service/clients/keymanager"
)

var ctx = context.Background()

// sentRequest is one request a driver handed to its requester.
type sentRequest struct {
	Method string
	URL    string
	Header http.Header
	Body   map[string]any
	// Raw is the body as sent, for a body that is not JSON.
	Raw string
}

// recorder is a Requester that records each request instead of sending it, and answers from a queue
// (the last answer repeats).
type recorder struct {
	answers []*keymanager.Response
	sent    []sentRequest
}

func (r *recorder) request(req *http.Request, _ bool) (*keymanager.Response, error) {
	s := sentRequest{Method: req.Method, URL: req.URL.String(), Header: req.Header.Clone()}
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		s.Raw = string(raw)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &s.Body)
		}
	}
	r.sent = append(r.sent, s)
	next := r.answers[0]
	if len(r.answers) > 1 {
		r.answers = r.answers[1:]
	}
	return next, nil
}

func answer(status int, data any) *keymanager.Response {
	if data == nil {
		return &keymanager.Response{Status: status}
	}
	body, _ := json.Marshal(data)
	return &keymanager.Response{Status: status, Body: body}
}

const registrationEndpoint = "https://idp.example.com/register"

func build(t *testing.T, factory keymanager.Factory, answers ...*keymanager.Response) (keymanager.KeyManager, *recorder) {
	t.Helper()
	r := &recorder{answers: answers}
	return factory(keymanager.Config{RegistrationEndpoint: registrationEndpoint, TokenEndpoint: "https://idp.example.com/token"}, r.request), r
}

func reason(t *testing.T, err error) string {
	t.Helper()
	var callErr *keymanager.CallError
	require.ErrorAs(t, err, &callErr)
	return callErr.Reason
}

func names(km keymanager.KeyManager) []string {
	var n []string
	for _, p := range km.Properties() {
		n = append(n, p.Name)
	}
	return n
}

func property(t *testing.T, km keymanager.KeyManager, name string) keymanager.Property {
	t.Helper()
	for _, p := range km.Properties() {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("%s declares no %s property", km.Type(), name)
	return keymanager.Property{}
}

func values(p keymanager.Property) []string {
	var v []string
	for _, o := range p.Options {
		v = append(v, o.Value)
	}
	return v
}

func TestMetadata_EveryDriverDeclaresItsUpstreamPropertySet(t *testing.T) {
	wso2Set := []string{"client_name", "ext_application_token_lifetime"}
	cases := []struct {
		factory    keymanager.Factory
		properties []string
		authMethod []string
	}{
		{newProvision, []string{"client_name", "client_id"}, nil},
		{
			newThunderID,
			[]string{"client_name", "token_endpoint_auth_method"},
			[]string{"client_secret_basic", "client_secret_post"},
		},
		{newWSO2IS, wso2Set, nil},
		{newAsgardeo, wso2Set, nil},
		{
			newCustomDCR,
			[]string{"client_name", "scope", "token_endpoint_auth_method", "jwks_uri", "contacts", "software_id", "software_version"},
			[]string{"client_secret_basic", "client_secret_post", "private_key_jwt"},
		},
		{
			newKeycloak,
			[]string{"client_name", "scope", "token_endpoint_auth_method", "jwks_uri", "contacts"},
			[]string{"client_secret_basic", "client_secret_post", "client_secret_jwt", "private_key_jwt"},
		},
	}
	// Every client is registered for client_credentials, so nothing that only an interactive grant
	// uses is offered.
	interactiveOnly := []string{
		"grant_types", "redirect_uris", "response_types", "client_uri", "logo_uri", "tos_uri", "policy_uri",
		"ext_public_client", "ext_pkce_mandatory", "ext_pkce_support_plain",
		"ext_user_token_lifetime", "ext_refresh_token_lifetime", "ext_id_token_lifetime",
	}
	for _, c := range cases {
		km := c.factory(keymanager.Config{}, nil)
		t.Run(km.Type(), func(t *testing.T) {
			assert.Equal(t, c.properties, names(km))
			for _, p := range km.Properties() {
				assert.NotEmpty(t, p.Label, p.Name)
				assert.NotEmpty(t, p.Description, p.Name)
				assert.False(t, p.Required && p.RequiredWhen != nil, "%s: required and requiredWhen are mutually exclusive", p.Name)
				if p.Type == keymanager.PropertyTypeSelect || p.Type == keymanager.PropertyTypeMultiselect {
					assert.NotEmpty(t, p.Options, p.Name)
				}
			}
			for _, absent := range interactiveOnly {
				assert.NotContains(t, names(km), absent)
			}
			if c.authMethod != nil {
				assert.NotContains(t, c.authMethod, "none", "a public client cannot use the client credentials grant")
				assert.Equal(t, c.authMethod, values(property(t, km, "token_endpoint_auth_method")))
			}
		})
	}

	jwks := property(t, newCustomDCR(keymanager.Config{}, nil), "jwks_uri")
	assert.Equal(t, &keymanager.RequiredWhen{Property: "token_endpoint_auth_method", AnyOf: []string{"private_key_jwt"}}, jwks.RequiredWhen)
}

func TestWSO2DCRDrivers(t *testing.T) {
	for _, factory := range []keymanager.Factory{newWSO2IS, newAsgardeo} {
		typ := factory(keymanager.Config{}, nil).Type()

		t.Run(typ+"/registration is for client credentials", func(t *testing.T) {
			km, r := build(t, factory, answer(201, map[string]any{"client_id": "c1", "client_secret": "s1"}))
			key, err := km.CreateKey(ctx, map[string]any{"client_name": "app", "token_type_extension": "Default"})
			require.NoError(t, err)
			assert.Equal(t, registrationEndpoint, r.sent[0].URL)
			assert.Equal(t, map[string]any{
				"client_name": "app", "grant_types": []any{"client_credentials"}, "token_type_extension": "JWT",
			}, r.sent[0].Body, "the grant is always client_credentials, and the access tokens always JWTs, even when asked otherwise")
			assert.Equal(t, keymanager.Registration{}, key.Registration, "this API issues no registration access token")
		})

		t.Run(typ+"/an update is a single PUT", func(t *testing.T) {
			km, r := build(t, factory, answer(200, map[string]any{"client_id": "c1"}))
			properties := map[string]any{"client_name": "renamed", "ext_application_token_lifetime": float64(600)}
			key, err := km.UpdateKey(ctx, "c1", properties, nil)
			require.NoError(t, err)
			require.Len(t, r.sent, 1)
			assert.Equal(t, http.MethodPut, r.sent[0].Method)
			assert.Equal(t, registrationEndpoint+"/c1", r.sent[0].URL)
			assert.Equal(t, map[string]any{
				"client_name": "renamed", "ext_application_token_lifetime": float64(600), "grant_types": []any{"client_credentials"},
				"token_type_extension": "JWT",
			}, r.sent[0].Body)
			assert.NotContains(t, r.sent[0].Body, "client_id", "this API takes no client_id in the body")
			assert.Equal(t, properties, key.Properties)
		})

		t.Run(typ+"/a registration is never used", func(t *testing.T) {
			km, r := build(t, factory, answer(200, map[string]any{"client_id": "c1"}))
			registration := &keymanager.Registration{ClientURI: "https://elsewhere.example/c1", AccessToken: "rat"}
			_, err := km.GetKey(ctx, "c1", registration)
			require.NoError(t, err)
			require.NoError(t, km.DeleteKey(ctx, "c1", registration))
			for _, s := range r.sent {
				assert.Equal(t, registrationEndpoint+"/c1", s.URL)
				assert.Empty(t, s.Header.Get("Authorization"), "the provisioning credential authenticates every call")
			}
		})

		t.Run(typ+"/a read maps the response back onto the properties", func(t *testing.T) {
			km, _ := build(t, factory, answer(200, map[string]any{
				"id": "internal-app-id", "client_id": "c1", "client_secret": "s", "client_secret_expires_at": 0,
				"client_name": "app",
			}))
			key, err := km.GetKey(ctx, "c1", nil)
			require.NoError(t, err)
			assert.Equal(t, map[string]any{"client_name": "app"}, key.Properties, "id and the response-only members are dropped")
		})

		t.Run(typ+"/a 401 on one client means the client is gone", func(t *testing.T) {
			km, _ := build(t, factory, answer(401, map[string]any{"error": "invalid_client"}))
			_, err := km.GetKey(ctx, "gone", nil)
			assert.Equal(t, keymanager.ReasonClientNotFound, reason(t, err))

			_, err = km.CreateKey(ctx, map[string]any{"client_name": "x"})
			assert.Equal(t, keymanager.ReasonProvisioningCredentialRejected, reason(t, err), "at the collection a 401 is about the credential")
		})

		t.Run(typ+"/a 401 on delete is confirmed against the credential", func(t *testing.T) {
			// The credential is accepted at the collection, so the client is gone.
			km, r := build(t, factory, answer(401, nil), answer(400, nil))
			assert.Equal(t, keymanager.ReasonClientNotFound, reason(t, km.DeleteKey(ctx, "gone", nil)))
			require.Len(t, r.sent, 2)
			assert.Equal(t, http.MethodGet, r.sent[1].Method)
			assert.Equal(t, registrationEndpoint, r.sent[1].URL)

			// The credential is refused there too: the client may well be live, so it is not reported gone.
			km, _ = build(t, factory, answer(401, nil), answer(401, nil))
			assert.Equal(t, keymanager.ReasonProvisioningCredentialRejected, reason(t, km.DeleteKey(ctx, "c1", nil)))
		})
	}
}

func TestCustomDriver_A401ForOneClientIsSettledAtTheCollection(t *testing.T) {
	gone := answer(401, map[string]any{"error": "invalid_token"})

	t.Run("the platform's credential is accepted there, so the client is gone", func(t *testing.T) {
		km, r := build(t, newCustomDCR, gone, answer(405, nil))
		assert.Equal(t, keymanager.ReasonClientNotFound, reason(t, km.DeleteKey(ctx, "c1", nil)))
		require.Len(t, r.sent, 2)
		assert.Equal(t, http.MethodGet, r.sent[1].Method)
		assert.Equal(t, registrationEndpoint, r.sent[1].URL)

		km, _ = build(t, newCustomDCR, gone, answer(405, nil))
		_, err := km.GetKey(ctx, "c1", nil)
		assert.Equal(t, keymanager.ReasonClientNotFound, reason(t, err))
	})

	t.Run("refused there too, it is the credential", func(t *testing.T) {
		km, _ := build(t, newCustomDCR, gone, answer(401, nil))
		assert.Equal(t, keymanager.ReasonProvisioningCredentialRejected, reason(t, km.DeleteKey(ctx, "c1", nil)))
	})

	t.Run("a 401 to a registration access token is left for the caller to retry", func(t *testing.T) {
		km, r := build(t, newCustomDCR, gone)
		err := km.DeleteKey(ctx, "c1", &keymanager.Registration{ClientURI: registrationEndpoint + "/c1", AccessToken: "rat"})
		assert.Equal(t, keymanager.ReasonProvisioningCredentialRejected, reason(t, err))
		assert.Len(t, r.sent, 1, "nothing probed")
	})
}

func TestCustomDriver_UpdateCarriesTheClientsOwnID(t *testing.T) {
	km, r := build(t, newCustomDCR, answer(200, map[string]any{"client_id": "c1", "registration_access_token": "rat-2"}))
	key, err := km.UpdateKey(ctx, "c1", map[string]any{"client_name": "renamed", "client_id": "someone-else"},
		&keymanager.Registration{ClientURI: "https://config.example.com/clients/c1", AccessToken: "rat-1"})
	require.NoError(t, err)
	assert.Equal(t, "https://config.example.com/clients/c1", r.sent[0].URL, "registration_client_uri may sit on another host")
	assert.Equal(t, "Bearer rat-1", r.sent[0].Header.Get("Authorization"))
	assert.Equal(t, map[string]any{"client_name": "renamed", "client_id": "c1", "grant_types": []any{"client_credentials"}}, r.sent[0].Body,
		"client_id is the key's own, so the bag cannot move the update onto another client")
	assert.Equal(t, "rat-2", key.Registration.AccessToken)
}

func TestKeycloak_IsWrittenButNotRegistered(t *testing.T) {
	assert.NotContains(t, keymanager.Types(), keycloakType)
	_, ok := keymanager.New(keycloakType, keymanager.Config{}, nil)
	assert.False(t, ok)
	km := newKeycloak(keymanager.Config{}, nil)
	assert.Equal(t, keycloakType, km.Type())
	assert.Equal(t, keymanager.KeyCreationRegister, km.KeyCreation())
	assert.Equal(t, "Keycloak", keycloakLabel)
}

func TestKeycloak_FollowsTheRegistrationAccessTokenAsItRotates(t *testing.T) {
	clientURI := "https://kc.example.com/realms/r/clients-registrations/openid-connect/0b6f-uuid"
	km, r := build(t, newKeycloak,
		answer(201, map[string]any{"client_id": "0b6f-uuid", "client_secret": "s", "registration_client_uri": clientURI, "registration_access_token": "rat-1"}),
		// A read returns the same token.
		answer(200, map[string]any{"client_id": "0b6f-uuid", "client_name": "app", "scope": "openid email", "registration_client_uri": clientURI, "registration_access_token": "rat-1"}),
		// An update returns a new one, and the old one is refused from then on.
		answer(200, map[string]any{"client_id": "0b6f-uuid", "registration_client_uri": clientURI, "registration_access_token": "rat-2"}),
		answer(204, nil))

	key, err := km.CreateKey(ctx, map[string]any{"client_name": "app"})
	require.NoError(t, err)
	assert.Equal(t, keymanager.Registration{ClientURI: clientURI, AccessToken: "rat-1"}, key.Registration)

	read, err := km.GetKey(ctx, key.ConsumerKey, &key.Registration)
	require.NoError(t, err)
	assert.Equal(t, "Bearer rat-1", r.sent[1].Header.Get("Authorization"))
	assert.Equal(t, clientURI, r.sent[1].URL, "the server-supplied configuration URI is used, never derived")
	assert.Equal(t, map[string]any{"client_name": "app", "scope": []string{"openid", "email"}}, read.Properties)
	assert.Equal(t, "rat-1", read.Registration.AccessToken)

	updated, err := km.UpdateKey(ctx, key.ConsumerKey, map[string]any{"client_name": "renamed"}, &read.Registration)
	require.NoError(t, err)
	assert.Equal(t, "Bearer rat-1", r.sent[2].Header.Get("Authorization"))
	assert.Equal(t, "0b6f-uuid", r.sent[2].Body["client_id"])
	assert.Equal(t, keymanager.Registration{ClientURI: clientURI, AccessToken: "rat-2"}, updated.Registration,
		"the rotated token is reported for the caller to store")

	require.NoError(t, km.DeleteKey(ctx, key.ConsumerKey, &updated.Registration))
	assert.Equal(t, "Bearer rat-2", r.sent[3].Header.Get("Authorization"), "the next call uses the rotated token")
}

func TestKeycloak_AnUnknownClientIsACleanNotFound(t *testing.T) {
	km, r := build(t, newKeycloak, answer(404, map[string]any{"error": "invalid_client"}))
	_, err := km.GetKey(ctx, "gone", nil)
	assert.Equal(t, keymanager.ReasonClientNotFound, reason(t, err))
	assert.Equal(t, registrationEndpoint+"/gone", r.sent[0].URL, "the constructed URL is the fallback when none was stored")
}
