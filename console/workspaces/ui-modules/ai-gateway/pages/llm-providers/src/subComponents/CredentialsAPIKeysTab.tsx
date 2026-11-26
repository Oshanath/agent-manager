/**
 * Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
 *
 * WSO2 LLC. licenses this file to you under the Apache License,
 * Version 2.0 (the "License"); you may not use this file except
 * in compliance with the License.
 * You may obtain a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

import { useMemo } from "react";
import { useParams } from "react-router-dom";
import {
  llmProviderAPIKeyName,
  useCreateLLMProviderAPIKey,
  useListLLMProviders,
  useLLMProvidersAPIKeys,
  useRevokeLLMProviderAPIKey,
} from "@agent-management-platform/api-client";
import {
  APIKeysManager,
  isApiKeyAuthEnabled,
  type CreateAPIKeyInput,
} from "@agent-management-platform/shared-component";
import { useFeatureManagement } from "@agent-management-platform/feature-management";
import { StateNotice } from "@agent-management-platform/views";
import { Alert, Stack } from "@wso2/oxygen-ui";
import { Key } from "@wso2/oxygen-ui-icons-react";

/** The most providers one list request returns. */
const PROVIDER_LIMIT = 100;

/**
 * The Credentials page's API keys tab: the API keys of the organization's LLM service providers
 * that use API-key authentication.
 */
export function CredentialsAPIKeysTab() {
  const { orgId = "" } = useParams<{ orgId: string }>();
  const { hasAccess } = useFeatureManagement();
  const canManageAPIKeys = hasAccess("llm_provider_api_key_manage");
  const list = useListLLMProviders({ orgName: orgId }, { limit: PROVIDER_LIMIT });
  // A provider with API-key authentication off has no keys to manage, as on its own page.
  const providers = useMemo(
    () => (list.data?.providers ?? []).filter((p) => isApiKeyAuthEnabled(p.security)),
    [list.data],
  );
  const providerIds = useMemo(() => providers.map((p) => p.uuid), [providers]);
  const { keys, isLoading, isError } = useLLMProvidersAPIKeys(orgId, providerIds);
  const { mutateAsync: createKey, isPending: isCreating } = useCreateLLMProviderAPIKey();
  const { mutate: revokeKey, isPending: isRevoking } = useRevokeLLMProviderAPIKey();

  const owners = providers.map((p) => ({ id: p.uuid, label: p.name }));
  const owned = keys.map((k) => ({ ...k, ownerId: k.providerId }));
  const truncated = (list.data?.total ?? 0) > (list.data?.providers.length ?? 0);

  const handleCreate = async ({ displayName, expiresAt, ownerId }: CreateAPIKeyInput) => {
    const provider = providers.find((p) => p.uuid === ownerId);
    if (!provider) return undefined;
    const res = await createKey({
      params: { orgName: orgId, providerId: provider.uuid },
      body: { name: llmProviderAPIKeyName(provider.id), displayName, expiresAt },
    });
    return res.apiKey;
  };

  const loading = list.isLoading || isLoading;
  const failed = list.isError || isError;
  if (!loading && !failed && owners.length === 0 && !truncated) {
    return (
      <StateNotice
        icon={Key}
        title="No LLM service provider uses API keys"
        description="Turn on API key authentication in an LLM service provider's Security tab to create keys for it."
      />
    );
  }

  return (
    <Stack spacing={2}>
      {truncated && (
        <Alert severity="info">
          Showing the API keys of the first {PROVIDER_LIMIT} LLM service providers. Manage the
          others&apos; keys from their own pages.
        </Alert>
      )}
      <APIKeysManager
        keys={owned}
        isLoading={loading}
        isError={failed}
        isCreating={isCreating}
        isRevoking={isRevoking}
        emptyDescription="Create an API key to authenticate requests to an LLM service provider."
        onCreate={handleCreate}
        onRevoke={(keyName, key) =>
          key.ownerId && revokeKey({ orgName: orgId, providerId: key.ownerId, keyName })
        }
        readOnly={!canManageAPIKeys}
        owners={owners}
        ownerLabel="LLM service provider"
      />
    </Stack>
  );
}
