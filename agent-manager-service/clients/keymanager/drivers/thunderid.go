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
	"net/http"
	"net/url"
	"strings"

	"github.com/wso2/agent-manager/agent-manager-service/clients/keymanager"
)

// thunderID is the ThunderID identity server: RFC 7591 Dynamic Client Registration, with RFC 7592
// read, update and delete of a client whose registration carries a registration_client_uri.
//
// ThunderID 1.0 serves no RFC 7592 client configuration endpoint. Its registration answers with the
// app_id of the application it created instead, and that application is read and deleted through
// ThunderID's /applications API, with the same provisioning credential. A registration that carries
// a registration_client_uri is still managed over RFC 7592.
type thunderID struct{ keymanager.Base }

const (
	thunderIDType = "thunderid"
	// thunderIDRegistrationPath is where ThunderID serves registration, below its base URL.
	thunderIDRegistrationPath = "/oauth2/dcr/register"
)

func init() {
	keymanager.Register(thunderIDType, "ThunderID", newThunderID)
}

func newThunderID(cfg keymanager.Config, request keymanager.Requester) keymanager.KeyManager {
	return &thunderID{Base: keymanager.NewBase(thunderIDType, keymanager.KeyCreationRegister, cfg, request)}
}

// Properties is a deliberately short list: the members needed to register a working client
// credentials client, and nothing else. grant_types is not offered: ToDcrBody always sends
// client_credentials.
//
// RFC 7591 defines more (scope, contacts, software_id and the like). The custom driver declares
// them, for a key manager that uses them.
//
// Nothing stops an API caller sending one anyway: ToDcrBody passes the properties bag through, so
// this list governs what the form offers, not what the endpoint accepts.
func (d *thunderID) Properties() []keymanager.Property {
	return []keymanager.Property{
		{
			Name: "client_name", Label: "Application name", Type: keymanager.PropertyTypeString, Required: true,
			Description: "What the application is called at the identity server.",
		},
		{
			Name: "token_endpoint_auth_method", Label: "Client authentication method", Type: keymanager.PropertyTypeSelect,
			Description: "How the application authenticates at the token endpoint.",
			Options: []keymanager.Option{
				opt("client_secret_basic", "Client secret (Basic header)"),
				opt("client_secret_post", "Client secret (POST body)"),
			},
		},
	}
}

func (d *thunderID) CreateKey(ctx context.Context, properties map[string]any) (*keymanager.Key, error) {
	dcr, err := d.Call(ctx, http.MethodPost, d.RegistrationEndpoint, keymanager.ToDcrBody(properties), []int{200, 201}, nil)
	if err != nil {
		return nil, err
	}
	key := d.ToKey(properties, dcr)
	if appID, _ := dcr["app_id"].(string); key.Registration.ClientURI == "" && appID != "" {
		key.Registration.ClientURI = d.applicationURL(appID)
	}
	return key, nil
}

func (d *thunderID) GetKey(ctx context.Context, consumerKey string, registration *keymanager.Registration) (*keymanager.Key, error) {
	dcr, err := d.Call(ctx, http.MethodGet, d.clientURL(consumerKey, registration), nil, []int{200}, registration)
	if err != nil {
		return nil, err
	}
	if properties, ok := applicationProperties(dcr); ok {
		return d.ToKey(properties, map[string]any{"client_id": consumerKey}), nil
	}
	return d.ToKey(d.propertiesFromDcr(dcr), dcr), nil
}

// UpdateKey PUTs the new properties to the client configuration endpoint. The request is
// authoritative for the key's properties, not the key manager's echo of them.
func (d *thunderID) UpdateKey(ctx context.Context, consumerKey string, properties map[string]any, registration *keymanager.Registration) (*keymanager.Key, error) {
	// An application takes ThunderID's own document, not RFC 7591 metadata.
	if registration != nil && strings.HasPrefix(registration.ClientURI, d.applicationURL("")) {
		return nil, &keymanager.CallError{Reason: keymanager.ReasonUnsupportedOperation, Detail: thunderIDType + ": UpdateKey on an application"}
	}
	// RFC 7592 §2.2: the update request carries the client's own client_id.
	body := keymanager.ToDcrBody(properties)
	body["client_id"] = consumerKey
	dcr, err := d.Call(ctx, http.MethodPut, d.clientURL(consumerKey, registration), body, []int{200}, registration)
	if err != nil {
		return nil, err
	}
	return d.ToKey(properties, dcr), nil
}

func (d *thunderID) DeleteKey(ctx context.Context, consumerKey string, registration *keymanager.Registration) error {
	_, err := d.Call(ctx, http.MethodDelete, d.clientURL(consumerKey, registration), nil, []int{200, 202, 204}, registration)
	return err
}

// clientURL is the RFC 7592 client configuration endpoint. The registration response's own
// registration_client_uri is authoritative when present (RFC 7592 §3 says to use it rather than
// construct one); <registration endpoint>/<client id> covers a key manager that omits it.
func (d *thunderID) clientURL(consumerKey string, registration *keymanager.Registration) string {
	if registration != nil && registration.ClientURI != "" {
		return registration.ClientURI
	}
	return d.ClientURL(consumerKey)
}

// applicationURL is where ThunderID's /applications API serves the application with the given id.
func (d *thunderID) applicationURL(appID string) string {
	base := strings.TrimSuffix(d.RegistrationEndpoint, thunderIDRegistrationPath)
	if base == d.RegistrationEndpoint {
		if u, err := url.Parse(d.RegistrationEndpoint); err == nil {
			base = u.Scheme + "://" + u.Host
		}
	}
	return strings.TrimRight(base, "/") + "/applications/" + url.PathEscape(appID)
}

// applicationProperties reads the client properties from a ThunderID application document, and
// reports whether doc is one.
func applicationProperties(doc map[string]any) (map[string]any, bool) {
	inbound, ok := doc["inboundAuthConfig"].([]any)
	if !ok {
		return nil, false
	}
	properties := map[string]any{"client_name": doc["name"]}
	for _, entry := range inbound {
		e, _ := entry.(map[string]any)
		if cfg, _ := e["config"].(map[string]any); e["type"] == "oauth2" && cfg != nil {
			properties["grant_types"] = cfg["grantTypes"]
			properties["token_endpoint_auth_method"] = cfg["tokenEndpointAuthMethod"]
		}
	}
	return properties, true
}

// propertiesFromDcr strips the response-only members of a read, leaving the properties bag the API
// defines, with RFC 7591's space-delimited scope turned back into a list.
func (d *thunderID) propertiesFromDcr(dcr map[string]any) map[string]any {
	properties := keymanager.WithoutResponseMembers(dcr)
	keymanager.ScopeAsList(properties)
	return properties
}
