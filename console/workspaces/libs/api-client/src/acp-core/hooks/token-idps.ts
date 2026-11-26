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

import { useQueryClient } from "@tanstack/react-query";
import { useAuthHooks } from "@agent-management-platform/auth";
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
  TokenIdpListResponse,
  TokenIdpTypeListResponse,
  TokenIdpUpdateRequest,
  UpdateTokenIdpPathParams,
} from "@agent-management-platform/types";
import { useApiMutation, useApiQuery } from "../../shared/react-query-notifications";
import {
  createTokenIdp,
  deleteTokenIdp,
  discoverTokenIdpEndpoints,
  getTokenIdp,
  listTokenIdps,
  listTokenIdpTypes,
  tokenIdpFromDocument,
  tokenIdpListFromDocuments,
  updateTokenIdp,
} from "../apis/token-idps";

const LIST_KEY = "token-idps";
const DETAIL_KEY = "token-idp";
const TYPES_KEY = "token-idp-types";

export function useListTokenIdps(params: ListTokenIdpsPathParams) {
  const { getToken } = useAuthHooks();
  return useApiQuery<TokenIdpListResponse>({
    queryKey: [LIST_KEY, params],
    queryFn: async () => tokenIdpListFromDocuments(await listTokenIdps(params, getToken)),
    enabled: !!params.orgName,
  });
}

/**
 * The drivers this build ships. They change only with a deployment, so they are cached.
 * `silent` drops the error snackbar where the types only decorate a page.
 */
export function useListTokenIdpTypes(
  params: ListTokenIdpTypesPathParams,
  { silent = false }: { silent?: boolean } = {},
) {
  const { getToken } = useAuthHooks();
  return useApiQuery<TokenIdpTypeListResponse>({
    queryKey: [TYPES_KEY, params],
    queryFn: () => listTokenIdpTypes(params, getToken),
    enabled: !!params.orgName,
    staleTime: 5 * 60 * 1000,
    silent,
  });
}

export function useGetTokenIdp(params: GetTokenIdpPathParams) {
  const { getToken } = useAuthHooks();
  return useApiQuery<TokenIdp>({
    queryKey: [DETAIL_KEY, params],
    queryFn: async () => tokenIdpFromDocument(await getTokenIdp(params, getToken)),
    enabled: !!params.orgName && !!params.tokenIdpId,
  });
}

export function useCreateTokenIdp() {
  const { getToken } = useAuthHooks();
  const queryClient = useQueryClient();
  return useApiMutation<
    TokenIdp,
    unknown,
    { params: CreateTokenIdpPathParams; body: TokenIdpCreateRequest }
  >({
    action: { verb: "create", target: "token IdP" },
    // The form shows the error itself.
    showError: false,
    mutationFn: async ({ params, body }) =>
      tokenIdpFromDocument(await createTokenIdp(params, body, getToken)),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [LIST_KEY] });
    },
  });
}

export function useUpdateTokenIdp() {
  const { getToken } = useAuthHooks();
  const queryClient = useQueryClient();
  return useApiMutation<
    TokenIdp,
    unknown,
    { params: UpdateTokenIdpPathParams; body: TokenIdpUpdateRequest }
  >({
    action: { verb: "update", target: "token IdP" },
    // The form shows the error itself.
    showError: false,
    mutationFn: async ({ params, body }) =>
      tokenIdpFromDocument(await updateTokenIdp(params, body, getToken)),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [LIST_KEY] });
      queryClient.invalidateQueries({ queryKey: [DETAIL_KEY] });
    },
  });
}

/**
 * Turns a token IdP on or off and nothing else: `idp`'s spec is sent back with only
 * `enabled` changed, and provisioning left out keeps the stored block. The cached list
 * takes the server's answer, so the switch shows what was stored.
 */
export function useSetTokenIdpEnabled() {
  const { getToken } = useAuthHooks();
  const queryClient = useQueryClient();
  return useApiMutation<
    TokenIdp,
    unknown,
    { params: UpdateTokenIdpPathParams; idp: TokenIdp; enabled: boolean }
  >({
    action: { verb: "update", target: "token IdP" },
    successMessage: (saved) =>
      `${saved.displayName} ${saved.enabled ? "enabled" : "disabled"}`,
    mutationFn: async ({ params, idp, enabled }) =>
      tokenIdpFromDocument(
        await updateTokenIdp(
          params,
          { displayName: idp.displayName, tokenEndpoint: idp.tokenEndpoint, enabled },
          getToken,
        ),
      ),
    onSuccess: (saved) => {
      queryClient.setQueriesData<TokenIdpListResponse>(
        { queryKey: [LIST_KEY] },
        (current) =>
          current && {
            ...current,
            list: current.list.map((idp) => (idp.id === saved.id ? saved : idp)),
          },
      );
      queryClient.invalidateQueries({ queryKey: [DETAIL_KEY] });
    },
  });
}

export function useDeleteTokenIdp() {
  const { getToken } = useAuthHooks();
  const queryClient = useQueryClient();
  return useApiMutation<void, unknown, DeleteTokenIdpPathParams>({
    action: { verb: "delete", target: "token IdP" },
    mutationFn: (params) => deleteTokenIdp(params, getToken),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [LIST_KEY] });
      queryClient.invalidateQueries({ queryKey: [DETAIL_KEY] });
    },
  });
}

/**
 * Reads the endpoints from a discovery document to fill the form. Notifications
 * are off: the form shows the result next to the field.
 */
export function useDiscoverTokenIdpEndpoints() {
  const { getToken } = useAuthHooks();
  return useApiMutation<
    TokenIdpDiscoveryResponse,
    unknown,
    { params: DiscoverTokenIdpEndpointsPathParams; body: TokenIdpDiscoveryRequest }
  >({
    mutationFn: ({ params, body }) => discoverTokenIdpEndpoints(params, body, getToken),
    showSuccess: false,
    showError: false,
  });
}
