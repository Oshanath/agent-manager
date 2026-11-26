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

import type {
  CreateTokenIdpPathParams,
  DeleteTokenIdpPathParams,
  DiscoverTokenIdpEndpointsPathParams,
  GetTokenIdpPathParams,
  ListTokenIdpsPathParams,
  ListTokenIdpTypesPathParams,
  TokenIdp,
  TokenIdpCreateRequest,
  TokenIdpDiscoveryRequest,
  TokenIdpDiscoveryResponse,
  TokenIdpDocument,
  TokenIdpDocumentList,
  TokenIdpListResponse,
  TokenIdpTypeListResponse,
  TokenIdpUpdateRequest,
  UpdateTokenIdpPathParams,
} from "@agent-management-platform/types";
import {
  encodeRequired,
  httpDELETE,
  httpGET,
  httpPOST,
  httpPUT,
  SERVICE_BASE,
} from "../../shared/utils";

// The organization comes from the access token; `orgName` in the params only keys the cache.
const TOKEN_IDPS = `${SERVICE_BASE}/token-idps`;
const API_VERSION = "ai-control-plane.choreolabs.com/v1" as const;
const KIND = "TokenIdp" as const;

const tokenIdpPath = (params: GetTokenIdpPathParams) =>
  `${TOKEN_IDPS}/${encodeRequired(params.tokenIdpId, "tokenIdpId")}`;

/** The console's flat token IdP from its document. */
export function tokenIdpFromDocument({ metadata, spec, status }: TokenIdpDocument): TokenIdp {
  const p = spec.provisioning;
  const stored = status?.credentialStored ?? false;
  return {
    id: metadata.name,
    displayName: spec.displayName,
    enabled: spec.enabled ?? true,
    tokenEndpoint: spec.tokenEndpoint,
    type: status?.type ?? p?.type ?? "",
    canGenerateKeys: status?.canGenerateKeys ?? Boolean(p),
    provisioning: p && {
      type: p.type,
      registrationEndpoint: p.registrationEndpoint,
      authMethod: p.auth.method,
      clientId: p.auth.clientId,
      scopes: p.auth.scopes,
      resource: p.auth.resource,
      username: p.auth.username,
      headerName: p.auth.headerName,
      scheme: p.auth.scheme,
      hasClientSecret: stored && p.auth.method === "client_credentials",
      hasPassword: stored && p.auth.method === "basic",
      hasApiKey: stored && p.auth.method === "api_key",
    },
    createdBy: metadata.createdBy,
    createdAt: metadata.creationTimestamp,
    updatedAt: metadata.updateTimestamp,
  };
}

export function tokenIdpListFromDocuments(list: TokenIdpDocumentList): TokenIdpListResponse {
  return { count: list.count, list: list.list.map(tokenIdpFromDocument) };
}

/** The document for a token IdP; `name` is its handle. */
function documentFromTokenIdpSpec(
  name: string,
  spec: TokenIdpUpdateRequest,
): TokenIdpDocument {
  return { apiVersion: API_VERSION, kind: KIND, metadata: { name }, spec };
}

export async function listTokenIdps(
  _params: ListTokenIdpsPathParams,
  getToken?: () => Promise<string>,
): Promise<TokenIdpDocumentList> {
  const token = getToken ? await getToken() : undefined;
  const res = await httpGET(TOKEN_IDPS, { token });
  if (!res.ok) throw await res.json();
  return res.json();
}

export async function listTokenIdpTypes(
  _params: ListTokenIdpTypesPathParams,
  getToken?: () => Promise<string>,
): Promise<TokenIdpTypeListResponse> {
  const token = getToken ? await getToken() : undefined;
  const res = await httpGET(`${TOKEN_IDPS}/types`, { token });
  if (!res.ok) throw await res.json();
  return res.json();
}

export async function getTokenIdp(
  params: GetTokenIdpPathParams,
  getToken?: () => Promise<string>,
): Promise<TokenIdpDocument> {
  const path = tokenIdpPath(params);
  const token = getToken ? await getToken() : undefined;
  const res = await httpGET(path, { token });
  if (!res.ok) throw await res.json();
  return res.json();
}

export async function createTokenIdp(
  _params: CreateTokenIdpPathParams,
  body: TokenIdpCreateRequest,
  getToken?: () => Promise<string>,
): Promise<TokenIdpDocument> {
  const { id, ...spec } = body;
  const token = getToken ? await getToken() : undefined;
  const res = await httpPOST(TOKEN_IDPS, documentFromTokenIdpSpec(id, spec), { token });
  if (!res.ok) throw await res.json();
  return res.json();
}

/** Replaces the spec; `enabled` and `provisioning` left out keep their stored values. */
export async function updateTokenIdp(
  params: UpdateTokenIdpPathParams,
  body: TokenIdpUpdateRequest,
  getToken?: () => Promise<string>,
): Promise<TokenIdpDocument> {
  const path = tokenIdpPath(params); // throws without a tokenIdpId
  const token = getToken ? await getToken() : undefined;
  const res = await httpPUT(path, documentFromTokenIdpSpec(params.tokenIdpId ?? "", body), { token });
  if (!res.ok) throw await res.json();
  return res.json();
}

export async function deleteTokenIdp(
  params: DeleteTokenIdpPathParams,
  getToken?: () => Promise<string>,
): Promise<void> {
  const path = tokenIdpPath(params);
  const token = getToken ? await getToken() : undefined;
  const res = await httpDELETE(path, { token });
  if (!res.ok) throw await res.json();
}

/** Reads the endpoints from an identity server's discovery document. Nothing is stored. */
export async function discoverTokenIdpEndpoints(
  _params: DiscoverTokenIdpEndpointsPathParams,
  body: TokenIdpDiscoveryRequest,
  getToken?: () => Promise<string>,
): Promise<TokenIdpDiscoveryResponse> {
  const token = getToken ? await getToken() : undefined;
  const res = await httpPOST(`${TOKEN_IDPS}/discovery`, body, { token });
  if (!res.ok) throw await res.json();
  return res.json();
}
