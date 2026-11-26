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

// OAuth2 keys: OAuth2 clients registered on, or recorded for, an organization's
// token IdPs (`/oauth2-keys`, served as OAuth2Key documents). The console works on
// the flat shapes below; the api-client converts at the edge.

export interface OAuth2Key {
  /** The key's handle, its document's metadata.name. */
  id: string;
  displayName: string;
  tokenIdpId: string;
  tokenIdpName: string;
  clientId: string;
  /** Only in the response that registered the client. It is not stored. */
  clientSecret?: string;
  /** Returned when the key is created or read. */
  tokenEndpoint?: string;
  /** The client's properties, returned when the key is created or read. */
  properties?: Record<string, unknown>;
  createdBy?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface OAuth2KeyListResponse {
  count: number;
  list: OAuth2Key[];
}

export interface OAuth2KeyCreateRequest {
  /** The key's handle, its document's metadata.name. */
  id: string;
  tokenIdpId: string;
  /** The values for the token IdP type's `keyProperties`. */
  properties: Record<string, unknown>;
}

export interface OAuth2KeySpec {
  /** The token IdP's metadata.name. */
  tokenIdp: string;
  /** Left out of a list: only a read of one key fetches them from the token IdP. */
  properties?: Record<string, unknown>;
}

export interface OAuth2KeyStatus {
  displayName: string;
  tokenIdpDisplayName: string;
  clientId: string;
  /** Only in the response that registered the client. It is not stored. */
  clientSecret?: string;
  tokenEndpoint?: string;
}

/** An OAuth2 key as the API serves it; metadata.name is its handle. */
export interface OAuth2KeyDocument {
  apiVersion: "ai-control-plane.choreolabs.com/v1";
  kind: "OAuth2Key";
  metadata: DocumentMetadata;
  spec: OAuth2KeySpec;
  status?: OAuth2KeyStatus;
}

export interface OAuth2KeyDocumentList {
  count: number;
  list: OAuth2KeyDocument[];
}

/** The client secret is used for this request only and never stored. */
export interface OAuth2KeyTokenRequest {
  clientSecret: string;
  scopes?: string[];
  /** Requested lifetime in seconds. A token IdP may ignore it. */
  validityPeriod?: number;
}

export interface OAuth2KeyTokenResponse {
  accessToken: string;
  tokenType: string;
  /** Lifetime in seconds; 0 when the token IdP did not say. */
  expiresIn: number;
  /** The scopes granted, which may be narrower than those requested. */
  scopes: string[];
}

// Path params
export type ListOAuth2KeysPathParams = OrgPathParams;
export type CreateOAuth2KeyPathParams = OrgPathParams;

export interface OAuth2KeyPathParams extends OrgPathParams {
  keyId: string | undefined;
}

export type GetOAuth2KeyPathParams = OAuth2KeyPathParams;
export type DeleteOAuth2KeyPathParams = OAuth2KeyPathParams;
export type GenerateOAuth2KeyTokenPathParams = OAuth2KeyPathParams;
