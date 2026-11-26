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

import React from "react";
import { Button } from "@wso2/oxygen-ui";
import { Plus } from "@wso2/oxygen-ui-icons-react";
import {
  generatePath,
  Navigate,
  Route,
  Routes,
  useLocation,
  useNavigate,
  useParams,
} from "react-router-dom";
import { useListTokenIdps } from "@agent-management-platform/api-client";
import { useTokenIdpFeatures } from "@agent-management-platform/feature-management";
import { PageLayout, returnToState } from "@agent-management-platform/views";
import { absoluteRouteMap, relativeRouteMap } from "@agent-management-platform/types";
import { TokenIdpsTable } from "./subComponents/TokenIdpsTable";
import { TokenIdpEditor } from "./subComponents/TokenIdpEditor";

const tokenIdpRoutes = relativeRouteMap.children.org.children.tokenIdps.children;

function TokenIdpsList() {
  const { orgId = "" } = useParams<{ orgId: string }>();
  const navigate = useNavigate();
  const location = useLocation();
  const { canCreate } = useTokenIdpFeatures();
  // Shares the table's query: an empty list offers the button in its empty state instead.
  const { data } = useListTokenIdps({ orgName: orgId });
  const hasTokenIdps = (data?.list.length ?? 0) > 0;

  const addButton = canCreate ? (
    <Button
      variant="contained"
      startIcon={<Plus size={16} />}
      onClick={() =>
        navigate(
          generatePath(absoluteRouteMap.children.org.children.tokenIdps.children.add.path, {
            orgId,
          }),
          { state: returnToState(location) },
        )
      }
    >
      Add token IdP
    </Button>
  ) : undefined;

  return (
    <PageLayout
      title="Token IdPs"
      description={
        "The OAuth2 authorization servers your applications obtain tokens from. A token " +
        "IdP's type is chosen when it is added and fixed after that."
      }
      disableIcon
      actions={hasTokenIdps ? addButton : undefined}
    >
      <TokenIdpsTable addAction={addButton} />
    </PageLayout>
  );
}

export const TokenIdpsOrganization: React.FC = () => {
  const { orgId = "" } = useParams<{ orgId: string }>();
  const { canCreate, canUpdate } = useTokenIdpFeatures();

  return (
    <Routes>
      <Route index element={<TokenIdpsList />} />
      {canCreate && <Route path={tokenIdpRoutes.add.path} element={<TokenIdpEditor />} />}
      {canUpdate && <Route path={tokenIdpRoutes.edit.path} element={<TokenIdpEditor />} />}
      <Route
        path="*"
        element={
          <Navigate
            replace
            to={generatePath(absoluteRouteMap.children.org.children.tokenIdps.path, { orgId })}
          />
        }
      />
    </Routes>
  );
};

export default TokenIdpsOrganization;
