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
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/wso2/agent-manager/agent-manager-service/audit"
	"github.com/wso2/agent-manager/agent-manager-service/clients/keymanager"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/httpx"
	"github.com/wso2/agent-manager/agent-manager-service/repositories"
	"github.com/wso2/agent-manager/agent-manager-service/spec"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

// Ported from the API Portal's OAuth2 keys (src/services/oauth2KeyService.js). An OAuth2 key is an
// OAuth2 client on one of the organization's token IdPs, registered there over DCR or, on a
// provision token IdP, created there by hand and recorded here. The client secret is returned once
// and never stored, so a token request carries it. The RFC 7592 registration access token is
// stored, encrypted, because later reads and deletes of the client authenticate with it.

const oauth2KeyMaxSecret = 4096

// OAuth2KeyService manages an organization's OAuth2 keys.
type OAuth2KeyService interface {
	// List returns the organization's OAuth2 keys as documents, without their properties.
	List(ctx context.Context, ouID string) (*spec.OAuth2KeyListResponse, error)
	// Get returns the key with the given handle, its properties read back from the token IdP.
	Get(ctx context.Context, ouID, handle string) (*spec.OAuth2KeyDocument, error)
	// Create registers or records a client on a token IdP under handle. The response carries the
	// client secret.
	Create(ctx context.Context, ouID, handle string, req *spec.OAuth2KeySpec) (*spec.OAuth2KeyDocument, error)
	// Delete deletes the client at the token IdP, then the key.
	Delete(ctx context.Context, ouID, handle string) error
	// GenerateToken requests an access token with the key's client ID and the supplied secret.
	GenerateToken(ctx context.Context, ouID, handle string, req *spec.OAuth2KeyTokenRequest) (*spec.OAuth2KeyTokenResponse, error)
}

type oauth2KeyService struct {
	repo      repositories.OAuth2KeyRepository
	tokenIdps TokenIdpService
	logger    *slog.Logger
}

// NewOAuth2KeyService constructs an OAuth2KeyService.
func NewOAuth2KeyService(repo repositories.OAuth2KeyRepository, tokenIdps TokenIdpService, logger *slog.Logger) OAuth2KeyService {
	return &oauth2KeyService{repo: repo, tokenIdps: tokenIdps, logger: logger}
}

func (s *oauth2KeyService) List(ctx context.Context, ouID string) (*spec.OAuth2KeyListResponse, error) {
	keys, err := s.repo.List(ctx, ouID)
	if err != nil {
		return nil, fmt.Errorf("failed to list OAuth2 keys: %w", err)
	}
	list := make([]spec.OAuth2KeyDocument, 0, len(keys))
	for i := range keys {
		list = append(list, oauth2KeyDocument(&keys[i], nil))
	}
	return &spec.OAuth2KeyListResponse{Count: int32(len(list)), List: list}, nil //nolint:gosec // bounded by the org's rows
}

func (s *oauth2KeyService) Get(ctx context.Context, ouID, handle string) (*spec.OAuth2KeyDocument, error) {
	key, idp, km, err := s.load(ctx, ouID, handle)
	if err != nil {
		return nil, err
	}
	// A driver with no read reports no properties rather than failing: the key is still there.
	properties := map[string]any{}
	read, err := s.withRegistration(ctx, key, func(r *keymanager.Registration) (*keymanager.Key, error) {
		return km.GetKey(ctx, key.ClientID, r)
	})
	switch {
	case err == nil:
		properties = declaredProperties(km.Properties(), read.Properties)
	case !hasReason(err, keymanager.ReasonUnsupportedOperation):
		return nil, err
	}
	doc := oauth2KeyDocument(key, properties)
	doc.Status.TokenEndpoint = utils.StrAsStrPointerIfNotEmpty(idp.Config.TokenEndpoint)
	return &doc, nil
}

