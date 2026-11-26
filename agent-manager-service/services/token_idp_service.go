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
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/wso2/agent-manager/agent-manager-service/audit"
	"github.com/wso2/agent-manager/agent-manager-service/clients/keymanager"

	// Registers the built-in key manager drivers.
	_ "github.com/wso2/agent-manager/agent-manager-service/clients/keymanager/drivers"
	"github.com/wso2/agent-manager/agent-manager-service/config"
	"github.com/wso2/agent-manager/agent-manager-service/models"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/httpx"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/oidc"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/ssrf"
	"github.com/wso2/agent-manager/agent-manager-service/repositories"
	"github.com/wso2/agent-manager/agent-manager-service/spec"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

// Ported from the API Portal's key manager registration (src/services/keyManagerService.js). A token
// IdP is an OAuth2 authorization server that issues tokens for an organization's applications. One
// registered with provisioning lets the platform register OAuth2 applications on it over Dynamic
// Client Registration; one without (type provision) only records client IDs created there.

// reservedTokenIdpHandles are owned by static sibling routes under /token-idps/, so no token IdP may
// hold them: GET /token-idps/types would never reach it.
var reservedTokenIdpHandles = []string{"types", "discovery"}

const (
	tokenIdpMaxName   = 255
	tokenIdpMaxURL    = 2048
	tokenIdpMaxSecret = 4096
	tokenIdpMaxScheme = 64

	tokenIdpDiscoveryFailed = "The discovery document could not be read from that URL. Check the address, or enter the endpoints by hand."

	tokenIdpProvisioningAddImmutable = "This token IdP was created without application registration, so its applications " +
		"are created in the identity server and recorded here. That cannot be changed after creation. Register a new token IdP instead."
	tokenIdpTypeImmutable = "A token IdP's type cannot be changed after it is created: applications already registered " +
		"through it exist at the original identity server, and a different driver cannot manage them. Register a new token IdP instead."
)

// TokenIdpService manages an organization's token IdPs.
type TokenIdpService interface {
	// List returns the organization's token IdPs as documents.
	List(ctx context.Context, ouID string) (*spec.TokenIdpListResponse, error)
	// Get returns the token IdP with the given handle.
	Get(ctx context.Context, ouID, handle string) (*spec.TokenIdpDocument, error)
	// Create registers a token IdP under handle.
	Create(ctx context.Context, ouID, handle string, req *spec.TokenIdpSpec) (*spec.TokenIdpDocument, error)
	// Update replaces the token IdP's spec. Enabled and provisioning left out keep their stored
	// values, and a provisioning secret left out keeps the stored one while the authentication
	// method is unchanged.
	Update(ctx context.Context, ouID, handle string, req *spec.TokenIdpSpec) (*spec.TokenIdpDocument, error)
	// Delete removes the token IdP and its stored credential.
	Delete(ctx context.Context, ouID, handle string) error
	// Types lists the key manager drivers this build ships.
	Types() *spec.TokenIdpTypeListResponse
	// Discover reads the token and registration endpoints from a discovery document.
	// Nothing is stored.
	Discover(ctx context.Context, rawURL string) (*spec.TokenIdpDiscoveryResponse, error)
	// Driver builds the driver for the token IdP with the given handle, authenticated with its
	// provisioning credential.
	Driver(ctx context.Context, ouID, handle string) (*models.TokenIdp, keymanager.KeyManager, error)
}

type tokenIdpService struct {
	repo repositories.TokenIdpRepository
	// allowPrivate skips the SSRF checks on endpoints and discovery (local development only).
	allowPrivate bool
	logger       *slog.Logger
}

// NewTokenIdpService constructs a TokenIdpService.
func NewTokenIdpService(repo repositories.TokenIdpRepository, cfg config.Config, logger *slog.Logger) TokenIdpService {
	return &tokenIdpService{repo: repo, allowPrivate: cfg.TokenIdpAllowPrivateEndpoints, logger: logger}
}

// refusal is a request refused because of a token IdP's or an OAuth2 key's current state rather
// than its shape. Error is the message shown to the caller; errors.Is matches the classification.
type refusal struct {
	sentinel error
	message  string
}

func (e *refusal) Error() string { return e.message }
func (e *refusal) Unwrap() error { return e.sentinel }

func refuseTokenIdpChange(message string) error {
	return &refusal{sentinel: utils.ErrTokenIdpImmutable, message: message}
}

