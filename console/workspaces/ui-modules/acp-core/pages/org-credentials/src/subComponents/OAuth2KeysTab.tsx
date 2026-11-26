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

import { useMemo, useState } from "react";
import {
  Button,
  IconButton,
  ListingTable,
  SearchBar,
  Stack,
  Tooltip,
  Typography,
} from "@wso2/oxygen-ui";
import { KeyRound, Plus, Search, Trash2 } from "@wso2/oxygen-ui-icons-react";
import { generatePath, useLocation, useNavigate, useParams } from "react-router-dom";
import {
  extractServerErrorMessage,
  useDeleteOAuth2Key,
  useListOAuth2Keys,
} from "@agent-management-platform/api-client";
import {
  formatRelativeTime,
  isListEmpty,
  ResourceListShell,
  useConfirmationDialog,
} from "@agent-management-platform/shared-component";
import { useCredentialsFeatures } from "@agent-management-platform/feature-management";
import { returnToState } from "@agent-management-platform/views";
import { absoluteRouteMap, type OAuth2Key } from "@agent-management-platform/types";
import { OAuth2KeyDrawer } from "./OAuth2KeyDrawer";

export function OAuth2KeysTab() {
  const { orgId = "" } = useParams<{ orgId: string }>();
  const navigate = useNavigate();
  const location = useLocation();
  const { canCreateOAuth2Keys, canDeleteOAuth2Keys } = useCredentialsFeatures();
  const { addConfirmation } = useConfirmationDialog();
  const [search, setSearch] = useState("");
  const [open, setOpen] = useState<OAuth2Key | null>(null);
  const { data, isLoading, error } = useListOAuth2Keys({ orgName: orgId });
  // mutate, not mutateAsync: a refusal is shown by the mutation's own error notification.
  const { mutate: deleteKey } = useDeleteOAuth2Key();

  const keys = useMemo(() => data?.list ?? [], [data]);
  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return keys;
    return keys.filter((k) =>
      [k.displayName, k.clientId, k.tokenIdpName].join(" ").toLowerCase().includes(q),
    );
  }, [keys, search]);

  const addButton = canCreateOAuth2Keys ? (
    <Button
      variant="contained"
      startIcon={<Plus size={16} />}
      sx={{ whiteSpace: "nowrap", flexShrink: 0 }}
      onClick={() =>
        navigate(
          generatePath(
            absoluteRouteMap.children.org.children.credentials.children.oauth2Keys.children.add
              .path,
            { orgId },
          ),
          { state: returnToState(location) },
        )
      }
    >
      Generate key
    </Button>
  ) : undefined;

  const confirmDelete = (key: OAuth2Key) =>
    addConfirmation({
      analytics: { entity: "oauth2-key", action: "delete" },
      title: "Delete OAuth2 key",
      description:
        `Are you sure you want to delete "${key.displayName}"? A client the platform registered ` +
        `is deleted at ${key.tokenIdpName} too, and its tokens can no longer be renewed. This ` +
        "action can't be undone.",
      confirmButtonText: "Delete",
      confirmButtonColor: "error",
      confirmButtonIcon: <Trash2 size={16} />,
      onConfirm: () => deleteKey({ orgName: orgId, keyId: key.id }),
    });

  // The list sits in a tab, so its create button is in the toolbar beside the search.
  const toolbar = (
    <Stack direction={{ xs: "column", md: "row" }} spacing={1.5} alignItems={{ md: "center" }}>
      <SearchBar
        placeholder="Search OAuth2 keys"
        size="small"
        fullWidth
        value={search}
        onChange={(e: React.ChangeEvent<HTMLInputElement>) => setSearch(e.target.value)}
      />
      {addButton}
    </Stack>
  );

  return (
    <>
      <ResourceListShell
        resourceName="oauth2-keys"
        disablePaper
        searchValue={search}
        onSearchChange={setSearch}
        toolbar={toolbar}
        error={
          error
            ? new Error(
                `Couldn't load OAuth2 keys. ${
                  extractServerErrorMessage(error) ?? "Reload the page to try again."
                }`,
              )
            : undefined
        }
        isLoading={isLoading}
        isEmpty={isListEmpty({ isLoading, count: keys.length, isFiltered: !!search.trim() })}
        isSearchEmpty={filtered.length === 0}
        emptyState={{
          illustration: <KeyRound size={64} />,
          title: "No OAuth2 keys yet",
          description:
            "Generate a key on one of your token IdPs, then use it to get access tokens " +
            "with the client credentials grant.",
          action: addButton,
        }}
        searchEmptyState={{
          illustration: <Search size={64} />,
          title: "No OAuth2 keys found",
          description: "Try a different keyword or clear the search filter.",
        }}
      >
        <ListingTable>
          <ListingTable.Head>
            <ListingTable.Row>
              <ListingTable.Cell>Name</ListingTable.Cell>
              <ListingTable.Cell>Token IdP</ListingTable.Cell>
              <ListingTable.Cell>Client ID</ListingTable.Cell>
              <ListingTable.Cell width="140px">Created</ListingTable.Cell>
              <ListingTable.Cell width="100px" align="right">
                Actions
              </ListingTable.Cell>
            </ListingTable.Row>
          </ListingTable.Head>
          <ListingTable.Body>
            {filtered.map((key) => (
              <ListingTable.Row
                key={key.id}
                hover
                sx={{ cursor: "pointer" }}
                onClick={() => setOpen(key)}
              >
                <ListingTable.Cell>
                  <Typography variant="body2" fontWeight={600} noWrap title={key.displayName}>
                    {key.displayName}
                  </Typography>
                </ListingTable.Cell>
                <ListingTable.Cell>
                  <Typography variant="body2" color="text.secondary" noWrap>
                    {key.tokenIdpName}
                  </Typography>
                </ListingTable.Cell>
                <ListingTable.Cell>
                  <Typography
                    variant="body2"
                    color="text.secondary"
                    noWrap
                    sx={{ fontFamily: "monospace" }}
                  >
                    {key.clientId}
                  </Typography>
                </ListingTable.Cell>
                <ListingTable.Cell>
                  <Typography variant="caption" color="text.secondary" noWrap>
                    {formatRelativeTime(key.createdAt)}
                  </Typography>
                </ListingTable.Cell>
                <ListingTable.Cell align="right" onClick={(e) => e.stopPropagation()}>
                  <Stack direction="row" spacing={0.5} justifyContent="flex-end">
                    <Tooltip title="Generate token">
                      <IconButton
                        size="small"
                        aria-label={`Generate a token with ${key.displayName}`}
                        onClick={() => setOpen(key)}
                      >
                        <KeyRound size={16} />
                      </IconButton>
                    </Tooltip>
                    {canDeleteOAuth2Keys && (
                      <Tooltip title="Delete">
                        <IconButton
                          size="small"
                          color="error"
                          aria-label={`Delete ${key.displayName}`}
                          onClick={() => confirmDelete(key)}
                        >
                          <Trash2 size={16} />
                        </IconButton>
                      </Tooltip>
                    )}
                  </Stack>
                </ListingTable.Cell>
              </ListingTable.Row>
            ))}
          </ListingTable.Body>
        </ListingTable>
      </ResourceListShell>
      <OAuth2KeyDrawer orgName={orgId} oauth2Key={open} onClose={() => setOpen(null)} />
    </>
  );
}
