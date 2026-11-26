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

import { type ReactNode, useMemo, useState } from "react";
import {
  Chip,
  IconButton,
  ListingTable,
  Stack,
  Switch,
  Tooltip,
  Typography,
} from "@wso2/oxygen-ui";
import { KeyRound, Pencil, Search, Trash2 } from "@wso2/oxygen-ui-icons-react";
import { generatePath, useLocation, useNavigate, useParams } from "react-router-dom";
import {
  extractServerErrorMessage,
  useDeleteTokenIdp,
  useListTokenIdps,
  useListTokenIdpTypes,
  useSetTokenIdpEnabled,
} from "@agent-management-platform/api-client";
import {
  isListEmpty,
  ResourceListShell,
  useConfirmationDialog,
} from "@agent-management-platform/shared-component";
import { useTokenIdpFeatures } from "@agent-management-platform/feature-management";
import { returnToState } from "@agent-management-platform/views";
import { absoluteRouteMap, type TokenIdp } from "@agent-management-platform/types";
import { typeLabel } from "../form/tokenIdpForm";

interface TokenIdpsTableProps {
  /** The create button for the empty state; the page header has it otherwise. */
  addAction?: ReactNode;
}

export function TokenIdpsTable({ addAction }: TokenIdpsTableProps) {
  const { orgId = "" } = useParams<{ orgId: string }>();
  const navigate = useNavigate();
  const location = useLocation();
  const { canUpdate, canDelete } = useTokenIdpFeatures();
  const { addConfirmation } = useConfirmationDialog();
  const [search, setSearch] = useState("");
  // The value each switch was moved to, until the server answers.
  const [pendingEnabled, setPendingEnabled] = useState<Record<string, boolean>>({});

  const { data, isLoading, error } = useListTokenIdps({ orgName: orgId });
  // Only labels the Type column; without it the column shows the driver id.
  const { data: types } = useListTokenIdpTypes({ orgName: orgId }, { silent: true });
  const { mutateAsync: setEnabled } = useSetTokenIdpEnabled();
  // mutate, not mutateAsync: a refusal is shown by the mutation's own error notification.
  const { mutate: deleteTokenIdp } = useDeleteTokenIdp();

  const idps = useMemo(() => data?.list ?? [], [data]);
  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return idps;
    return idps.filter((idp) =>
      [idp.displayName, idp.tokenEndpoint, typeLabel(idp.type, types?.list)]
        .join(" ")
        .toLowerCase()
        .includes(q),
    );
  }, [idps, search, types]);

  const editPath = (idp: TokenIdp) =>
    generatePath(absoluteRouteMap.children.org.children.tokenIdps.children.edit.path, {
      orgId,
      tokenIdpId: idp.id,
    });
  const openEdit = (idp: TokenIdp) =>
    navigate(editPath(idp), { state: returnToState(location) });

  // The switch shows what the server stored: the list cache takes its answer on
  // success, and on failure the pending value is dropped so the switch goes back.
  const toggle = async (idp: TokenIdp, enabled: boolean) => {
    setPendingEnabled((prev) => ({ ...prev, [idp.id]: enabled }));
    try {
      await setEnabled({ params: { orgName: orgId, tokenIdpId: idp.id }, idp, enabled });
    } catch {
      // The mutation shows the API's message.
    } finally {
      setPendingEnabled((prev) => {
        const next = { ...prev };
        delete next[idp.id];
        return next;
      });
    }
  };

  const confirmDelete = (idp: TokenIdp) =>
    addConfirmation({
      analytics: { entity: "token-idp", action: "delete" },
      title: "Delete token IdP",
      description:
        `Are you sure you want to delete "${idp.displayName}"? Applications relying on it ` +
        "will no longer be able to obtain tokens from it. This action can't be undone.",
      confirmButtonText: "Delete",
      confirmButtonColor: "error",
      confirmButtonIcon: <Trash2 size={16} />,
      onConfirm: () => deleteTokenIdp({ orgName: orgId, tokenIdpId: idp.id }),
    });

  const row = (idp: TokenIdp) => {
    const pending = pendingEnabled[idp.id];
    const enabled = pending ?? idp.enabled;
    return (
      <ListingTable.Row
        key={idp.id}
        hover={canUpdate}
        sx={{ cursor: canUpdate ? "pointer" : "default" }}
        onClick={canUpdate ? () => openEdit(idp) : undefined}
      >
        <ListingTable.Cell>
          <Typography variant="body2" fontWeight={600} noWrap title={idp.displayName}>
            {idp.displayName}
          </Typography>
        </ListingTable.Cell>
        <ListingTable.Cell>
          <Tooltip title={idp.tokenEndpoint}>
            <Typography
              variant="body2"
              color="text.secondary"
              noWrap
              sx={{ maxWidth: { xs: 160, md: 320 }, fontFamily: "monospace" }}
            >
              {idp.tokenEndpoint}
            </Typography>
          </Tooltip>
        </ListingTable.Cell>
        <ListingTable.Cell>
          <Tooltip
            title={
              idp.canGenerateKeys
                ? "The platform registers OAuth2 applications here."
                : "Applications are created in the identity server; the platform records their client IDs."
            }
          >
            <Chip label={typeLabel(idp.type, types?.list)} size="small" variant="outlined" />
          </Tooltip>
        </ListingTable.Cell>
        <ListingTable.Cell onClick={(e) => e.stopPropagation()}>
          <Tooltip title={enabled ? "Enabled" : "Disabled"}>
            <span>
              <Switch
                size="small"
                checked={enabled}
                disabled={!canUpdate || pending !== undefined}
                slotProps={{ input: { "aria-label": `Enable ${idp.displayName}` } }}
                onChange={(_, value) => void toggle(idp, value)}
              />
            </span>
          </Tooltip>
        </ListingTable.Cell>
        <ListingTable.Cell align="right" onClick={(e) => e.stopPropagation()}>
          <Stack direction="row" spacing={0.5} justifyContent="flex-end">
            {canUpdate && (
              <Tooltip title="Edit">
                <IconButton
                  size="small"
                  aria-label={`Edit ${idp.displayName}`}
                  onClick={() => openEdit(idp)}
                >
                  <Pencil size={16} />
                </IconButton>
              </Tooltip>
            )}
            {canDelete && (
              <Tooltip title="Delete">
                <IconButton
                  size="small"
                  color="error"
                  aria-label={`Delete ${idp.displayName}`}
                  onClick={() => confirmDelete(idp)}
                >
                  <Trash2 size={16} />
                </IconButton>
              </Tooltip>
            )}
          </Stack>
        </ListingTable.Cell>
      </ListingTable.Row>
    );
  };

  return (
    <ResourceListShell
      resourceName="token-idps"
      searchValue={search}
      onSearchChange={setSearch}
      searchPlaceholder="Search token IdPs"
      searchDisabled={isLoading}
      error={
        error
          ? new Error(
              `Failed to load token IdPs. ${
                extractServerErrorMessage(error) ?? "Please try again."
              }`,
            )
          : undefined
      }
      isLoading={isLoading}
      isEmpty={isListEmpty({ isLoading, count: idps.length, isFiltered: !!search.trim() })}
      isSearchEmpty={filtered.length === 0}
      emptyState={{
        illustration: <KeyRound size={64} />,
        title: "No token IdPs yet",
        description:
          "Add the OAuth2 authorization server that issues tokens for your applications.",
        action: addAction,
      }}
      searchEmptyState={{
        illustration: <Search size={64} />,
        title: "No token IdPs found",
        description: "Try a different keyword or clear the search filter.",
      }}
    >
      <ListingTable>
        <ListingTable.Head>
          <ListingTable.Row>
            <ListingTable.Cell>Name</ListingTable.Cell>
            <ListingTable.Cell>Token endpoint</ListingTable.Cell>
            <ListingTable.Cell width="160px">Type</ListingTable.Cell>
            <ListingTable.Cell width="100px">Status</ListingTable.Cell>
            <ListingTable.Cell width="100px" align="right">
              Actions
            </ListingTable.Cell>
          </ListingTable.Row>
        </ListingTable.Head>
        <ListingTable.Body>{filtered.map(row)}</ListingTable.Body>
      </ListingTable>
    </ResourceListShell>
  );
}
