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

// OAuth2Key is an OAuth2 client registered on, or recorded for, a token IdP (the API Portal's
// OAuth2 consumer key). The client secret is returned once, when the key is created, and never
// stored.
type OAuth2Key struct {
	ID   uuid.UUID `gorm:"column:id;primaryKey"`
	OUID string    `gorm:"column:org_id"`
	// Handle is the key's document metadata.name, unique in the organization.
	Handle      string    `gorm:"column:handle"`
	TokenIdpID  uuid.UUID `gorm:"column:token_idp_id"`
	DisplayName string    `gorm:"column:display_name"`
	ClientID    string    `gorm:"column:client_id"`
	// Config is everything apart from the registration access token, stored as JSON.
	Config OAuth2KeyConfig `gorm:"column:config;serializer:json"`
	// SecretID is the secrets row holding Secret.
	SecretID *uuid.UUID `gorm:"column:secret_id"`
	// Secret is the RFC 7592 registration access token, when the token IdP issued one. Kept in the
	// secrets table, never returned by the API.
	Secret    string    `gorm:"-" json:"-"`
	CreatedBy *string   `gorm:"column:created_by"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`

	// TokenIdpHandle and TokenIdpName are read from the key's token IdP.
	TokenIdpHandle string `gorm:"->;column:token_idp_handle"`
	TokenIdpName   string `gorm:"->;column:token_idp_name"`
}

// TableName returns the table name for the OAuth2Key model.
func (OAuth2Key) TableName() string { return "oauth2_keys" }

// OAuth2KeyConfig is an OAuth2 key's registration details apart from the access token.
type OAuth2KeyConfig struct {
	// RegistrationClientURI is the RFC 7592 client configuration endpoint the token IdP returned.
	RegistrationClientURI string `json:"registrationClientUri,omitempty"`
}