func (s *oauth2KeyService) Create(ctx context.Context, ouID, handle string, req *spec.OAuth2KeySpec) (*spec.OAuth2KeyDocument, error) {
	if req == nil || strings.TrimSpace(req.TokenIdp) == "" {
		return nil, httpx.NewInvalidInputError("The spec.tokenIdp field is required.", "")
	}
	handle, err := documentName(handle, "OAuth2 key")
	if err != nil {
		return nil, err
	}
	// Checked before the client exists at the token IdP, so a taken name registers nothing there.
	if _, err := s.repo.Get(ctx, ouID, handle); err == nil {
		return nil, utils.ErrOAuth2KeyHandleTaken
	} else if !errors.Is(err, utils.ErrOAuth2KeyNotFound) {
		return nil, err
	}
	idp, km, err := s.tokenIdps.Driver(ctx, ouID, req.TokenIdp)
	if err != nil {
		return nil, err
	}
	if !idp.Enabled {
		return nil, utils.ErrTokenIdpDisabled
	}
	if err := validateKeyProperties(km.Properties(), req.Properties); err != nil {
		return nil, err
	}
	name, _ := req.Properties["client_name"].(string)
	if name = strings.TrimSpace(name); len(name) > tokenIdpMaxName {
		return nil, httpx.NewInvalidInputError("The client_name property must be at most 255 characters.", "")
	}

	key := &models.OAuth2Key{
		ID: uuid.Must(uuid.NewV7()), OUID: ouID, Handle: handle, TokenIdpID: idp.ID, DisplayName: name,
		TokenIdpHandle: idp.Handle, TokenIdpName: idp.DisplayName,
		CreatedBy: utils.StrAsStrPointerIfNotEmpty(audit.BuildEvent(ctx, audit.ActionOAuth2KeyCreate).ActorID),
	}
	// Recorded before the client exists at the token IdP: a client the platform issued must not
	// exist without a record of who asked for it.
	attempt, err := audit.Begin(ctx, audit.ActionOAuth2KeyCreate, oauth2KeyAuditOptions(key)...)
	if err != nil {
		return nil, err
	}
	issued, err := s.register(ctx, km, key, req.Properties)
	attempt.Complete(ctx, err, audit.Detail("clientId", key.ClientID))
	if err != nil {
		return nil, err
	}
	s.logger.Info("OAuth2 key created", "ouID", ouID, "key", key.Handle, "tokenIdp", idp.Handle)
	doc := oauth2KeyDocument(key, issued.Properties)
	doc.Status.ClientSecret = utils.StrAsStrPointerIfNotEmpty(issued.ConsumerSecret)
	doc.Status.TokenEndpoint = utils.StrAsStrPointerIfNotEmpty(idp.Config.TokenEndpoint)
	return &doc, nil
}

// register creates the client at the token IdP and records it. A client that cannot be recorded is
// deleted again: nothing here could reach it to revoke it later.
func (s *oauth2KeyService) register(ctx context.Context, km keymanager.KeyManager, key *models.OAuth2Key, properties map[string]any) (*keymanager.Key, error) {
	issued, err := km.CreateKey(ctx, properties)
	if err != nil {
		return nil, err
	}
	if issued.ConsumerKey == "" {
		return nil, &keymanager.CallError{
			Reason: keymanager.ReasonUpstreamError, Message: "Its registration response has no client_id.",
			Detail: km.Type() + ": registration returned no client_id",
		}
	}
	key.ClientID, key.Config.RegistrationClientURI = issued.ConsumerKey, issued.Registration.ClientURI
	if key.DisplayName == "" {
		key.DisplayName = issued.ConsumerKey
	}
	key.Secret = issued.Registration.AccessToken
	if err = s.repo.Create(ctx, key); err != nil {
		if rollbackErr := km.DeleteKey(ctx, issued.ConsumerKey, &issued.Registration); rollbackErr != nil {
			s.logger.Error("Orphaned OAuth2 client: registered at the token IdP, not recorded, and not rolled back. Delete it at the token IdP.",
				"ouID", key.OUID, "tokenIdp", key.TokenIdpHandle, "clientId", issued.ConsumerKey, "error", rollbackErr)
		}
		return nil, err
	}
	return issued, nil
}

func (s *oauth2KeyService) Delete(ctx context.Context, ouID, handle string) error {
	// Deleting works through a disabled token IdP, or disabling one would strand its clients.
	key, _, km, err := s.load(ctx, ouID, handle)
	if err != nil {
		return err
	}
	attempt, err := audit.Begin(ctx, audit.ActionOAuth2KeyDelete,
		append(oauth2KeyAuditOptions(key), audit.Detail("clientId", key.ClientID))...)
	if err != nil {
		return err
	}
	// The client first: dropping the key before the token IdP confirms would leave a live client
	// nothing here can reach. One already gone is the state asked for.
	_, err = s.withRegistration(ctx, key, func(r *keymanager.Registration) (*keymanager.Key, error) {
		return nil, km.DeleteKey(ctx, key.ClientID, r)
	})
	if hasReason(err, keymanager.ReasonClientNotFound) {
		s.logger.Warn("OAuth2 client already absent at the token IdP; deleting the key only", "ouID", ouID, "key", key.Handle)
		err = nil
	}
	if err == nil {
		err = s.repo.Delete(ctx, ouID, key.ID)
	}
	attempt.Complete(ctx, err)
	if err != nil {
		return err
	}
	s.logger.Info("OAuth2 key deleted", "ouID", ouID, "key", key.Handle)
	return nil
}

