/**
 * Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
 *
 * WSO2 LLC. licenses this file to you under the Apache License,
 * Version 2.0 (the "License"); you may not use this file except
 * in compliance with the License. You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied. See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

import { Button, Skeleton, Stack } from "@wso2/oxygen-ui";
import { AlertTriangle } from "@wso2/oxygen-ui-icons-react";
import { generatePath, useParams } from "react-router-dom";
import {
  extractServerErrorMessage,
  useGetTokenIdp,
  useListTokenIdpTypes,
} from "@agent-management-platform/api-client";
import {
  LoadErrorNotice,
  PageLayout,
  StateNotice,
  useReturnTo,
} from "@agent-management-platform/views";
import { absoluteRouteMap } from "@agent-management-platform/types";
import { TokenIdpForm } from "./TokenIdpForm";

function FormSkeleton() {
  return (
    <Stack spacing={2.5} sx={{ maxWidth: { xl: "66%" } }}>
      <Skeleton variant="rounded" height={40} sx={{ maxWidth: { md: "50%" } }} />
      <Skeleton variant="rounded" height={72} />
      <Skeleton variant="rounded" height={72} />
      <Skeleton variant="rounded" height={40} />
      <Skeleton variant="rounded" height={40} />
    </Stack>
  );
}

/**
 * The add page (`token-idps/add`) and the edit page (`token-idps/edit/:tokenIdpId`).
 * Both return to the page that opened them, else to the list.
 */
export function TokenIdpEditor() {
  const { orgId = "", tokenIdpId } = useParams<{ orgId: string; tokenIdpId: string }>();
  const isEdit = Boolean(tokenIdpId);
  const listPath = generatePath(absoluteRouteMap.children.org.children.tokenIdps.path, {
    orgId,
  });
  const returnTo = useReturnTo(listPath);
  const idp = useGetTokenIdp({ orgName: orgId, tokenIdpId });
  const types = useListTokenIdpTypes({ orgName: orgId });

  const body = () => {
    if (idp.isLoading || types.isLoading) return <FormSkeleton />;
    if (isEdit && !idp.data) {
      return (
        <LoadErrorNotice
          entityLabel="token IdP"
          error={idp.error}
          onRetry={() => void idp.refetch()}
          backHref={listPath}
          backLabel="Back to token IdPs"
        />
      );
    }
    if (!types.data) {
      return (
        <StateNotice
          icon={AlertTriangle}
          tone="error"
          title="Couldn't load the token IdP types"
          description={
            extractServerErrorMessage(types.error) ??
            "The form needs the identity server types the platform supports."
          }
          actions={
            <Button variant="contained" onClick={() => void types.refetch()}>
              Try again
            </Button>
          }
        />
      );
    }
    // Keyed so moving to another token IdP without leaving the page starts a fresh form.
    return (
      <TokenIdpForm
        key={idp.data?.id ?? "new"}
        orgName={orgId}
        types={types.data.list}
        stored={idp.data}
        returnTo={returnTo}
      />
    );
  };

  const title = isEdit
    ? idp.data
      ? `Edit ${idp.data.displayName}`
      : "Edit token IdP"
    : "Add token IdP";

  return (
    <PageLayout
      title={title}
      description={
        isEdit
          ? undefined
          : "Register an OAuth2 authorization server that issues tokens for your applications."
      }
      disableIcon
      backHref={returnTo}
      backLabel="Back to token IdPs"
    >
      {body()}
    </PageLayout>
  );
}

export default TokenIdpEditor;
