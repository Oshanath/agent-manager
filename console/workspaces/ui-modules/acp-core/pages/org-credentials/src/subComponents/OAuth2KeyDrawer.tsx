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

import { type FormEvent, useMemo, useState } from "react";
import {
  Alert,
  Autocomplete,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControl,
  FormLabel,
  Skeleton,
  Stack,
  TextField,
  Typography,
} from "@wso2/oxygen-ui";
import { KeyRound } from "@wso2/oxygen-ui-icons-react";
import {
  extractServerErrorMessage,
  useGenerateOAuth2KeyToken,
  useGetOAuth2Key,
  useListTokenIdps,
  useListTokenIdpTypes,
} from "@agent-management-platform/api-client";
import {
  DrawerContent,
  DrawerHeader,
  DrawerWrapper,
  TextInput,
} from "@agent-management-platform/views";
import type { OAuth2Key, OAuth2KeyTokenResponse } from "@agent-management-platform/types";
import { CopyField } from "./CopyField";

interface OAuth2KeyDrawerProps {
  orgName: string;
  /** The key from the list; the drawer reads its properties back from the token IdP. */
  oauth2Key: OAuth2Key | null;
  onClose: () => void;
}

function propertyText(value: unknown): string {
  if (Array.isArray(value)) return value.join(", ");
  return typeof value === "object" && value !== null ? JSON.stringify(value) : String(value);
}

/** A key's details, and an access token generated with its client secret. */
export function OAuth2KeyDrawer({ orgName, oauth2Key, onClose }: OAuth2KeyDrawerProps) {
  const detail = useGetOAuth2Key({ orgName, keyId: oauth2Key?.id });
  const generate = useGenerateOAuth2KeyToken();
  // The property labels the key form showed, from the key's token IdP type. Both lists are
  // cached by the pages that list them; a property they do not name shows its wire name.
  const idps = useListTokenIdps({ orgName });
  const types = useListTokenIdpTypes({ orgName }, { silent: true });
  const labelOf = useMemo(() => {
    const type = idps.data?.list.find((i) => i.id === oauth2Key?.tokenIdpId)?.type;
    const declared = types.data?.list.find((t) => t.type === type)?.keyProperties ?? [];
    return (name: string) => declared.find((p) => p.name === name)?.label ?? name;
  }, [idps.data, types.data, oauth2Key?.tokenIdpId]);
  const [clientSecret, setClientSecret] = useState("");
  const [scopes, setScopes] = useState<string[]>([]);
  const [token, setToken] = useState<OAuth2KeyTokenResponse | null>(null);
  // Separate from the token so the popup keeps its content while it fades out.
  const [tokenOpen, setTokenOpen] = useState(false);

  const close = () => {
    setClientSecret("");
    setScopes([]);
    setToken(null);
    setTokenOpen(false);
    generate.reset();
    onClose();
  };

  const handleGenerate = async (e: FormEvent) => {
    e.preventDefault();
    if (!oauth2Key || !clientSecret) return;
    try {
      setToken(
        await generate.mutateAsync({
          params: { orgName, keyId: oauth2Key.id },
          body: { clientSecret, scopes },
        }),
      );
      setTokenOpen(true);
    } catch {
      // Shown above the button.
    }
  };

  const properties = Object.entries(detail.data?.properties ?? {});
  const generateError = generate.error
    ? (extractServerErrorMessage(generate.error) ?? "Failed to generate an access token.")
    : null;

  return (
    <DrawerWrapper open={!!oauth2Key} onClose={close}>
      <DrawerHeader
        icon={<KeyRound size={24} />}
        title={oauth2Key?.displayName ?? "OAuth2 key"}
        onClose={close}
      />
      <DrawerContent>
        {oauth2Key && (
          <Stack spacing={3}>
            <Stack spacing={2}>
              <Typography variant="body2" color="text.secondary">
                On {oauth2Key.tokenIdpName}
              </Typography>
              <CopyField label="Client ID" value={oauth2Key.clientId} />
              {detail.data?.tokenEndpoint && (
                <CopyField label="Token endpoint" value={detail.data.tokenEndpoint} />
              )}
              {detail.isLoading && <Skeleton variant="rounded" height={64} />}
              {!!detail.error && (
                <Alert severity="warning">
                  {extractServerErrorMessage(detail.error) ??
                    "The client's properties couldn't be read from the token IdP."}
                </Alert>
              )}
              {properties.length > 0 && (
                <Box
                  component="dl"
                  sx={{ m: 0, display: "grid", gridTemplateColumns: "auto 1fr", gap: 1 }}
                >
                  {properties.map(([name, value]) => (
                    <Box key={name} sx={{ display: "contents" }}>
                      <Typography component="dt" variant="body2" color="text.secondary">
                        {labelOf(name)}
                      </Typography>
                      <Typography
                        component="dd"
                        variant="body2"
                        sx={{ m: 0, wordBreak: "break-all" }}
                      >
                        {propertyText(value)}
                      </Typography>
                    </Box>
                  ))}
                </Box>
              )}
            </Stack>

            <Divider />

            <Box component="form" onSubmit={handleGenerate} noValidate>
              <Stack spacing={2}>
                <Typography variant="subtitle1">Generate an access token</Typography>
                <Typography variant="body2" color="text.secondary">
                  Uses the client credentials grant. The client secret is sent for this request only
                  and is not stored.
                </Typography>
                <TextInput
                  id="oauth2-key-client-secret"
                  label="Client secret"
                  size="small"
                  type="password"
                  showPasswordToggle
                  autoComplete="off"
                  value={clientSecret}
                  onChange={(e) => setClientSecret(e.target.value)}
                  disabled={generate.isPending}
                />
                <FormControl fullWidth>
                  <FormLabel htmlFor="oauth2-key-scopes">Scopes (optional)</FormLabel>
                  <Autocomplete
                    id="oauth2-key-scopes"
                    multiple
                    freeSolo
                    options={[]}
                    value={scopes}
                    disabled={generate.isPending}
                    onChange={(_, next) => setScopes(next as string[])}
                    renderValue={(items, getItemProps) =>
                      items.map((item, index) => {
                        const { key, ...itemProps } = getItemProps({ index });
                        return <Chip key={key} label={item} size="small" {...itemProps} />;
                      })
                    }
                    renderInput={(params) => (
                      <TextField
                        {...params}
                        size="small"
                        helperText="Press Enter to add each scope."
                      />
                    )}
                  />
                </FormControl>
                {generateError && <Alert severity="error">{generateError}</Alert>}
                <Box>
                  <Button
                    type="submit"
                    variant="contained"
                    disabled={!clientSecret || generate.isPending}
                  >
                    {generate.isPending ? "Generating…" : "Generate token"}
                  </Button>
                </Box>
              </Stack>
            </Box>
          </Stack>
        )}
      </DrawerContent>
      <Dialog open={tokenOpen} onClose={() => setTokenOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Access token</DialogTitle>
        {token && (
          <DialogContent>
            <Stack spacing={1}>
              <CopyField label="Access token" value={token.accessToken} />
              <Typography variant="caption" color="text.secondary">
                {[
                  token.tokenType,
                  token.expiresIn ? `expires in ${token.expiresIn} seconds` : undefined,
                  token.scopes.length ? `scopes: ${token.scopes.join(" ")}` : "no scopes",
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </Typography>
            </Stack>
          </DialogContent>
        )}
        <DialogActions>
          <Button variant="contained" onClick={() => setTokenOpen(false)}>
            Close
          </Button>
        </DialogActions>
      </Dialog>
    </DrawerWrapper>
  );
}
