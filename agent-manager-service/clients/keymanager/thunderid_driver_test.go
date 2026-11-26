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

package keymanager_test

// Unit tests for the ThunderID driver.
//
// What is asserted is the request the driver would have put on the wire (URL, method, body shape,
// and which credential authenticates it) plus how a DCR response maps back onto a Key. No network:
// the Requester is the seam every driver calls instead of an HTTP client, so a stub there exercises
// the real Call, the real status classification and the real RFC 7592 URL resolution.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wso2/agent-manager/agent-manager-service/clients/keymanager"
)

// sentRequest is one request a driver handed to its requester.
type sentRequest struct {
	Method    string
	URL       string
	Header    http.Header
	Body      []byte
	Anonymous bool
}

// recorder is a Requester that records each request instead of sending it, and answers from a queue
// (the last answer repeats). An answer is a *keymanager.Response or an error.
type recorder struct {
	answers []any
	sent    []sentRequest
}

func (r *recorder) request(req *http.Request, anonymous bool) (*keymanager.Response, error) {
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
	}
	r.sent = append(r.sent, sentRequest{Method: req.Method, URL: req.URL.String(), Header: req.Header.Clone(), Body: body, Anonymous: anonymous})
	next := r.answers[0]
	if len(r.answers) > 1 {
		r.answers = r.answers[1:]
	}
	if err, ok := next.(error); ok {
		return nil, err
	}
	return next.(*keymanager.Response), nil
}

// answer is a response with a JSON body, or no body when data is nil.
func answer(status int, data any) *keymanager.Response {
	if data == nil {
		return &keymanager.Response{Status: status}
	}
	body, _ := json.Marshal(data)
	return &keymanager.Response{Status: status, Body: body}
}

func (s sentRequest) json(t *testing.T) map[string]any {
	t.Helper()
	var v map[string]any
	require.NoError(t, json.Unmarshal(s.Body, &v))
	return v
}

var thunderConfig = keymanager.Config{
	TokenEndpoint:        "https://idp.example.com/oauth2/token",
	RegistrationEndpoint: "https://idp.example.com/api/server/v1/applications",
}

// thunder is a ThunderID driver whose every call is recorded instead of sent.
func thunder(t *testing.T, answers ...any) (keymanager.KeyManager, *recorder) {
	t.Helper()
	r := &recorder{answers: answers}
	km, ok := keymanager.New("thunderid", thunderConfig, r.request)
	require.True(t, ok)
	return km, r
}

func registered() *keymanager.Response {
	return answer(http.StatusCreated, map[string]any{
		"client_id":                 "abc123",
		"client_secret":             "s3cret",
		"client_id_issued_at":       1700000000,
		"client_secret_expires_at":  0,
		"registration_client_uri":   "https://idp.example.com/api/server/v1/applications/abc123",
		"registration_access_token": "rat-xyz",
		"client_name":               "My App",
		"grant_types":               []string{"client_credentials"},
	})
}

var ctx = context.Background()

func TestThunderID_Identity(t *testing.T) {
	km, _ := thunder(t, answer(200, map[string]any{}))
	assert.Equal(t, "thunderid", km.Type())
	assert.Equal(t, keymanager.KeyCreationRegister, km.KeyCreation(), "this driver mints credentials")
}

func TestThunderID_OffersTheShortPropertyList(t *testing.T) {
	km, _ := thunder(t, answer(200, map[string]any{}))
	var names, required []string
	byName := map[string]keymanager.Property{}
	for _, p := range km.Properties() {
		names = append(names, p.Name)
		if p.Required {
			required = append(required, p.Name)
		}
		byName[p.Name] = p
	}
	assert.Equal(t, []string{"client_name", "token_endpoint_auth_method"}, names,
		"grant_types is not offered: every client is registered for client_credentials")
	// The wider RFC 7591 set lives on the custom driver; offering it here was form noise.
	for _, absent := range []string{"contacts", "scope", "redirect_uris", "response_types"} {
		assert.NotContains(t, names, absent)
	}
	assert.Equal(t, []string{"client_name"}, required, "only the member needed to register a working client")

	values := func(p keymanager.Property) []string {
		var v []string
		for _, o := range p.Options {
			v = append(v, o.Value)
		}
		return v
	}
	assert.Equal(t, []string{"client_secret_basic", "client_secret_post"}, values(byName["token_endpoint_auth_method"]),
		"no public client: it has no secret, so it cannot use the client credentials grant")
}

