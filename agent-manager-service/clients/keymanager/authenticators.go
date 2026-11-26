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

package keymanager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/wso2/agent-manager/agent-manager-service/pkg/ssrf"
)

const (
	requestTimeout   = 10 * time.Second
	maxResponseBytes = 1 << 20
)

// How the platform authenticates itself TO a key manager when it registers clients there: the
// platform acting as a privileged provisioning client, distinct from any end user, since
// registering an OAuth application over DCR needs the key manager's own admin or system credential.
// One mechanism, one Requester.
//
// No credential is ever logged, here or by callers: a client secret, password or minted access
// token in a log line becomes an attack surface the moment log storage is read.

// The provisioning authentication methods.
const (
	AuthClientCredentials = "client_credentials"
	AuthBasic             = "basic"
	AuthAPIKey            = "api_key"
)

// Response is a key manager's answer, read in full.
type Response struct {
	Status int
	Body   []byte
}

// Requester sends one request to a key manager. It adds the platform's provisioning credential
// unless anonymous is set or the request already carries its own credential.
//
// A caller-supplied Authorization header is never overwritten: RFC 7592 authenticates read, update
// and delete of one registered client with the registration access token issued for it, not with
// the platform's credential, so a driver sets that header and the requester steps aside (and does
// not even mint a provisioning token). anonymous covers the case a header cannot: a token request
// using client_secret_post carries the developer's credential in the body and sets no header at all.
// Only the credential is withheld.
type Requester func(req *http.Request, anonymous bool) (*Response, error)

// AuthConfig is the platform's provisioning credential for one key manager.
//
//	client_credentials  ClientID, ClientSecret, optional Scopes and Resource (RFC 8707)
//	basic               Username, Password
//	api_key             APIKey, optional HeaderName (Authorization when empty) and Scheme
type AuthConfig struct {
	Method       string
	ClientID     string
	ClientSecret string
	Scopes       []string
	Resource     string
	Username     string
	Password     string
	HeaderName   string
	Scheme       string
	APIKey       string
}

// NewRequester builds the requester for a provisioning credential, sending through client
// (ssrf.NewClient when nil). tokenEndpoint is where client_credentials
// obtains its token, normally the key manager's own token endpoint.
//
// Build one per key manager and keep it: client_credentials caches its token on the requester, and
// rebuilding per call would mean a token request per DCR call.
func NewRequester(auth AuthConfig, tokenEndpoint string, client *http.Client) (Requester, error) {
	if client == nil {
		client = ssrf.NewClient(requestTimeout)
	}
	switch auth.Method {
	case AuthClientCredentials:
		if auth.ClientID == "" || auth.ClientSecret == "" {
			return nil, fmt.Errorf("auth method %q requires a client id and a client secret", auth.Method)
		}
		c := &clientCredentials{
			client: client, tokenEndpoint: tokenEndpoint, clientID: auth.ClientID,
			clientSecret: auth.ClientSecret, scopes: auth.Scopes, resource: auth.Resource,
		}
		return c.request, nil
	case AuthBasic:
		if auth.Username == "" || auth.Password == "" {
			return nil, fmt.Errorf("auth method %q requires a username and a password", auth.Method)
		}
		return basicAuth(client, auth.Username, auth.Password), nil
	case AuthAPIKey:
		return apiKey(client, auth.HeaderName, auth.Scheme, auth.APIKey)
	default:
		return nil, fmt.Errorf("unknown auth method %q (expected one of: %s, %s, %s)",
			auth.Method, AuthClientCredentials, AuthBasic, AuthAPIKey)
	}
}

// Anonymous is the requester for a key manager the platform holds no credential for, such as a
// provision-type one: the only call it makes is the token request, which carries the developer's
// own credential.
func Anonymous(client *http.Client) Requester {
	if client == nil {
		client = ssrf.NewClient(requestTimeout)
	}
	return func(req *http.Request, _ bool) (*Response, error) {
		return send(client, req)
	}
}