func (s *oauth2KeyService) GenerateToken(ctx context.Context, ouID, handle string, req *spec.OAuth2KeyTokenRequest) (*spec.OAuth2KeyTokenResponse, error) {
	if req == nil || req.ClientSecret == "" || len(req.ClientSecret) > oauth2KeyMaxSecret {
		return nil, httpx.NewInvalidInputError("The clientSecret field is required, and at most 4096 characters.", "")
	}
	if req.ValidityPeriod != nil && *req.ValidityPeriod < 1 {
		return nil, httpx.NewInvalidInputError("The validityPeriod field must be at least 1 second.", "")
	}
	key, idp, km, err := s.load(ctx, ouID, handle)
	if err != nil {
		return nil, err
	}
	if !idp.Enabled {
		return nil, utils.ErrTokenIdpDisabled
	}

	// Where the secret goes is the client's own registration; sent the wrong way it earns a bare 401,
	// indistinguishable from a wrong secret. A failed or empty read falls back to
	// client_secret_basic, which is what a server assumes when a registration does not say.
	meta := map[string]any{}
	if read, err := s.withRegistration(ctx, key, func(r *keymanager.Registration) (*keymanager.Key, error) {
		return km.GetKey(ctx, key.ClientID, r)
	}); err == nil {
		meta = read.Properties
	} else if hasReason(err, keymanager.ReasonClientNotFound) {
		return nil, err
	} else {
		s.logger.Debug("Could not read the OAuth2 client back before requesting a token", "key", key.Handle, "error", err)
	}
	if grants := stringList(meta["grant_types"]); len(grants) > 0 && !slices.Contains(grants, keymanager.GrantTypeClientCredentials) {
		return nil, &refusal{sentinel: utils.ErrOAuth2KeyCannotGetToken, message: "This client is not registered for the client " +
			"credentials grant, so it cannot get a token here. It is registered for: " + strings.Join(grants, ", ") + "."}
	}
	opts := keymanager.TokenOptions{Scopes: uniqueTrimmed(req.Scopes)}
	opts.AuthMethod, _ = meta["token_endpoint_auth_method"].(string)
	if req.ValidityPeriod != nil {
		opts.ValidityPeriod = int(*req.ValidityPeriod)
	}

	// Recorded without the token: that one was issued is worth keeping, the token belongs in no log.
	attempt, err := audit.Begin(ctx, audit.ActionOAuth2KeyGenerateToken,
		append(oauth2KeyAuditOptions(key), audit.Detail("clientId", key.ClientID), audit.Detail("scopes", opts.Scopes))...)
	if err != nil {
		return nil, err
	}
	token, err := km.RequestToken(ctx, key.ClientID, req.ClientSecret, opts)
	if err != nil && opts.AuthMethod == "" && hasReason(err, keymanager.ReasonTokenRequestRejected) {
		// The client's method is unknown (a client made at the token IdP, or one that could not be read
		// back), and some take the secret only in the body. Tried once that way, as golang.org/x/oauth2
		// does when it auto-detects; a wrong secret fails both ways and keeps the first answer.
		opts.AuthMethod = "client_secret_post"
		if retried, retryErr := km.RequestToken(ctx, key.ClientID, req.ClientSecret, opts); retryErr == nil {
			token, err = retried, nil
		}
	}
	if err == nil && !isJWT(token.AccessToken) {
		err = &refusal{sentinel: utils.ErrOAuth2KeyCannotGetToken, message: "The token IdP issued an opaque access token. Only JWT " +
			"access tokens are supported: configure this client at the token IdP to issue JWT access tokens."}
	}
	attempt.Complete(ctx, err)
	if err != nil {
		return nil, err
	}
	s.logger.Info("OAuth2 key token issued", "ouID", ouID, "key", key.Handle, "tokenIdp", key.TokenIdpHandle)
	return &spec.OAuth2KeyTokenResponse{
		AccessToken: token.AccessToken, TokenType: token.TokenType,
		ExpiresIn: int32(min(token.ExpiresIn, 1<<31-1)), //nolint:gosec // clamped to int32
		Scopes:    strings.Fields(token.Scope),
	}, nil
}

