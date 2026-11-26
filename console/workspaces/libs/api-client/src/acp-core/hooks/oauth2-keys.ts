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
  CreateOAuth2KeyPathParams,
  DeleteOAuth2KeyPathParams,
  GenerateOAuth2KeyTokenPathParams,
  GetOAuth2KeyPathParams,
  ListOAuth2KeysPathParams,
  OAuth2Key,
  OAuth2KeyCreateRequest,
  OAuth2KeyListResponse,
  OAuth2KeyTokenRequest,
  OAuth2KeyTokenResponse,
} from "@agent-management-platform/types";
import { useApiMutation, useApiQuery } from "../../shared/react-query-notifications";
import {
  createOAuth2Key,
  deleteOAuth2Key,
  generateOAuth2KeyToken,
  getOAuth2Key,
  listOAuth2Keys,
  oauth2KeyFromDocument,
  oauth2KeyListFromDocuments,
} from "../apis/oauth2-keys";

const LIST_KEY = "oauth2-keys";
const DETAIL_KEY = "oauth2-key";

export function useListOAuth2Keys(params: ListOAuth2KeysPathParams) {
  const { getToken } = useAuthHooks();
  return useApiQuery<OAuth2KeyListResponse>({
    queryKey: [LIST_KEY, params],
    queryFn: async () => oauth2KeyListFromDocuments(await listOAuth2Keys(params, getToken)),
    enabled: !!params.orgName,
  });
}

export function useGetOAuth2Key(params: GetOAuth2KeyPathParams) {
  const { getToken } = useAuthHooks();
  return useApiQuery<OAuth2Key>({
    queryKey: [DETAIL_KEY, params],
    queryFn: async () => oauth2KeyFromDocument(await getOAuth2Key(params, getToken)),
    enabled: !!params.orgName && !!params.keyId,
    // The drawer shows a failed read of the client's properties itself.
    silent: true,
  });
}

export function useCreateOAuth2Key() {
  const { getToken } = useAuthHooks();
  const queryClient = useQueryClient();
  return useApiMutation<
    OAuth2Key,
    unknown,
    { params: CreateOAuth2KeyPathParams; body: OAuth2KeyCreateRequest }
  >({
    action: { verb: "create", target: "OAuth2 key" },
    // The form shows the error itself.
    showError: false,
    mutationFn: async ({ params, body }) =>
      oauth2KeyFromDocument(await createOAuth2Key(params, body, getToken)),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [LIST_KEY] });
    },
  });
}

export function useDeleteOAuth2Key() {
  const { getToken } = useAuthHooks();
  const queryClient = useQueryClient();
  return useApiMutation<void, unknown, DeleteOAuth2KeyPathParams>({
    action: { verb: "delete", target: "OAuth2 key" },
    mutationFn: (params) => deleteOAuth2Key(params, getToken),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [LIST_KEY] });
      queryClient.invalidateQueries({ queryKey: [DETAIL_KEY] });
    },
  });
}

/** The drawer shows the token, so there is no success notification. */
export function useGenerateOAuth2KeyToken() {
  const { getToken } = useAuthHooks();
  return useApiMutation<
    OAuth2KeyTokenResponse,
    unknown,
    { params: GenerateOAuth2KeyTokenPathParams; body: OAuth2KeyTokenRequest }
  >({
    action: { verb: "generate", target: "access token" },
    // The drawer shows the error itself.
    showError: false,
    mutationFn: ({ params, body }) => generateOAuth2KeyToken(params, body, getToken),
    showSuccess: false,
  });
}