// send sends one request through client, bounding its time and the size of the answer it reads.
// Any status is an answer: a key manager's 4xx is meaningful (invalid_redirect_uri and friends), not
// a transport failure, and the caller inspects it.
func send(client *http.Client, req *http.Request) (*Response, error) {
	ctx, cancel := context.WithTimeout(req.Context(), requestTimeout)
	defer cancel()
	res, err := client.Do(req.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxResponseBytes {
		// The server answered, so this is not a connectivity problem.
		return nil, &CallError{
			Reason: ReasonUpstreamError, UpstreamStatus: res.StatusCode, Message: "The token IdP's response was too large to read.",
			Detail: fmt.Sprintf("%s %s: response body exceeds %d bytes", req.Method, req.URL, maxResponseBytes),
		}
	}
	return &Response{Status: res.StatusCode, Body: body}, nil
}

// hasHeader reports whether h holds name, matched case-insensitively whatever spelling the caller
// used: header names are case-insensitive on the wire, and a case-sensitive check would attach a
// second, conflicting credential.
func hasHeader(h http.Header, name string) bool {
	for key := range h {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

// carriesOwnCredential reports whether a request must not be given the platform's credential.
func carriesOwnCredential(req *http.Request, anonymous bool) bool {
	return anonymous || hasHeader(req.Header, "Authorization")
}

// basicAuth is HTTP Basic (RFC 7617) against the key manager's registration endpoint.
func basicAuth(client *http.Client, username, password string) Requester {
	return func(req *http.Request, anonymous bool) (*Response, error) {
		if !carriesOwnCredential(req, anonymous) {
			req.SetBasicAuth(username, password)
		}
		return send(client, req)
	}
}

// httpTokenPattern is an RFC 9110 token, the shape of a header name.
var httpTokenPattern = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")

// reservedHeaders do not carry a credential: they decide where a request goes and how its body is
// framed. Letting a configured value set Host would let a key manager be reached at one address
// while presenting as another, which is precisely what the SSRF checks exist to prevent.
var reservedHeaders = []string{"host", "content-length", "transfer-encoding", "connection"}

// ValidateAPIKeyHeader checks that a header can carry an API key: a single HTTP token that is not
// one of the headers that route or frame a request. An empty name is accepted: it means the
// default, Authorization. The error is safe to show to an API caller.
func ValidateAPIKeyHeader(name string) error {
	if name == "" {
		return nil
	}
	if !httpTokenPattern.MatchString(name) {
		return errors.New(`header name must be a single HTTP header name, such as "Authorization" or "X-API-Key"`)
	}
	if slices.Contains(reservedHeaders, strings.ToLower(name)) {
		return fmt.Errorf("header name cannot be %q: that header controls how the request is routed, not who is making it", name)
	}
	return nil
}

// apiKey sends a fixed key in a named header: "Authorization: <scheme> <key>", or a bare
// "X-API-Key: <key>". Nothing is minted, cached or refreshed, because the credential is the header;
// that also makes it the one credential that never expires on its own.
//
// The scheme is kept apart from the key so the stored credential stays the secret alone, and a key
// can be rotated without retyping the scheme. A header of the same name the caller set wins
// (matched case-insensitively, so an RFC 7592 registration access token replaces a key configured in
// Authorization); a genuinely different header, X-API-Key alongside Authorization, is left alone.
func apiKey(client *http.Client, headerName, scheme, key string) (Requester, error) {
	if headerName == "" {
		headerName = "Authorization"
	}
	if err := ValidateAPIKeyHeader(headerName); err != nil {
		return nil, err
	}
	if key == "" {
		return nil, errors.New("the API key is required")
	}
	if strings.ContainsAny(key, "\r\n") {
		return nil, errors.New("the API key cannot contain a line break")
	}
	value := key
	if scheme = strings.TrimSpace(scheme); scheme != "" {
		value = scheme + " " + key
	}
	return func(req *http.Request, anonymous bool) (*Response, error) {
		if !anonymous && !hasHeader(req.Header, headerName) {
			req.Header.Set(headerName, value)
		}
		return send(client, req)
	}, nil
}

// clientCredentials obtains an access token at the key manager's token endpoint with the
// client_credentials grant, presenting its own credential with client_secret_basic, and caches the
// token until shortly before it expires. One client serves both the token fetch and the DCR calls,
// so keep-alive and the SSRF checks are shared.
type clientCredentials struct {
	client        *http.Client
	tokenEndpoint string
	clientID      string
	clientSecret  string
	scopes        []string
	resource      string

	// fetches makes concurrent misses share one token request rather than stampeding the key
	// manager; mu guards only the cached token, never a request.
	fetches singleflight.Group
	mu      sync.Mutex
	token   string
	expiry  time.Time
}

func (c *clientCredentials) request(req *http.Request, anonymous bool) (*Response, error) {
	if carriesOwnCredential(req, anonymous) {
		// No provisioning token is minted either: there is nothing here for it to authenticate.
		return send(c.client, req)
	}
	token, err := c.accessToken(req.Context())
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return send(c.client, req)
}

// accessToken returns the cached token, or fetches one. Concurrent misses share a single fetch.
func (c *clientCredentials) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	token, valid := c.token, c.token != "" && time.Now().Before(c.expiry)
	c.mu.Unlock()
	if valid {
		return token, nil
	}
	fetched, err, _ := c.fetches.Do("token", func() (any, error) { return c.fetchToken(ctx) })
	if err != nil {
		return "", err
	}
	return fetched.(string), nil //nolint:forcetypeassert // fetchToken returns only strings
}

// fetchToken requests a provisioning token with the client_credentials grant and caches it until
// shortly before it expires.
func (c *clientCredentials) fetchToken(ctx context.Context) (string, error) {
	form := url.Values{"grant_type": {"client_credentials"}}
	if len(c.scopes) > 0 {
		form.Set("scope", strings.Join(c.scopes, " "))
	}
	// RFC 8707 resource indicator: some key managers issue no token their registration endpoint
	// accepts without it.
	if c.resource != "" {
		form.Set("resource", c.resource)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", unreachable(fmt.Sprintf("token endpoint %s", c.tokenEndpoint), err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(c.clientID, c.clientSecret)

	res, err := send(c.client, req)
	if err != nil {
		// Transport-level: the token endpoint itself is unreachable.
		return "", unreachable(fmt.Sprintf("token endpoint %s", c.tokenEndpoint), err)
	}
	if res.Status != http.StatusOK {
		// Classified rather than returned as a bare error: a driver reports any unclassified failure
		// from a requester as unreachable, which would send whoever reads the log looking for a
		// connectivity problem. The key manager's own body is logged (bounded, with the client secret
		// redacted if it was echoed back): it is where the cause is. "invalid_target / no resource
		// parameter supplied" points at the RFC 8707 resource, "invalid_scope" at the scopes,
		// "invalid_client" at the credential: three different fixes a status alone cannot tell apart.
		reason := ReasonUpstreamError
		if res.Status == http.StatusBadRequest || res.Status == http.StatusUnauthorized || res.Status == http.StatusForbidden {
			reason = ReasonProvisioningCredentialRejected
		}
		return "", &CallError{Reason: reason, UpstreamStatus: res.Status, Message: upstreamMessage(res.Body, c.clientSecret), Detail: fmt.Sprintf(
			"token endpoint %s returned HTTP %d for client_id %q%s", c.tokenEndpoint, res.Status, c.clientID,
			bodySuffix(describeUpstreamBody(res.Body, c.clientSecret)),
		)}
	}
	data := decodeObject(res.Body)
	token := stringOf(data["access_token"])
	if token == "" {
		return "", &CallError{Reason: ReasonUpstreamError, UpstreamStatus: res.Status, Message: noAccessTokenMessage, Detail: fmt.Sprintf(
			"token endpoint %s returned HTTP 200 with no access_token: %s", c.tokenEndpoint,
			orDefault(describeUpstreamBody(res.Body, c.clientSecret), "(empty body)"),
		)}
	}
	ttl := positiveSeconds(data["expires_in"])
	if ttl == 0 {
		ttl = 300
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.token = token
	// Refreshed 30 seconds early, so a call in flight cannot be the one that finds the token just
	// expired.
	c.expiry = time.Now().Add(time.Duration(max(ttl-30, 1)) * time.Second)
	return token, nil
}