func (s *tokenIdpService) List(ctx context.Context, ouID string) (*spec.TokenIdpListResponse, error) {
	idps, err := s.repo.List(ctx, ouID)
	if err != nil {
		return nil, fmt.Errorf("failed to list token IdPs: %w", err)
	}
	list := make([]spec.TokenIdpDocument, 0, len(idps))
	for i := range idps {
		list = append(list, tokenIdpDocument(&idps[i]))
	}
	return &spec.TokenIdpListResponse{Count: int32(len(list)), List: list}, nil //nolint:gosec // bounded by the org's rows
}

func (s *tokenIdpService) Get(ctx context.Context, ouID, handle string) (*spec.TokenIdpDocument, error) {
	idp, err := s.repo.GetByHandle(ctx, ouID, strings.TrimSpace(handle))
	if err != nil {
		return nil, err
	}
	doc := tokenIdpDocument(idp)
	return &doc, nil
}

func (s *tokenIdpService) Create(ctx context.Context, ouID, handle string, req *spec.TokenIdpSpec) (*spec.TokenIdpDocument, error) {
	if req == nil {
		return nil, httpx.NewInvalidInputError("The spec is required.", "")
	}
	handle, err := documentName(handle, "token IdP", reservedTokenIdpHandles...)
	if err != nil {
		return nil, err
	}
	displayName, err := tokenIdpDisplayName(req.DisplayName)
	if err != nil {
		return nil, err
	}
	tokenEndpoint, err := s.dialableURL(ctx, req.TokenEndpoint, "tokenEndpoint")
	if err != nil {
		return nil, err
	}

	idp := &models.TokenIdp{
		OUID: ouID, Handle: handle, DisplayName: displayName, Enabled: req.Enabled == nil || *req.Enabled,
		DriverType: models.TokenIdpDriverProvision, Config: models.TokenIdpConfig{TokenEndpoint: tokenEndpoint},
	}
	secretChanged := false
	// Validated before anything is written, so a rejected provisioning block leaves no half-made
	// token IdP behind.
	if req.Provisioning != nil {
		if secretChanged, err = s.applyProvisioning(ctx, idp, req.Provisioning, false); err != nil {
			return nil, err
		}
	}
	actor := utils.StrAsStrPointerIfNotEmpty(audit.BuildEvent(ctx, audit.ActionTokenIdpCreate).ActorID)
	idp.CreatedBy, idp.UpdatedBy = actor, actor

	attempt, err := audit.Begin(ctx, audit.ActionTokenIdpCreate, tokenIdpAuditOptions(idp, secretChanged)...)
	if err != nil {
		return nil, err
	}
	err = s.repo.Create(ctx, idp)
	attempt.Complete(ctx, err)
	if err != nil {
		return nil, err
	}
	s.logger.Info("Token IdP registered", "ouID", ouID, "tokenIdp", idp.Handle, "type", idp.DriverType)
	doc := tokenIdpDocument(idp)
	return &doc, nil
}

func (s *tokenIdpService) Update(ctx context.Context, ouID, handle string, req *spec.TokenIdpSpec) (*spec.TokenIdpDocument, error) {
	if req == nil {
		return nil, httpx.NewInvalidInputError("The spec is required.", "")
	}
	idp, err := s.repo.GetByHandle(ctx, ouID, strings.TrimSpace(handle))
	if err != nil {
		return nil, err
	}

	// The driver decides where applications live. Giving a provision token IdP a provisioning block
	// would have the platform manage clients it never created; another driver could not manage the
	// clients the first one registered.
	if req.Provisioning != nil {
		if idp.DriverType == models.TokenIdpDriverProvision {
			return nil, refuseTokenIdpChange(tokenIdpProvisioningAddImmutable)
		}
		if strings.TrimSpace(req.Provisioning.Type) != idp.DriverType {
			return nil, refuseTokenIdpChange(tokenIdpTypeImmutable)
		}
	}

	if idp.DisplayName, err = tokenIdpDisplayName(req.DisplayName); err != nil {
		return nil, err
	}
	if req.Enabled != nil {
		idp.Enabled = *req.Enabled
	}
	// Only a change is checked, so a token IdP saved under a looser policy can still be edited.
	if endpoint := strings.TrimSpace(req.TokenEndpoint); endpoint != idp.Config.TokenEndpoint {
		if idp.Config.TokenEndpoint, err = s.dialableURL(ctx, endpoint, "tokenEndpoint"); err != nil {
			return nil, err
		}
	}
	secretChanged := false
	if req.Provisioning != nil {
		if secretChanged, err = s.applyProvisioning(ctx, idp, req.Provisioning, true); err != nil {
			return nil, err
		}
	}
	idp.UpdatedBy = utils.StrAsStrPointerIfNotEmpty(audit.BuildEvent(ctx, audit.ActionTokenIdpUpdate).ActorID)

	attempt, err := audit.Begin(ctx, audit.ActionTokenIdpUpdate, tokenIdpAuditOptions(idp, secretChanged)...)
	if err != nil {
		return nil, err
	}
	err = s.repo.Update(ctx, idp)
	attempt.Complete(ctx, err)
	if err != nil {
		return nil, err
	}
	s.logger.Info("Token IdP updated", "ouID", ouID, "tokenIdp", idp.Handle)
	doc := tokenIdpDocument(idp)
	return &doc, nil
}