func TestThunderID_CreateKeyPostsThePropertiesToTheRegistrationEndpoint(t *testing.T) {
	km, r := thunder(t, registered())
	key, err := km.CreateKey(ctx, map[string]any{"client_name": "My App", "grant_types": []string{"authorization_code"}})
	require.NoError(t, err)

	require.Len(t, r.sent, 1)
	assert.Equal(t, thunderConfig.RegistrationEndpoint, r.sent[0].URL)
	assert.Equal(t, http.MethodPost, r.sent[0].Method)
	assert.Equal(t, "application/json", r.sent[0].Header.Get("Content-Type"))
	assert.False(t, r.sent[0].Anonymous, "the provisioning credential authenticates registration")
	assert.Equal(t, map[string]any{"client_name": "My App", "grant_types": []any{"client_credentials"}}, r.sent[0].json(t),
		"the client is registered for client_credentials whatever the caller asked for")

	assert.Equal(t, "abc123", key.ConsumerKey)
	assert.Equal(t, "s3cret", key.ConsumerSecret)
	assert.Equal(t, keymanager.Registration{
		ClientURI: "https://idp.example.com/api/server/v1/applications/abc123", AccessToken: "rat-xyz",
	}, key.Registration)
}

func TestThunderID_CreateKeyAccepts200AsWellAs201(t *testing.T) {
	// Both are seen in the wild for a successful registration.
	km, _ := thunder(t, answer(200, map[string]any{"client_id": "ok"}))
	key, err := km.CreateKey(ctx, map[string]any{"client_name": "x"})
	require.NoError(t, err)
	assert.Equal(t, "ok", key.ConsumerKey)
}

func TestThunderID_CreateKeyCarriesNoRegistrationAccessToken(t *testing.T) {
	km, r := thunder(t, registered())
	_, err := km.CreateKey(ctx, map[string]any{"client_name": "x"})
	require.NoError(t, err)
	assert.Empty(t, r.sent[0].Header.Get("Authorization"), "the platform credential is attached by the requester, not here")
}

func TestThunderID_AnArrayScopeIsSentSpaceDelimited(t *testing.T) {
	km, r := thunder(t, registered())
	_, err := km.CreateKey(ctx, map[string]any{"client_name": "x", "scope": []string{"openid", "profile"}})
	require.NoError(t, err)
	assert.Equal(t, "openid profile", r.sent[0].json(t)["scope"])
}

func TestThunderID_ARegistrationResponseWithNoBodyStillYieldsAKey(t *testing.T) {
	// Nothing to persist, but the caller must not have to guard for nil.
	km, _ := thunder(t, answer(201, nil))
	key, err := km.CreateKey(ctx, map[string]any{"client_name": "x"})
	require.NoError(t, err)
	assert.Empty(t, key.ConsumerKey)
	assert.Empty(t, key.ConsumerSecret)
	assert.Equal(t, keymanager.Registration{}, key.Registration)
}

