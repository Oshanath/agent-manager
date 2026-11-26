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

package models

import (
	"time"

	"github.com/google/uuid"
)

// TokenIdpDriverProvision is the driver of a token IdP that registers nothing: applications are
// created in the identity server and only their client IDs are recorded here.
const TokenIdpDriverProvision = "provision"

// TokenIdp is an OAuth2 authorization server that issues tokens for an organization's
// applications (the API Portal's key manager).
type TokenIdp struct {
	ID          uuid.UUID `gorm:"column:id;primaryKey"`
	OUID        string    `gorm:"column:org_id"`
	Handle      string    `gorm:"column:handle"`
	DisplayName string    `gorm:"column:display_name"`
	Enabled     bool      `gorm:"column:enabled"`
	// DriverType is the driver handling the token IdP; TokenIdpDriverProvision when it registers nothing.
	DriverType string `gorm:"column:driver_type"`
	// Config is the token IdP's configuration apart from the secret, stored as JSON.
	Config TokenIdpConfig `gorm:"column:config;serializer:json"`
	// SecretID is the secrets row holding Secret.
	SecretID *uuid.UUID `gorm:"column:secret_id"`
	// Secret is the provisioning credential (the client secret, password or API key, by
	// AuthMethod). Kept in the secrets table, never returned by the API.
	Secret    string    `gorm:"-" json:"-"`
	CreatedBy *string   `gorm:"column:created_by"`
	UpdatedBy *string   `gorm:"column:updated_by"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

// TableName returns the table name for the TokenIdp model.
func (TokenIdp) TableName() string { return "token_idps" }

// TokenIdpConfig is a token IdP's endpoints and, for a driver other than provision, how the
// platform authenticates itself to register clients there, apart from the secret.
// RegistrationEndpoint and AuthMethod are set exactly when the driver is not provision; which of the
// remaining fields apply depends on the auth method.
type TokenIdpConfig struct {
	TokenEndpoint        string   `json:"tokenEndpoint"`
	RegistrationEndpoint string   `json:"registrationEndpoint,omitempty"`
	AuthMethod           string   `json:"authMethod,omitempty"`
	ClientID             string   `json:"clientId,omitempty"`
	Scopes               []string `json:"scopes,omitempty"`
	Resource             string   `json:"resource,omitempty"`
	Username             string   `json:"username,omitempty"`
	HeaderName           string   `json:"headerName,omitempty"`
	Scheme               string   `json:"scheme,omitempty"`
}