func (s *tokenIdpService) Delete(ctx context.Context, ouID, handle string) error {
	idp, err := s.repo.GetByHandle(ctx, ouID, strings.TrimSpace(handle))
	if err != nil {
		return err
	}
	attempt, err := audit.Begin(ctx, audit.ActionTokenIdpDelete, tokenIdpAuditOptions(idp, false)...)
	if err != nil {
		return err
	}
	err = s.repo.Delete(ctx, ouID, idp.ID)
	attempt.Complete(ctx, err)
	if err != nil {
		return err
	}
	s.logger.Info("Token IdP deleted", "ouID", ouID, "tokenIdp", idp.Handle)
	return nil
}

func (s *tokenIdpService) Types() *spec.TokenIdpTypeListResponse {
	options := keymanager.TypeOptions()
	list := make([]spec.TokenIdpType, 0, len(options))
	for _, o := range options {
		list = append(list, spec.TokenIdpType{
			Type: o.Type, Label: o.Label, KeyCreation: o.KeyCreation, KeyProperties: toKeyProperties(o.Properties),
		})
	}
	return &spec.TokenIdpTypeListResponse{Count: int32(len(list)), List: list} //nolint:gosec // bounded by the drivers this build ships
}

func (s *tokenIdpService) Discover(ctx context.Context, rawURL string) (*spec.TokenIdpDiscoveryResponse, error) {
	doc, err := oidc.Discover(ctx, rawURL, s.allowPrivate)
	if err == nil && doc.TokenEndpoint == "" && doc.RegistrationEndpoint == "" {
		err = errDiscoveryNoEndpoints
	}
	if err != nil {
		// Logged, not returned: the cause can describe the network the platform runs in.
		s.logger.Warn("Token IdP discovery failed", "error", err)
		return nil, httpx.NewInvalidInputError(discoveryFailure(err), "")
	}
	return &spec.TokenIdpDiscoveryResponse{
		TokenEndpoint:        utils.StrAsStrPointerIfNotEmpty(doc.TokenEndpoint),
		RegistrationEndpoint: utils.StrAsStrPointerIfNotEmpty(doc.RegistrationEndpoint),
	}, nil
}

// errDiscoveryNoEndpoints is a discovery document that names neither endpoint a token IdP needs.
var errDiscoveryNoEndpoints = errors.New("the discovery document names no token or registration endpoint")

// discoveryFailure is what to tell the caller about a failed discovery. pkg/oidc words each failure
// for a client after ssrf.ErrInvalidURL, keeping the network's own errors out, so that part is
// passed on; anything else is described only generally.
func discoveryFailure(err error) string {
	cause := ""
	switch {
	case errors.Is(err, errDiscoveryNoEndpoints):
		cause = err.Error()
	case errors.Is(err, ssrf.ErrInvalidURL):
		cause = strings.TrimPrefix(err.Error(), ssrf.ErrInvalidURL.Error()+": ")
	}
	if cause == "" || strings.Contains(cause, "://") {
		return tokenIdpDiscoveryFailed
	}
	return strings.Replace(tokenIdpDiscoveryFailed, "that URL.", "that URL: "+cause+".", 1)
}