func TestThunderID_TheClientURL(t *testing.T) {
	cases := []struct {
		name         string
		consumerKey  string
		registration *keymanager.Registration
		want         string
	}{
		{
			"the registration response's own client URI wins, per RFC 7592 §3", "abc123",
			&keymanager.Registration{ClientURI: "https://idp.example.com/elsewhere/abc123"}, "https://idp.example.com/elsewhere/abc123",
		},
		{
			"without one, the URL is built under the registration endpoint", "abc123", nil,
			thunderConfig.RegistrationEndpoint + "/abc123",
		},
		// A client id is the key manager's to choose; one with a slash in it must not address a
		// different path.
		{
			"a client id is percent-encoded into the fallback URL", "a/b c", nil,
			thunderConfig.RegistrationEndpoint + "/a%2Fb%20c",
		},
		{
			"an empty client URI falls back rather than dialling the empty string", "abc123",
			&keymanager.Registration{AccessToken: "t"}, thunderConfig.RegistrationEndpoint + "/abc123",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			km, r := thunder(t, answer(200, map[string]any{}))
			_, err := km.GetKey(ctx, c.consumerKey, c.registration)
			require.NoError(t, err)
			assert.Equal(t, c.want, r.sent[0].URL)
		})
	}
}

func TestThunderID_GetKeyAuthenticatesWithTheRegistrationAccessToken(t *testing.T) {
	km, r := thunder(t, answer(200, map[string]any{"client_id": "abc123"}))
	_, err := km.GetKey(ctx, "abc123", &keymanager.Registration{AccessToken: "rat-xyz"})
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, r.sent[0].Method)
	assert.Equal(t, "Bearer rat-xyz", r.sent[0].Header.Get("Authorization"))
	assert.Empty(t, r.sent[0].Body, "a GET carries no body")
}

func TestThunderID_GetKeyStripsTheResponseOnlyMembers(t *testing.T) {
	km, _ := thunder(t, answer(200, map[string]any{
		"client_id": "abc123", "client_secret": "s3cret", "client_id_issued_at": 1, "client_secret_expires_at": 0,
		"registration_client_uri": "https://idp.example.com/x", "registration_access_token": "rat",
		"client_name": "My App", "grant_types": []string{"client_credentials"},
	}))
	key, err := km.GetKey(ctx, "abc123", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"client_name": "My App", "grant_types": []any{"client_credentials"}}, key.Properties)
	assert.Equal(t, "abc123", key.ConsumerKey, "the id is still reported, just not as a property")
	assert.Equal(t, keymanager.Registration{ClientURI: "https://idp.example.com/x", AccessToken: "rat"}, key.Registration,
		"the registration is reported from the response, for the caller to store")
}

func TestThunderID_ScopeComesBackAsAList(t *testing.T) {
	km, _ := thunder(t, answer(200, map[string]any{"client_id": "x", "scope": "openid  profile email"}))
	key, err := km.GetKey(ctx, "x", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"openid", "profile", "email"}, key.Properties["scope"], "repeated whitespace yields no empty entries")

	km, _ = thunder(t, answer(200, map[string]any{"client_id": "x"}))
	key, err = km.GetKey(ctx, "x", nil)
	require.NoError(t, err)
	assert.NotContains(t, key.Properties, "scope", "an absent scope stays absent rather than becoming an empty list")
}

func TestThunderID_UpdateKeyPutsTheNewPropertiesToTheClientURL(t *testing.T) {
	km, r := thunder(t, answer(200, map[string]any{"client_id": "abc123", "client_name": "Echoed"}))
	key, err := km.UpdateKey(ctx, "abc123", map[string]any{"client_name": "Renamed"},
		&keymanager.Registration{ClientURI: "https://idp.example.com/c/abc123", AccessToken: "rat"})
	require.NoError(t, err)
	assert.Equal(t, http.MethodPut, r.sent[0].Method)
	assert.Equal(t, "https://idp.example.com/c/abc123", r.sent[0].URL)
	assert.Equal(t, map[string]any{"client_id": "abc123", "client_name": "Renamed", "grant_types": []any{"client_credentials"}}, r.sent[0].json(t),
		"an RFC 7592 PUT replaces the client and names it, so the client id and grant are restated every time")
	assert.Equal(t, "Bearer rat", r.sent[0].Header.Get("Authorization"))
	assert.Equal(t, map[string]any{"client_name": "Renamed"}, key.Properties, "the request is authoritative for properties, not the echo")
}

