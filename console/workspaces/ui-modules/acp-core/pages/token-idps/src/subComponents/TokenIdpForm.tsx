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

import { type FormEvent, useMemo, useState } from "react";
import {
  Alert,
  Autocomplete,
  Box,
  Button,
  Chip,
  CircularProgress,
  FormControl,
  FormLabel,
  Grid,
  IconButton,
  InputAdornment,
  MenuItem,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from "@wso2/oxygen-ui";
import { AppWindow, Fingerprint, RefreshCw } from "@wso2/oxygen-ui-icons-react";
import { useNavigate } from "react-router-dom";
import {
  extractServerErrorMessage,
  useCreateTokenIdp,
  useDiscoverTokenIdpEndpoints,
  useUpdateTokenIdp,
} from "@agent-management-platform/api-client";
import { useUnsavedChangesGuard } from "@agent-management-platform/shared-component";
import {
  FormGridSpacer,
  SelectionCard,
  selectionGridSx,
  TextInput,
  useFormValidation,
} from "@agent-management-platform/views";
import type { TokenIdp, TokenIdpAuthMethod, TokenIdpType } from "@agent-management-platform/types";
import {
  discoveredEndpoints,
  initialValues,
  isSecretHeld,
  joinWords,
  registeringTypes,
  TOKEN_IDP_LIMITS,
  toCreateRequest,
  tokenIdpFormSchema,
  toUpdateRequest,
  validateTokenIdpForm,
  type TokenIdpFormValues,
  type TokenIdpMode,
} from "../form/tokenIdpForm";

const SHORT = { xs: 12, md: 6, xl: 4 } as const;
const LONG = { xs: 12, xl: 8 } as const;

const MODE_OPTIONS: Array<{
  value: TokenIdpMode;
  title: string;
  description: string;
  fullDescription: string;
  icon: typeof AppWindow;
}> = [
  {
    value: "register",
    title: "In the platform",
    description: "The platform registers an application when a developer asks for keys.",
    fullDescription:
      "The platform registers a client credentials application on the identity server when " +
      "a developer asks for keys, then updates and deletes it from here, so they get a " +
      "client ID and secret without leaving the platform.",
    icon: AppWindow,
  },
  {
    value: "provide",
    title: "In the identity server",
    description: "Applications are created there; the platform records only their client IDs.",
    fullDescription:
      "Applications are created and maintained in the identity server. A developer pastes " +
      "the client ID here and the platform only records it, registering nothing.",
    icon: Fingerprint,
  },
];

const AUTH_METHODS: Array<{ value: TokenIdpAuthMethod; label: string }> = [
  { value: "client_credentials", label: "Client credentials" },
  { value: "basic", label: "Basic authentication" },
  { value: "api_key", label: "API key" },
];

const DISCOVERY_HINT =
  "Reads the server's metadata document and fills in the endpoints below. They stay " +
  "editable, and the URL itself is not saved.";

const KEEP_SECRET_PLACEHOLDER = "Leave blank to keep the stored secret";

type TextFieldName = {
  [K in keyof TokenIdpFormValues]: TokenIdpFormValues[K] extends string ? K : never;
}[keyof TokenIdpFormValues];

interface DiscoveryStatus {
  message: string;
  error?: boolean;
}

export interface TokenIdpFormProps {
  orgName: string;
  types: TokenIdpType[];
  /** The token IdP being edited; absent when adding one. */
  stored?: TokenIdp;
  /** Where Cancel and a successful save go. */
  returnTo: string;
}

/**
 * Adds or edits a token IdP. Secrets are write-only: the form never shows them, and on
 * edit a blank one keeps the stored value. Enabling is not edited here: the list's
 * switch owns it, so a stale form cannot undo a toggle made since it was opened.
 */
export function TokenIdpForm({ orgName, types, stored, returnTo }: TokenIdpFormProps) {
  const navigate = useNavigate();
  const isEdit = Boolean(stored);
  const [values, setValues] = useState<TokenIdpFormValues>(() => initialValues(types, stored));
  const [initialSnapshot] = useState(() => JSON.stringify(values));
  const isDirty = JSON.stringify(values) !== initialSnapshot;
  const { allowNavigation } = useUnsavedChangesGuard(isDirty);

  const schema = useMemo(() => tokenIdpFormSchema(stored?.provisioning), [stored]);
  const { errors, validateField, validateForm, setFieldError } = useFormValidation(schema);

  const create = useCreateTokenIdp();
  const update = useUpdateTokenIdp();
  const save = isEdit ? update : create;
  const discover = useDiscoverTokenIdpEndpoints();
  const [discoveryUrl, setDiscoveryUrl] = useState("");
  const [discoveryStatus, setDiscoveryStatus] = useState<DiscoveryStatus | null>(null);

  const typeOptions = useMemo(() => {
    const offered = registeringTypes(types);
    // A stored type this build no longer ships still shows (the field is locked on edit).
    if (values.type && !offered.some((t) => t.type === values.type)) {
      const missing: TokenIdpType = {
        type: values.type,
        label: values.type,
        keyCreation: "register",
        keyProperties: [],
      };
      return [...offered, missing];
    }
    return offered;
  }, [types, values.type]);
  const registering = values.mode === "register";
  const secretHeld = isSecretHeld(stored?.provisioning, values.authMethod);
  const isValid = Object.keys(validateTokenIdpForm(values, stored?.provisioning)).length === 0;

  const change = (patch: Partial<TokenIdpFormValues>) => {
    const next = { ...values, ...patch };
    setValues(next);
    // Re-check only the fields this change touched, so untouched ones stay quiet.
    for (const field of Object.keys(patch) as Array<keyof TokenIdpFormValues>) {
      setFieldError(field, validateField(field, next[field], next));
    }
  };

  const fetchEndpoints = async () => {
    const url = discoveryUrl.trim();
    if (!url) {
      setDiscoveryStatus({ message: "Enter the discovery document URL first.", error: true });
      return;
    }
    setDiscoveryStatus({ message: "Reading the discovery document…" });
    try {
      const found = await discover.mutateAsync({ params: { orgName }, body: { url } });
      const { patch, filled } = discoveredEndpoints(found, values.mode);
      if (!filled.length) {
        setDiscoveryStatus({
          message: "The discovery document lists none of these endpoints.",
          error: true,
        });
        return;
      }
      // An updater, so fields typed while the document was being read are kept.
      setValues((prev) => ({ ...prev, ...patch }));
      for (const field of Object.keys(patch) as Array<keyof typeof patch>) {
        setFieldError(field, undefined);
      }
      const plural = filled.length > 1;
      setDiscoveryStatus({
        message:
          `Filled in the ${joinWords(filled)} endpoint${plural ? "s" : ""}. ` +
          `Check ${plural ? "them" : "it"} before adding the token IdP.`,
      });
    } catch (error) {
      setDiscoveryStatus({
        message:
          extractServerErrorMessage(error) ??
          "The discovery document could not be read from that URL.",
        error: true,
      });
    }
  };

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (!validateForm(values)) return;
    try {
      if (stored) {
        await update.mutateAsync({
          params: { orgName, tokenIdpId: stored.id },
          body: toUpdateRequest(values, stored),
        });
      } else {
        await create.mutateAsync({ params: { orgName }, body: toCreateRequest(values) });
      }
      allowNavigation(() => navigate(returnTo));
    } catch {
      // Shown above the form from the mutation's error.
    }
  };

  const handleCancel = () => allowNavigation(() => navigate(returnTo));

  // A render helper, not a component, so inputs keep focus across renders.
  const textField = (
    field: TextFieldName,
    label: string,
    options: {
      placeholder: string;
      maxLength: number;
      helperText?: string;
      optional?: boolean;
      secret?: boolean;
    },
  ) => (
    <TextInput
      id={`token-idp-${field}`}
      label={options.optional ? `${label} (optional)` : label}
      size="small"
      value={values[field]}
      onChange={(e) => change({ [field]: e.target.value } as Partial<TokenIdpFormValues>)}
      placeholder={options.placeholder}
      maxLength={options.maxLength}
      hideCharacterCount={values[field].length < options.maxLength}
      error={Boolean(errors[field])}
      helperText={errors[field] ?? options.helperText}
      disabled={save.isPending}
      type={options.secret ? "password" : "text"}
      showPasswordToggle={options.secret}
      autoComplete={options.secret ? "new-password" : "off"}
    />
  );

  const secretField = (
    field: "clientSecret" | "password" | "apiKey",
    label: string,
    size: typeof SHORT | typeof LONG = SHORT,
  ) => (
    <Grid size={size}>
      {textField(field, label, {
        maxLength: TOKEN_IDP_LIMITS.secret,
        secret: true,
        optional: secretHeld,
        placeholder: secretHeld ? KEEP_SECRET_PLACEHOLDER : `Enter the ${label.toLowerCase()}`,
      })}
    </Grid>
  );

  const saveError = save.error
    ? (extractServerErrorMessage(save.error) ?? "Failed to save the token IdP.")
    : null;

  return (
    <Box component="form" onSubmit={handleSubmit} noValidate>
      <Stack spacing={3}>
        {saveError && <Alert severity="error">{saveError}</Alert>}

        <Grid container spacing={2.5}>
          <Grid size={SHORT}>
            {textField("displayName", "Name", {
              placeholder: "e.g. Corporate IdP",
              maxLength: TOKEN_IDP_LIMITS.displayName,
            })}
          </Grid>
          <FormGridSpacer columns={8} />

          {/* Settled at creation, so editing states it rather than asking again. */}
          {!isEdit && (
            <>
              <Grid size={LONG}>
                <FormControl fullWidth>
                  <FormLabel id="token-idp-mode-label">Where are OAuth2 applications managed?</FormLabel>
                  <Box role="radiogroup" aria-labelledby="token-idp-mode-label" sx={selectionGridSx(2)}>
                    {MODE_OPTIONS.map(({ value, icon: Icon, ...option }) => (
                      <SelectionCard
                        key={value}
                        icon={<Icon size={18} />}
                        {...option}
                        selected={values.mode === value}
                        onSelect={() => change({ mode: value })}
                        disabled={save.isPending}
                      />
                    ))}
                  </Box>
                </FormControl>
              </Grid>
              <FormGridSpacer />
            </>
          )}
          {isEdit && !registering && (
            <>
              <Grid size={LONG}>
                <TextInput
                  id="token-idp-applications"
                  label="OAuth2 applications"
                  size="small"
                  value="Managed in the identity server"
                  disabled
                  helperText={
                    "Applications are created in the identity server and only their client IDs " +
                    "are recorded here. Fixed at creation: add a new token IdP to have the " +
                    "platform register them."
                  }
                />
              </Grid>
              <FormGridSpacer />
            </>
          )}

          {registering && (
            <>
              <Grid size={SHORT}>
                <TextInput
                  select
                  id="token-idp-type"
                  label="Type"
                  size="small"
                  value={values.type}
                  onChange={(e) => change({ type: e.target.value })}
                  disabled={isEdit || save.isPending}
                  error={Boolean(errors.type)}
                  helperText={
                    errors.type ??
                    (isEdit
                      ? "Fixed when the token IdP was created."
                      : "The identity server product. Fixed once the token IdP is added.")
                  }
                >
                  {typeOptions.map((t) => (
                    <MenuItem key={t.type} value={t.type}>
                      {t.label}
                    </MenuItem>
                  ))}
                </TextInput>
              </Grid>
              <FormGridSpacer columns={8} />
            </>
          )}

          {/* Add only: on edit the endpoints are settled, and re-reading them would
              overwrite a value corrected by hand. */}
          {!isEdit && (
            <>
              <Grid size={LONG}>
                <TextInput
                  id="token-idp-discovery-url"
                  label="Discovery URL (optional)"
                  size="small"
                  value={discoveryUrl}
                  onChange={(e) => setDiscoveryUrl(e.target.value)}
                  onKeyDown={(e) => {
                    // Enter fetches rather than submitting the form.
                    if (e.key === "Enter") {
                      e.preventDefault();
                      void fetchEndpoints();
                    }
                  }}
                  placeholder="https://idp.example.com/oauth2/token/.well-known/openid-configuration"
                  maxLength={TOKEN_IDP_LIMITS.url}
                  hideCharacterCount={discoveryUrl.length < TOKEN_IDP_LIMITS.url}
                  disabled={save.isPending}
                  error={discoveryStatus?.error}
                  helperText={
                    discoveryStatus ? (
                      <Typography
                        component="span"
                        variant="inherit"
                        color={discoveryStatus.error ? "error" : "success.main"}
                        role="status"
                      >
                        {discoveryStatus.message}
                      </Typography>
                    ) : (
                      DISCOVERY_HINT
                    )
                  }
                  slotProps={{
                    input: {
                      endAdornment: (
                        <InputAdornment position="end">
                          <Tooltip title="Fetch endpoints">
                            <span>
                              <IconButton
                                aria-label="Fetch endpoints from this discovery URL"
                                onClick={() => void fetchEndpoints()}
                                disabled={discover.isPending || save.isPending}
                                edge="end"
                                size="small"
                              >
                                {discover.isPending ? (
                                  <CircularProgress size={16} />
                                ) : (
                                  <RefreshCw size={16} />
                                )}
                              </IconButton>
                            </span>
                          </Tooltip>
                        </InputAdornment>
                      ),
                    },
                  }}
                />
              </Grid>
              <FormGridSpacer />
            </>
          )}

          <Grid size={LONG}>
            {textField("tokenEndpoint", "Token endpoint", {
              placeholder: "https://idp.example.com/oauth2/token",
              maxLength: TOKEN_IDP_LIMITS.url,
            })}
          </Grid>
          <FormGridSpacer />

          {registering && (
            <>
              <Grid size={LONG}>
                {textField("registrationEndpoint", "Registration endpoint", {
                  placeholder: "https://idp.example.com/oauth2/dcr/register",
                  maxLength: TOKEN_IDP_LIMITS.url,
                  helperText: "The Dynamic Client Registration (RFC 7591) endpoint.",
                })}
              </Grid>
              <FormGridSpacer />

              <Grid size={SHORT}>
                <TextInput
                  select
                  id="token-idp-auth-method"
                  label="How the platform authenticates to it"
                  size="small"
                  value={values.authMethod}
                  onChange={(e) => change({ authMethod: e.target.value as TokenIdpAuthMethod })}
                  disabled={save.isPending}
                  helperText="The credential the platform presents to register applications."
                >
                  {AUTH_METHODS.map((m) => (
                    <MenuItem key={m.value} value={m.value}>
                      {m.label}
                    </MenuItem>
                  ))}
                </TextInput>
              </Grid>
              <FormGridSpacer columns={8} />

              {values.authMethod === "client_credentials" && (
                <>
                  <Grid size={SHORT}>
                    {textField("clientId", "Client ID", {
                      placeholder: "e.g. amp-provisioner",
                      maxLength: TOKEN_IDP_LIMITS.clientId,
                    })}
                  </Grid>
                  {secretField("clientSecret", "Client secret")}
                  <FormGridSpacer />
                  <Grid size={LONG}>
                    <FormControl fullWidth>
                      <FormLabel htmlFor="token-idp-scopes">Scopes (optional)</FormLabel>
                      <Autocomplete
                        id="token-idp-scopes"
                        multiple
                        freeSolo
                        options={[]}
                        value={values.scopes}
                        disabled={save.isPending}
                        onChange={(_, scopes) => change({ scopes: scopes as string[] })}
                        renderValue={(scopes, getItemProps) =>
                          scopes.map((scope, index) => {
                            const { key, ...itemProps } = getItemProps({ index });
                            return <Chip key={key} label={scope} size="small" {...itemProps} />;
                          })
                        }
                        renderInput={(params) => (
                          <TextField
                            {...params}
                            size="small"
                            placeholder="e.g. internal_client_management"
                            helperText="Requested when minting the provisioning token. Press Enter to add each scope."
                          />
                        )}
                      />
                    </FormControl>
                  </Grid>
                  <FormGridSpacer />
                  <Grid size={LONG}>
                    {textField("resource", "Resource indicator", {
                      optional: true,
                      placeholder: "https://idp.example.com/api",
                      maxLength: TOKEN_IDP_LIMITS.url,
                      helperText:
                        "RFC 8707. Some identity servers will not issue a usable token without it.",
                    })}
                  </Grid>
                  <FormGridSpacer />
                </>
              )}

              {values.authMethod === "basic" && (
                <>
                  <Grid size={SHORT}>
                    {textField("username", "Username", {
                      placeholder: "e.g. admin",
                      maxLength: TOKEN_IDP_LIMITS.username,
                    })}
                  </Grid>
                  {secretField("password", "Password")}
                  <FormGridSpacer />
                </>
              )}

              {values.authMethod === "api_key" && (
                <>
                  <Grid size={SHORT}>
                    {textField("headerName", "Header name", {
                      optional: true,
                      placeholder: "Authorization",
                      maxLength: TOKEN_IDP_LIMITS.headerName,
                      helperText: "Where the key is sent. Defaults to Authorization.",
                    })}
                  </Grid>
                  <Grid size={SHORT}>
                    {textField("scheme", "Scheme", {
                      optional: true,
                      placeholder: "Bearer",
                      maxLength: TOKEN_IDP_LIMITS.scheme,
                      helperText: "The word before the key. Leave blank to send the key on its own.",
                    })}
                  </Grid>
                  <FormGridSpacer />
                  {secretField("apiKey", "API key", LONG)}
                  <FormGridSpacer />
                </>
              )}
            </>
          )}
        </Grid>

        <Stack direction="row" spacing={1} justifyContent="flex-start">
          <Button variant="outlined" onClick={handleCancel} disabled={save.isPending}>
            Cancel
          </Button>
          <Button type="submit" variant="contained" disabled={!isValid || save.isPending}>
            {save.isPending ? "Saving…" : isEdit ? "Save" : "Add token IdP"}
          </Button>
        </Stack>
      </Stack>
    </Box>
  );
}