func (s *tokenIdpService) Driver(ctx context.Context, ouID, handle string) (*models.TokenIdp, keymanager.KeyManager, error) {
	idp, err := s.repo.GetWithSecret(ctx, ouID, strings.TrimSpace(handle))
	if err != nil {
		return nil, nil, err
	}
	// nil sends through pkg/ssrf; requests are time-bounded by the driver either way.
	var client *http.Client
	if s.allowPrivate {
		client = &http.Client{}
	}
	request := keymanager.Anonymous(client)
	if idp.DriverType != models.TokenIdpDriverProvision {
		secret := idp.Secret
		cfg := idp.Config
		auth := keymanager.AuthConfig{
			Method: cfg.AuthMethod, ClientID: cfg.ClientID, Scopes: cfg.Scopes, Resource: cfg.Resource,
			Username: cfg.Username, HeaderName: cfg.HeaderName, Scheme: cfg.Scheme,
		}
		switch cfg.AuthMethod {
		case keymanager.AuthClientCredentials:
			auth.ClientSecret = secret
		case keymanager.AuthBasic:
			auth.Password = secret
		case keymanager.AuthAPIKey:
			auth.APIKey = secret
		}
		if request, err = keymanager.NewRequester(auth, cfg.TokenEndpoint, client); err != nil {
			return nil, nil, fmt.Errorf("token IdP %q has an unusable provisioning credential: %w", idp.Handle, err)
		}
	}
	km, ok := keymanager.New(idp.DriverType, keymanager.Config{
		TokenEndpoint: idp.Config.TokenEndpoint, RegistrationEndpoint: idp.Config.RegistrationEndpoint,
	}, request)
	if !ok {
		return nil, nil, fmt.Errorf("token IdP %q uses driver %q, which this build does not provide", idp.Handle, idp.DriverType)
	}
	return idp, km, nil
}

// applyProvisioning validates p and writes it onto idp. On update, a secret left out keeps the stored
// one while the method is unchanged. It reports whether a new secret was supplied.
func (s *tokenIdpService) applyProvisioning(ctx context.Context, idp *models.TokenIdp, p *spec.TokenIdpProvisioning, isUpdate bool) (bool, error) {
	typ := strings.TrimSpace(p.Type)
	if !slices.Contains(keymanager.Types(), typ) {
		return false, httpx.NewInvalidInputError(
			fmt.Sprintf("Unknown token IdP type %q. This build provides: %s.", typ, strings.Join(registeringTypes(), ", ")),
			"",
		)
	}
	// provision registers nothing, so a provisioning block naming it is a contradiction: leave the
	// block out instead.
	if typ == models.TokenIdpDriverProvision {
		return false, httpx.NewInvalidInputError(
			"provisioning.type must be a type that registers applications. Leave provisioning out for a token IdP "+
				"whose applications are created in the identity server.", "")
	}
	registration, err := s.dialableURL(ctx, p.RegistrationEndpoint, "provisioning.registrationEndpoint")
	if err != nil {
		return false, err
	}

	method := p.Auth.Method
	held := isUpdate && idp.Config.AuthMethod == method && idp.SecretID != nil
	cfg := models.TokenIdpConfig{TokenEndpoint: idp.Config.TokenEndpoint, RegistrationEndpoint: registration, AuthMethod: method}
	var secret string
	var missing []string
	switch method {
	case keymanager.AuthClientCredentials:
		cfg.ClientID = trimmed(p.Auth.ClientId)
		cfg.Scopes = uniqueTrimmed(p.Auth.Scopes)
		cfg.Resource = trimmed(p.Auth.Resource)
		if cfg.ClientID == "" {
			missing = append(missing, "auth.clientId")
		}
		secret = utils.StrPointerAsStr(p.Auth.ClientSecret, "")
		if secret == "" && !held {
			missing = append(missing, "auth.clientSecret")
		}
	case keymanager.AuthBasic:
		cfg.Username = trimmed(p.Auth.Username)
		if cfg.Username == "" {
			missing = append(missing, "auth.username")
		}
		secret = utils.StrPointerAsStr(p.Auth.Password, "")
		if secret == "" && !held {
			missing = append(missing, "auth.password")
		}
	case keymanager.AuthAPIKey:
		cfg.HeaderName = trimmed(p.Auth.HeaderName)
		cfg.Scheme = trimmed(p.Auth.Scheme)
		if cfg.HeaderName != "" {
			if err := keymanager.ValidateAPIKeyHeader(cfg.HeaderName); err != nil {
				return false, httpx.NewInvalidInputError("auth.headerName: "+err.Error(), "")
			}
		}
		secret = utils.StrPointerAsStr(p.Auth.ApiKey, "")
		if secret == "" && !held {
			missing = append(missing, "auth.apiKey")
		}
	default:
		return false, httpx.NewInvalidInputError(fmt.Sprintf("auth.method must be one of: %s, %s, %s.",
			keymanager.AuthClientCredentials, keymanager.AuthBasic, keymanager.AuthAPIKey), "")
	}
	if len(missing) > 0 {
		return false, httpx.NewInvalidInputError(fmt.Sprintf("Missing required field(s) for auth.method %q: %s.",
			method, strings.Join(missing, ", ")), "")
	}
	for _, f := range []struct {
		name, value string
		max         int
	}{
		{"auth.clientId", cfg.ClientID, tokenIdpMaxName},
		{"auth.username", cfg.Username, tokenIdpMaxName},
		{"auth.headerName", cfg.HeaderName, tokenIdpMaxName},
		{"auth.scheme", cfg.Scheme, tokenIdpMaxScheme},
		{"auth.resource", cfg.Resource, tokenIdpMaxURL},
	} {
		if len(f.value) > f.max {
			return false, httpx.NewInvalidInputError(fmt.Sprintf("The %s field must be at most %d characters.", f.name, f.max), "")
		}
	}
	if len(secret) > tokenIdpMaxSecret {
		return false, httpx.NewInvalidInputError(fmt.Sprintf("The provisioning credential must be at most %d characters.", tokenIdpMaxSecret), "")
	}

	idp.Secret = secret
	idp.DriverType = typ
	idp.Config = cfg
	return secret != "", nil
}