func TestThunderID_DeleteKeyAcceptsAnyOfTheThreeSuccessStatuses(t *testing.T) {
	for _, status := range []int{200, 202, 204} {
		km, r := thunder(t, answer(status, nil))
		require.NoError(t, km.DeleteKey(ctx, "abc123", &keymanager.Registration{AccessToken: "rat"}), status)
		assert.Equal(t, http.MethodDelete, r.sent[0].Method)
		assert.Equal(t, thunderConfig.RegistrationEndpoint+"/abc123", r.sent[0].URL)
		assert.Empty(t, r.sent[0].Body, "DELETE (%d) carries no body", status)
	}
}

func TestThunderID_AnUpstreamStatusMapsToACoarseReason(t *testing.T) {
	cases := map[int]string{
		400: keymanager.ReasonRejected, 422: keymanager.ReasonRejected,
		401: keymanager.ReasonProvisioningCredentialRejected, 403: keymanager.ReasonProvisioningCredentialRejected,
		404: keymanager.ReasonClientNotFound, 409: keymanager.ReasonConflict, 429: keymanager.ReasonRateLimited,
		500: keymanager.ReasonUpstreamError, 503: keymanager.ReasonUpstreamError, 302: keymanager.ReasonUpstreamError,
	}
	for status, reason := range cases {
		km, _ := thunder(t, answer(status, map[string]any{"error": "invalid_request"}))
		_, err := km.CreateKey(ctx, map[string]any{"client_name": "x"})
		callErr := callError(t, err)
		assert.Equal(t, reason, callErr.Reason, "HTTP %d", status)
		assert.Equal(t, status, callErr.UpstreamStatus)
	}
}

func TestThunderID_TheUpstreamURLAndBodyStayInDetail(t *testing.T) {
	// The reason a REST layer maps to a status must not name an internal host or echo what the key
	// manager returned.
	km, _ := thunder(t, answer(500, map[string]any{"error_description": "internal db down on node-7"}))
	_, err := km.CreateKey(ctx, map[string]any{"client_name": "x"})
	callErr := callError(t, err)
	assert.Equal(t, keymanager.ReasonUpstreamError, callErr.Reason)
	assert.Equal(t, keymanager.ReasonUpstreamError, err.Error())
	assert.Contains(t, callErr.Detail, "idp.example.com", "the diagnosis is kept for the log")
	assert.Contains(t, callErr.Detail, "node-7")
}

func TestThunderID_TheRegistrationAccessTokenIsRedactedFromDetail(t *testing.T) {
	km, _ := thunder(t, answer(400, map[string]any{"error": "bad", "echo": "rat-long-secret-value"}))
	_, err := km.UpdateKey(ctx, "abc123", map[string]any{}, &keymanager.Registration{AccessToken: "rat-long-secret-value"})
	callErr := callError(t, err)
	assert.NotContains(t, callErr.Detail, "rat-long-secret-value")
	assert.Contains(t, callErr.Detail, "[REDACTED]")
}

func TestThunderID_ATransportFailureIsUnreachable(t *testing.T) {
	// DNS failure, refused connection, TLS mismatch, or the destination refused at dial time.
	km, _ := thunder(t, errors.New("dial tcp: lookup idp.example.com: no such host"))
	_, err := km.CreateKey(ctx, map[string]any{"client_name": "x"})
	callErr := callError(t, err)
	assert.Equal(t, keymanager.ReasonUnreachable, callErr.Reason)
	assert.Zero(t, callErr.UpstreamStatus)
}

