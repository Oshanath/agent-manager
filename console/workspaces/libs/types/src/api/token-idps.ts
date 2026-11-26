/**
 * Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
 *
 * WSO2 LLC. licenses this file to you under the Apache License,
 * Version 2.0 (the "License"); you may not use this file except
 * in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

import type { DocumentMetadata, OrgPathParams } from "./common";

// Token IdPs: the OAuth2 authorization servers that issue tokens for an
// organization's applications (`/token-idps`, served as TokenIdp documents). The
// console works on the flat shapes below; the api-client converts at the edge.

/** How the platform authenticates to the identity server to register applications. */
export type TokenIdpAuthMethod = "client_credentials" | "basic" | "api_key";

/**
 * `register`: the driver registers OAuth2 applications over DCR.
 * `provide`: applications are created in the identity server (type `provision`).
 */
export type TokenIdpKeyCreation = "register" | "provide";

/** The driver of a token IdP whose applications are created in the identity server. */
export const TOKEN_IDP_PROVISION_TYPE = "provision";

export type TokenIdpKeyPropertyType =
  | "string"
  | "string_list"
  | "uri"
  | "number"
  | "boolean"
  | "select"
  | "multiselect";

/** One property an OAuth2 key on a token IdP of this type takes. */
export interface TokenIdpKeyProperty {
  /** The member name, an RFC 7591 client metadata name where one exists. */
  name: string;
  label: string;
  type: TokenIdpKeyPropertyType;
  description?: string;
  required: boolean;
  options?: { value: string; label: string }[];
  /** Required only when another property holds one of these values. */
  requiredWhen?: { property: string; anyOf: string[] };
}

export interface TokenIdpType {
  type: string;
  label: string;
  keyCreation: TokenIdpKeyCreation;
  /** The OAuth2 key form for a token IdP of this type. */
  keyProperties: TokenIdpKeyProperty[];
}

export interface TokenIdpTypeListResponse {
  count: number;
  list: TokenIdpType[];
}

/**
 * A token IdP's registration configuration, without its secret. Applications are
 * always registered for the client credentials grant.
 */
export interface TokenIdpProvisioning {
  type: string;
  registrationEndpoint: string;
  authMethod: TokenIdpAuthMethod;
  clientId?: string;
  scopes?: string[];
  resource?: string;
  username?: string;
  headerName?: string;
  scheme?: string;
  hasClientSecret: boolean;
  hasPassword: boolean;
  hasApiKey: boolean;
}

export interface TokenIdp {
  id: string;
  displayName: string;
  enabled: boolean;
  tokenEndpoint: string;
  /**
   * The driver, fixed at creation; `provision` when applications are created in the
   * identity server.
   */
  type: string;
  /** Whether the platform can register OAuth2 applications on this token IdP. */
  canGenerateKeys: boolean;
  provisioning?: TokenIdpProvisioning;
  createdBy?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface TokenIdpListResponse {
  count: number;
  list: TokenIdp[];
}

/**
 * The credential the platform presents to register applications. Secrets are
 * write-only: on update, one left out keeps the stored value while `method`
 * is unchanged.
 */
export interface TokenIdpProvisioningAuthRequest {
  method: TokenIdpAuthMethod;
  clientId?: string;
  clientSecret?: string;
  scopes?: string[];
  resource?: string;
  username?: string;
  password?: string;
  headerName?: string;
  scheme?: string;
  apiKey?: string;
}

export interface TokenIdpProvisioningRequest {
  type: string;
  registrationEndpoint: string;
  auth: TokenIdpProvisioningAuthRequest;
}

/**
 * A token IdP's spec. Leave out `provisioning` when applications are created in the
 * identity server. On update, `enabled` and `provisioning` left out keep their stored
 * values.
 */
export interface TokenIdpSpec {
  displayName: string;
  enabled?: boolean;
  tokenEndpoint: string;
  provisioning?: TokenIdpProvisioningRequest;
}

/** `id` is the token IdP's handle, its document's metadata.name. */
export interface TokenIdpCreateRequest extends TokenIdpSpec {
  id: string;
}

export type TokenIdpUpdateRequest = TokenIdpSpec;

/** Server-populated: the driver, and whether a provisioning secret is stored. */
export interface TokenIdpStatus {
  type: string;
  canGenerateKeys: boolean;
  credentialStored: boolean;
}

/** A token IdP as the API serves it; metadata.name is its handle. */
export interface TokenIdpDocument {
  apiVersion: "ai-control-plane.choreolabs.com/v1";
  kind: "TokenIdp";
  metadata: DocumentMetadata;
  spec: TokenIdpSpec;
  status?: TokenIdpStatus;
}

export interface TokenIdpDocumentList {
  count: number;
  list: TokenIdpDocument[];
}

export interface TokenIdpDiscoveryRequest {
  url: string;
}

/** The endpoints the discovery document declares; one it doesn't declare is left out. */
export interface TokenIdpDiscoveryResponse {
  tokenEndpoint?: string;
  registrationEndpoint?: string;
}

// Path params
export type ListTokenIdpsPathParams = OrgPathParams;
export type CreateTokenIdpPathParams = OrgPathParams;
export type ListTokenIdpTypesPathParams = OrgPathParams;
export type DiscoverTokenIdpEndpointsPathParams = OrgPathParams;

export interface TokenIdpPathParams extends OrgPathParams {
  tokenIdpId: string | undefined;
}

export type GetTokenIdpPathParams = TokenIdpPathParams;
export type UpdateTokenIdpPathParams = TokenIdpPathParams;
export type DeleteTokenIdpPathParams = TokenIdpPathParams;