// dialableURL trims raw and checks it is an https URL on a public address, or any http(s) URL when
// private endpoints are allowed, as event destinations do.
func (s *tokenIdpService) dialableURL(ctx context.Context, raw, field string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", httpx.NewInvalidInputError(fmt.Sprintf("The %s field is required.", field), "")
	}
	if len(v) > tokenIdpMaxURL {
		return "", httpx.NewInvalidInputError(fmt.Sprintf("The %s field must be at most %d characters.", field, tokenIdpMaxURL), "")
	}
	parsed, err := ssrf.ValidateURLShape(v)
	switch {
	case err != nil:
		problem := err.Error()
		if urlErr := (*url.Error)(nil); errors.As(err, &urlErr) {
			problem = "it is not an absolute URL"
		}
		return "", httpx.NewInvalidInputError(fmt.Sprintf("The %s field is not a usable URL: %s.", field, problem), "")
	case s.allowPrivate:
	case parsed.Scheme != "https":
		return "", httpx.NewInvalidInputError(fmt.Sprintf("The %s field must be an https URL.", field), "")
	default:
		if err := ssrf.ValidateURL(ctx, v); err != nil {
			// The cause can name internal DNS, so it is logged rather than returned.
			s.logger.Warn("Token IdP endpoint refused", "field", field, "error", err)
			return "", httpx.NewInvalidInputError(fmt.Sprintf("The %s field must be on a public address that resolves.", field), "")
		}
	}
	return v, nil
}

func tokenIdpDisplayName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > tokenIdpMaxName {
		return "", httpx.NewInvalidInputError("The displayName field is required and must be at most 255 characters.", "")
	}
	return name, nil
}

