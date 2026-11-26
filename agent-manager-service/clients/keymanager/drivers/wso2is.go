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

	"github.com/wso2/agent-manager/agent-manager-service/clients/keymanager"
)

// wso2IS is WSO2 Identity Server 7.x: Dynamic Client Registration via its DCR v1.1 API. Endpoints
// come from the server's OIDC discovery document:
//
//	https://<host>/oauth2/token/.well-known/openid-configuration
//	registration_endpoint -> https://<host>/api/identity/oauth2/dcr/v1.1/register
//
// The provisioning credential is normally basic auth for a server admin user. A self-hosted instance
// is usually on a private address, so it needs private destinations allowed; with the default
// self-signed certificate it also needs TLS verification skipped, which is development only.
//
// Asgardeo is built on this server and speaks the same DCR API today, but it is a separate product
// on its own release cadence and has its own driver. The two are deliberately independent: neither
// uses the other's code, so a change made for one cannot move the other.
//
// Two things make this different from the thunderid driver, and they are the reason this is a
// separate driver rather than a second key manager pointed at that one.
//
//  1. NO REGISTRATION ACCESS TOKEN. The DCR API is RFC 7591-shaped but does not implement RFC 7592:
//     the registration response carries neither registration_access_token nor
//     registration_client_uri. Read, update and delete are plain calls to
//     <registration endpoint>/<client id>, all authenticated with the platform's own provisioning
//     credential.
//
//  2. A NARROWER, EXTENDED METADATA SET. It accepts a subset of RFC 7591 (no scope, no
//     response_types, no token_endpoint_auth_method) plus its own ext_* members for things the RFC
//     has no word for. Declaring RFC members this API ignores would be worse than omitting them: the
//     form would collect values that silently do nothing.
//
// A credential that is accepted but not authorized for client registration shows up as a 403 on the
// first DCR call, reported as provisioning_credential_rejected: the credential is valid, its
// permissions are not sufficient.
type wso2IS struct{ keymanager.Base }

const wso2ISType = "wso2is"

func init() {
	keymanager.Register(wso2ISType, "WSO2 Identity Server", newWSO2IS)
}

func newWSO2IS(cfg keymanager.Config, request keymanager.Requester) keymanager.KeyManager {
	d := &wso2IS{Base: keymanager.NewBase(wso2ISType, keymanager.KeyCreationRegister, cfg, request)}
	d.Classify = d.classifyStatus
	return d
}

// Properties lists only members the DCR v1.1 API actually reads. This drives the key form, not what
// the API accepts: ToDcrBody passes the whole properties bag through, so an ext_* member not listed
// here still reaches the server. What the list decides is what a developer is offered, and offering
// a field the key manager discards is how a form comes to lie about what it configured.
func (d *wso2IS) Properties() []keymanager.Property {
	return []keymanager.Property{
		{
			Name: "client_name", Label: "Application name", Type: keymanager.PropertyTypeString, Required: true,
			Description: "What the application is called at the identity server.",
		},
		{
			Name: "ext_application_token_lifetime", Label: "Application token lifetime", Type: keymanager.PropertyTypeNumber,
			Description: "Seconds an application (client credentials) access token stays valid.",
		},
	}
}

func (d *wso2IS) CreateKey(ctx context.Context, properties map[string]any) (*keymanager.Key, error) {
	dcr, err := d.Call(ctx, http.MethodPost, d.RegistrationEndpoint, d.dcrBody(properties), []int{200, 201}, nil)
	if err != nil {
		return nil, err
	}
	return d.ToKey(properties, dcr), nil
}

func (d *wso2IS) GetKey(ctx context.Context, consumerKey string, _ *keymanager.Registration) (*keymanager.Key, error) {
	dcr, err := d.Call(ctx, http.MethodGet, d.clientURL(consumerKey), nil, []int{200}, nil)
	if err != nil {
		return nil, err
	}
	return d.ToKey(d.propertiesFromDcr(dcr), dcr), nil
}

// UpdateKey PUTs the properties to the client configuration endpoint. This API resets any boolean
// member a PUT leaves out to false (its booleans are Java primitives); the platform sets none of them
// on a client credentials client, so the reset has nothing to undo.
func (d *wso2IS) UpdateKey(ctx context.Context, consumerKey string, properties map[string]any, _ *keymanager.Registration) (*keymanager.Key, error) {
	dcr, err := d.Call(ctx, http.MethodPut, d.clientURL(consumerKey), d.dcrBody(properties), []int{200}, nil)
	if err != nil {
		return nil, err
	}
	return d.ToKey(properties, dcr), nil
}

// DeleteKey deletes the client. A 401 is confirmed before it is reported as a client already gone:
// see classifyStatus and confirmClientGone.
func (d *wso2IS) DeleteKey(ctx context.Context, consumerKey string, _ *keymanager.Registration) error {
	_, err := d.Call(ctx, http.MethodDelete, d.clientURL(consumerKey), nil, []int{200, 202, 204}, nil)
	return confirmClientGone(ctx, &d.Base, err)
}

// clientURL is the client configuration endpoint. Always constructed, never read from the
// registration response: RFC 7592's registration_client_uri is what a driver would normally prefer,
// and this API does not return one.
func (d *wso2IS) clientURL(consumerKey string) string {
	return d.ClientURL(consumerKey)
}

// classifyStatus reads a 401 on one client as an unknown client: the DCR API answers a client id that
// does not exist with 401, not 404. Verified against the live API: the same provisioning token that
// had just created and deleted a client returns 401 for a client id that never existed. Left to the
// base reading, a developer opening a key whose client was removed at the identity server would be
// told the platform's provisioning credential was rejected, sending whoever reads that log to
// re-check a credential that is fine. At the registration collection a 401 really is about the
// credential, so that keeps the base meaning.
func (d *wso2IS) classifyStatus(status int, perClient bool) string {
	if status == http.StatusUnauthorized && perClient {
		return keymanager.ReasonClientNotFound
	}
	return keymanager.ClassifyStatus(status, perClient)
}

// dcrBody always registers the client for JWT access tokens. The platform issues no opaque tokens,
// so the token type is not offered on the key form and a key cannot opt out of it.
func (d *wso2IS) dcrBody(properties map[string]any) map[string]any {
	body := keymanager.ToDcrBody(properties)
	body["token_type_extension"] = "JWT"
	return body
}

// propertiesFromDcr turns a DCR read response back into the properties bag the API defines. One
// response-only member to drop beyond the RFC's own: id, the server's internal application
// identifier.
func (d *wso2IS) propertiesFromDcr(dcr map[string]any) map[string]any {
	return keymanager.WithoutResponseMembers(dcr, "id")
}