func TestThunderID_AnErrorTheRequesterAlreadyClassifiedIsReturnedUnchanged(t *testing.T) {
	// Relabelling it as a connectivity problem would hide a rejected provisioning credential behind
	// "the key manager is down".
	original := &keymanager.CallError{Reason: keymanager.ReasonProvisioningCredentialRejected, Detail: "token request 401", UpstreamStatus: 401}
	km, _ := thunder(t, original)
	_, err := km.CreateKey(ctx, map[string]any{"client_name": "x"})
	assert.Same(t, original, err)
}

func TestThunderID_AFailedReadIsClassifiedLikeAFailedRegistration(t *testing.T) {
	km, _ := thunder(t, answer(404, nil))
	_, err := km.GetKey(ctx, "gone", nil)
	assert.Equal(t, keymanager.ReasonClientNotFound, callError(t, err).Reason)
}

func TestThunderID_ABodyThatIsNotJSONIsAnUpstreamError(t *testing.T) {
	km, _ := thunder(t, &keymanager.Response{Status: 201, Body: []byte("<html>ok</html>")})
	_, err := km.CreateKey(ctx, map[string]any{"client_name": "x"})
	assert.Equal(t, keymanager.ReasonUpstreamError, callError(t, err).Reason)
}

// ThunderID 1.0 answers registration with the app_id of the application it created and serves no
// RFC 7592 endpoint; the client is managed through its /applications API instead.
func thunderV1(t *testing.T, answers ...any) (keymanager.KeyManager, *recorder) {
	t.Helper()
	r := &recorder{answers: answers}
	cfg := thunderConfig
	cfg.RegistrationEndpoint = "https://idp.example.com/t/acme/oauth2/dcr/register"
	km, ok := keymanager.New("thunderid", cfg, r.request)
	require.True(t, ok)
	return km, r
}

func TestThunderID_AnApplicationIsManagedThroughTheApplicationsAPI(t *testing.T) {
	const appURL = "https://idp.example.com/t/acme/applications/app-1"
	km, _ := thunderV1(t, answer(201, map[string]any{"client_id": "abc123", "client_secret": "s3cret", "app_id": "app-1"}))
	key, err := km.CreateKey(ctx, map[string]any{"client_name": "My App"})
	require.NoError(t, err)
	assert.Equal(t, keymanager.Registration{ClientURI: appURL}, key.Registration, "the application's URL, and no access token")

	km, r := thunderV1(t, answer(200, map[string]any{
		"id": "app-1", "name": "My App", "clientId": "abc123",
		"inboundAuthConfig": []any{map[string]any{"type": "oauth2", "config": map[string]any{
			"grantTypes": []any{"client_credentials"}, "tokenEndpointAuthMethod": "client_secret_post",
		}}},
	}))
	key, err = km.GetKey(ctx, "abc123", &key.Registration)
	require.NoError(t, err)
	assert.Equal(t, appURL, r.sent[0].URL)
	assert.Equal(t, "abc123", key.ConsumerKey)
	assert.Equal(t, map[string]any{
		"client_name": "My App", "grant_types": []any{"client_credentials"}, "token_endpoint_auth_method": "client_secret_post",
	}, key.Properties, "read from the application document")

	km, r = thunderV1(t, answer(204, nil))
	require.NoError(t, km.DeleteKey(ctx, "abc123", &keymanager.Registration{ClientURI: appURL}))
	assert.Equal(t, http.MethodDelete, r.sent[0].Method)
	assert.Equal(t, appURL, r.sent[0].URL)

	km, r = thunderV1(t, answer(200, nil))
	_, err = km.UpdateKey(ctx, "abc123", map[string]any{"client_name": "x"}, &keymanager.Registration{ClientURI: appURL})
	var callErr *keymanager.CallError
	require.ErrorAs(t, err, &callErr)
	assert.Equal(t, keymanager.ReasonUnsupportedOperation, callErr.Reason, "an application does not take RFC 7591 metadata")
	assert.Empty(t, r.sent)
}