// isJWT tells a JWT from an opaque access token. It verifies nothing: the signature is for the
// resource server that receives the token to check.
func isJWT(token string) bool {
	_, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	return err == nil
}

// load reads a key with its stored registration token, and builds its token IdP's driver.
func (s *oauth2KeyService) load(ctx context.Context, ouID, handle string) (*models.OAuth2Key, *models.TokenIdp, keymanager.KeyManager, error) {
	key, err := s.repo.GetWithSecret(ctx, ouID, strings.TrimSpace(handle))
	if err != nil {
		return nil, nil, nil, err
	}
	idp, km, err := s.tokenIdps.Driver(ctx, ouID, key.TokenIdpHandle)
	if err != nil {
		return nil, nil, nil, err
	}
	return key, idp, km, nil
}

// withRegistration runs an RFC 7592 call on the key's client with its stored registration, and
// keeps that registration current. RFC 7592 lets a token IdP issue a new access token on any call
// (Keycloak does on every update and refuses the old one at once), so a new one is stored. A stored
// token the token IdP no longer accepts is dropped, and the call retried once with the platform's
// provisioning credential.
func (s *oauth2KeyService) withRegistration(ctx context.Context, key *models.OAuth2Key, call func(*keymanager.Registration) (*keymanager.Key, error)) (*keymanager.Key, error) {
	reg := &keymanager.Registration{ClientURI: key.Config.RegistrationClientURI, AccessToken: key.Secret}
	result, err := call(reg)
	if err != nil && reg.AccessToken != "" && hasReason(err, keymanager.ReasonProvisioningCredentialRejected) {
		s.logger.Warn("Stored registration token rejected; retrying with the provisioning credential", "key", key.Handle)
		reg = &keymanager.Registration{ClientURI: reg.ClientURI}
		s.saveRegistration(ctx, key, "")
		result, err = call(reg)
	}
	if err == nil && result != nil && result.Registration.AccessToken != "" && result.Registration.AccessToken != reg.AccessToken {
		if uri := result.Registration.ClientURI; uri != "" {
			key.Config.RegistrationClientURI = uri
		}
		s.saveRegistration(ctx, key, result.Registration.AccessToken)
	}
	return result, err
}

// saveRegistration stores a new registration token, or removes the stored one when token is empty.
// Best effort: the call it follows has succeeded, and a stale token is recovered from next time.
func (s *oauth2KeyService) saveRegistration(ctx context.Context, key *models.OAuth2Key, token string) {
	key.Secret = token
	if err := s.repo.SetRegistration(ctx, key); err != nil {
		s.logger.Error("Failed to store the OAuth2 key's registration token", "key", key.Handle, "error", err)
	}
}

// validateKeyProperties checks submitted against the properties the driver declares: none undeclared,
// every required one present (requiredWhen included), each of its declared type, and a choice among
// a property's options. A token IdP rejecting what got through says so in its own words, but only
// after a round trip, and some accept a malformed member silently.
func validateKeyProperties(declared []keymanager.Property, submitted map[string]any) error {
	byName := make(map[string]keymanager.Property, len(declared))
	for _, p := range declared {
		byName[p.Name] = p
	}
	var unknown, missing []string
	for name := range submitted {
		if _, ok := byName[name]; !ok {
			unknown = append(unknown, name)
		}
	}
	for _, p := range declared {
		if p.Required && isEmptyProperty(submitted[p.Name]) {
			missing = append(missing, p.Name)
		}
	}
	slices.Sort(unknown)
	switch {
	case len(unknown) > 0:
		return httpx.NewInvalidInputError("This token IdP does not accept the properties: "+strings.Join(unknown, ", ")+".", "")
	case len(missing) > 0:
		return httpx.NewInvalidInputError("Missing required properties: "+strings.Join(missing, ", ")+".", "")
	}
	for _, p := range declared {
		if when := p.RequiredWhen; when != nil && isEmptyProperty(submitted[p.Name]) && requiredNow(p, submitted) {
			return httpx.NewInvalidInputError(fmt.Sprintf("%s is required when %s is %s.", p.Name, when.Property,
				strings.Join(when.AnyOf, " or ")), "")
		}
	}
	for name, value := range submitted {
		p := byName[name]
		if isEmptyProperty(value) {
			continue
		}
		if problem := propertyTypeProblem(p.Type, value); problem != "" {
			return httpx.NewInvalidInputError(fmt.Sprintf("The %s property must be %s.", name, problem), "")
		}
		if len(p.Options) == 0 {
			continue
		}
		values := stringList(value)
		if s, ok := value.(string); ok {
			values = []string{s}
		}
		for _, v := range values {
			if !slices.ContainsFunc(p.Options, func(o keymanager.Option) bool { return o.Value == v }) {
				return httpx.NewInvalidInputError(fmt.Sprintf("%q does not accept %q.", name, v), "")
			}
		}
	}
	return nil
}

