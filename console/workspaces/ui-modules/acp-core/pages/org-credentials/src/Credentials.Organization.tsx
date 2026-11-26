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

import React from "react";
import { Box, Divider, ListingTable, Stack, Tab, Tabs } from "@wso2/oxygen-ui";
import {
  generatePath,
  Navigate,
  Route,
  Routes,
  useParams,
  useSearchParams,
} from "react-router-dom";
import { useCredentialsFeatures } from "@agent-management-platform/feature-management";
import {
  PageLayout,
  useExternalComponentModulesByMountPoint,
} from "@agent-management-platform/views";
import {
  absoluteRouteMap,
  PLUGIN_MOUNT_POINTS,
  relativeRouteMap,
} from "@agent-management-platform/types";
import { AddOAuth2Key } from "./subComponents/AddOAuth2Key";
import { OAuth2KeysTab } from "./subComponents/OAuth2KeysTab";

const OAUTH2_KEYS_TAB = "oauth2-keys";

const oauth2KeyRoutes = relativeRouteMap.children.org.children.credentials.children.oauth2Keys;

function CredentialsPage() {
  const { canViewOAuth2Keys } = useCredentialsFeatures();
  // Tabs the active modules add, e.g. the AI Gateway's LLM service provider API keys.
  const moduleTabs = useExternalComponentModulesByMountPoint(
    PLUGIN_MOUNT_POINTS.orgCredentialsTabs,
  );
  const [searchParams, setSearchParams] = useSearchParams();
  const tabs = [
    ...(canViewOAuth2Keys ? [{ key: OAUTH2_KEYS_TAB, label: "OAuth2 keys" }] : []),
    ...moduleTabs.map((m) => ({ key: m.moduleName, label: m.label ?? m.moduleName })),
  ];
  const requested = searchParams.get("tab");
  const tab = tabs.find((t) => t.key === requested)?.key ?? tabs[0]?.key;
  const ModuleTab = moduleTabs.find((m) => m.moduleName === tab)?.component;

  return (
    <PageLayout
      title="Credentials"
      description="The keys your applications and agents authenticate with."
      disableIcon
    >
      {/* One box around the tabs and their lists, as on the Events page. */}
      <ListingTable.Container>
        <Stack spacing={2.5}>
          <Box>
            <Tabs
              value={tab ?? false}
              onChange={(_, v: string) => setSearchParams({ tab: v }, { replace: true })}
            >
              {tabs.map((t) => (
                <Tab key={t.key} value={t.key} label={t.label} />
              ))}
            </Tabs>
            <Divider />
          </Box>
          <Box sx={{ px: 2, pb: 2 }}>
            {tab === OAUTH2_KEYS_TAB ? <OAuth2KeysTab /> : ModuleTab && <ModuleTab />}
          </Box>
        </Stack>
      </ListingTable.Container>
    </PageLayout>
  );
}

export const CredentialsOrganization: React.FC = () => {
  const { orgId = "" } = useParams<{ orgId: string }>();
  const { canCreateOAuth2Keys } = useCredentialsFeatures();

  return (
    <Routes>
      <Route index element={<CredentialsPage />} />
      {canCreateOAuth2Keys && (
        <Route
          path={`${oauth2KeyRoutes.path}/${oauth2KeyRoutes.children.add.path}`}
          element={<AddOAuth2Key />}
        />
      )}
      <Route
        path="*"
        element={
          <Navigate
            replace
            to={generatePath(absoluteRouteMap.children.org.children.credentials.path, { orgId })}
          />
        }
      />
    </Routes>
  );
};

export default CredentialsOrganization;