// handlePattern is the form of a token IdP's or an OAuth2 key's handle, its metadata.name.
var handlePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,255}$`)

// documentName checks a document's metadata.name: the handle of a resource of kind noun, which may
// not be one of reserved.
func documentName(raw, noun string, reserved ...string) (string, error) {
	handle := strings.TrimSpace(raw)
	if !handlePattern.MatchString(handle) {
		return "", httpx.NewInvalidInputError("metadata.name is required and may contain only letters, numbers, underscores "+
			"and hyphens, up to 255 characters.", "")
	}
	if slices.Contains(reserved, handle) {
		return "", httpx.NewInvalidInputError(fmt.Sprintf("The name %q is reserved and cannot be used for a %s.", handle, noun),
			"")
	}
	return handle, nil
}

// registeringTypes are the driver types a provisioning block may name.
func registeringTypes() []string {
	var types []string
	for _, o := range keymanager.TypeOptions() {
		if o.KeyCreation == keymanager.KeyCreationRegister {
			types = append(types, o.Type)
		}
	}
	return types
}

// tokenIdpDocument renders a token IdP as its document. Secrets are never rendered:
// status.credentialStored says whether one is held.
func tokenIdpDocument(idp *models.TokenIdp) spec.TokenIdpDocument {
	uid, created, updated := idp.ID.String(), idp.CreatedAt, idp.UpdatedAt
	doc := spec.TokenIdpDocument{
		ApiVersion: utils.DocumentGroupVersion,
		Kind:       utils.KindTokenIdp,
		Metadata: spec.DocumentMetadata{
			Name: idp.Handle, Uid: &uid, CreationTimestamp: &created, UpdateTimestamp: &updated, CreatedBy: idp.CreatedBy,
		},
		Spec: spec.TokenIdpSpec{
			DisplayName:   idp.DisplayName,
			Enabled:       &idp.Enabled,
			TokenEndpoint: idp.Config.TokenEndpoint,
		},
		Status: &spec.TokenIdpStatus{
			Type:            idp.DriverType,
			CanGenerateKeys: idp.DriverType != models.TokenIdpDriverProvision,
		},
	}
	cfg := idp.Config
	if idp.DriverType == models.TokenIdpDriverProvision || cfg.RegistrationEndpoint == "" {
		return doc
	}
	doc.Status.CredentialStored = idp.SecretID != nil || idp.Secret != ""
	doc.Spec.Provisioning = &spec.TokenIdpProvisioning{
		Type:                 idp.DriverType,
		RegistrationEndpoint: cfg.RegistrationEndpoint,
		Auth: spec.TokenIdpProvisioningAuth{
			Method:     cfg.AuthMethod,
			ClientId:   utils.StrAsStrPointerIfNotEmpty(cfg.ClientID),
			Scopes:     cfg.Scopes,
			Resource:   utils.StrAsStrPointerIfNotEmpty(cfg.Resource),
			Username:   utils.StrAsStrPointerIfNotEmpty(cfg.Username),
			HeaderName: utils.StrAsStrPointerIfNotEmpty(cfg.HeaderName),
			Scheme:     utils.StrAsStrPointerIfNotEmpty(cfg.Scheme),
		},
	}
	return doc
}

// tokenIdpAuditOptions describes a token IdP for its audit record: where the provisioning credential
// is sent and whether it changed, never the credential.
func tokenIdpAuditOptions(idp *models.TokenIdp, secretChanged bool) []audit.Option {
	opts := []audit.Option{
		audit.Org(idp.OUID),
		audit.ResourceNamed(audit.ResourceTokenIdp, idp.Handle, idp.DisplayName),
		audit.Detail("tokenIdpHandle", idp.Handle),
		audit.Detail("displayName", idp.DisplayName),
		audit.Detail("type", idp.DriverType),
		audit.Detail("enabled", idp.Enabled),
		audit.Detail("tokenEndpoint", idp.Config.TokenEndpoint),
		audit.Detail("secretChanged", secretChanged),
	}
	if idp.Config.AuthMethod != "" {
		opts = append(opts, audit.Detail("authMethod", idp.Config.AuthMethod))
	}
	if idp.Config.RegistrationEndpoint != "" {
		opts = append(opts, audit.Detail("registrationEndpoint", idp.Config.RegistrationEndpoint))
	}
	return opts
}

func toKeyProperties(properties []keymanager.Property) []spec.TokenIdpKeyProperty {
	out := make([]spec.TokenIdpKeyProperty, 0, len(properties))
	for _, p := range properties {
		prop := spec.TokenIdpKeyProperty{
			Name: p.Name, Label: p.Label, Type: p.Type, Description: utils.StrAsStrPointerIfNotEmpty(p.Description), Required: p.Required,
		}
		for _, o := range p.Options {
			prop.Options = append(prop.Options, spec.TokenIdpKeyPropertyOption{Value: o.Value, Label: o.Label})
		}
		if p.RequiredWhen != nil {
			prop.RequiredWhen = &spec.TokenIdpKeyPropertyCondition{Property: p.RequiredWhen.Property, AnyOf: p.RequiredWhen.AnyOf}
		}
		out = append(out, prop)
	}
	return out
}

func trimmed(s *string) string { return strings.TrimSpace(utils.StrPointerAsStr(s, "")) }