// requiredNow reports whether p's requiredWhen condition holds for submitted.
func requiredNow(p keymanager.Property, submitted map[string]any) bool {
	if p.RequiredWhen == nil {
		return false
	}
	current, _ := submitted[p.RequiredWhen.Property].(string)
	return slices.Contains(p.RequiredWhen.AnyOf, current)
}

// propertyTypeProblem says what value should have been for a property of type typ, or "" when it is
// that already. A JSON number decodes as float64.
func propertyTypeProblem(typ string, value any) string {
	switch typ {
	case keymanager.PropertyTypeString, keymanager.PropertyTypeSelect:
		if _, ok := value.(string); !ok {
			return "a string"
		}
	case keymanager.PropertyTypeURI:
		s, _ := value.(string)
		if u, err := url.Parse(s); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "an absolute http(s) URL"
		}
	case keymanager.PropertyTypeNumber:
		if _, ok := value.(float64); !ok {
			return "a number"
		}
	case keymanager.PropertyTypeBoolean:
		if _, ok := value.(bool); !ok {
			return "true or false"
		}
	case keymanager.PropertyTypeStringList, keymanager.PropertyTypeMultiselect:
		items, ok := value.([]any)
		if ok && len(stringList(items)) == len(items) {
			return ""
		}
		return "a list of strings"
	}
	return ""
}

// declaredProperties keeps the members of a client read back from the token IdP that its type
// declares: the API's properties are those, and a token IdP answers with many more of its own.
func declaredProperties(declared []keymanager.Property, read map[string]any) map[string]any {
	out := make(map[string]any, len(declared))
	for _, p := range declared {
		if v, ok := read[p.Name]; ok {
			out[p.Name] = v
		}
	}
	return out
}

func isEmptyProperty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(t) == ""
	case []any:
		return len(t) == 0
	}
	return false
}

// stringList reads a JSON array of strings; anything else is empty.
func stringList(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func hasReason(err error, reason string) bool {
	var callErr *keymanager.CallError
	return errors.As(err, &callErr) && callErr.Reason == reason
}

// oauth2KeyDocument renders an OAuth2 key as its document, with properties when they were read
// from the token IdP. The client secret and token endpoint are the caller's to add.
func oauth2KeyDocument(key *models.OAuth2Key, properties map[string]any) spec.OAuth2KeyDocument {
	uid, created, updated := key.ID.String(), key.CreatedAt, key.UpdatedAt
	return spec.OAuth2KeyDocument{
		ApiVersion: utils.DocumentGroupVersion,
		Kind:       utils.KindOAuth2Key,
		Metadata: spec.DocumentMetadata{
			Name: key.Handle, Uid: &uid, CreationTimestamp: &created, UpdateTimestamp: &updated, CreatedBy: key.CreatedBy,
		},
		Spec: spec.OAuth2KeySpec{TokenIdp: key.TokenIdpHandle, Properties: properties},
		Status: &spec.OAuth2KeyStatus{
			DisplayName: key.DisplayName, TokenIdpDisplayName: key.TokenIdpName, ClientId: key.ClientID,
		},
	}
}

// oauth2KeyAuditOptions describes an OAuth2 key for its audit record, never a secret or token.
func oauth2KeyAuditOptions(key *models.OAuth2Key) []audit.Option {
	return []audit.Option{
		audit.Org(key.OUID),
		audit.ResourceNamed(audit.ResourceOAuth2Key, key.Handle, key.DisplayName),
		audit.Detail("keyHandle", key.Handle),
		audit.Detail("displayName", key.DisplayName),
		audit.Detail("tokenIdpHandle", key.TokenIdpHandle),
	}
}
