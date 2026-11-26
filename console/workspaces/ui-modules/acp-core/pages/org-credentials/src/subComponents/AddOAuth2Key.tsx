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
import { Alert, Box, Button, Grid, MenuItem, Skeleton, Stack } from "@wso2/oxygen-ui";
import { AlertTriangle, KeyRound } from "@wso2/oxygen-ui-icons-react";
import { generatePath, useLocation, useNavigate, useParams } from "react-router-dom";
import {
  extractServerErrorMessage,
  useCreateOAuth2Key,
  useListTokenIdps,
  useListTokenIdpTypes,
} from "@agent-management-platform/api-client";
import { useUnsavedChangesGuard } from "@agent-management-platform/shared-component";
import {
  FormGridSpacer,
  PageLayout,
  StateNotice,
  TextInput,
  returnToState,
  useReturnTo,
} from "@agent-management-platform/views";
import {
  absoluteRouteMap,
  type OAuth2Key,
  type TokenIdp,
  type TokenIdpType,
} from "@agent-management-platform/types";
import {
  initialKeyPropertyValues,
  isKeyPropertyRequired,
  keyPropertyErrors,
  oauth2KeyHandle,
  toKeyProperties,
  type KeyPropertyValues,
} from "../form/keyProperties";
import { CopyField } from "./CopyField";
import { KeyPropertyField } from "./KeyPropertyField";

const SHORT = { xs: 12, md: 6, xl: 4 } as const;
const LONG = { xs: 12, xl: 8 } as const;

/** The new key's credentials. The secret is in this response only. */
function CreatedKey({ created, onDone }: { created: OAuth2Key; onDone: () => void }) {
  return (
    <Stack spacing={3} sx={{ maxWidth: { xl: "66%" } }}>
      <Alert severity={created.clientSecret ? "warning" : "success"}>
        {created.clientSecret
          ? `${created.displayName} is registered. Copy the client secret now: it is shown only ` +
            "once and is not stored, and generating a token asks for it."
          : `${created.displayName} is recorded. Generate tokens with the client secret you ` +
            "have for it in the identity server."}
      </Alert>
      <Grid container spacing={2.5}>
        <Grid size={LONG}>
          <CopyField label="Client ID" value={created.clientId} />
        </Grid>
        <FormGridSpacer />
        {created.clientSecret && (
          <>
            <Grid size={LONG}>
              <CopyField label="Client secret" value={created.clientSecret} />
            </Grid>
            <FormGridSpacer />
          </>
        )}
        {created.tokenEndpoint && (
          <>
            <Grid size={LONG}>
              <CopyField label="Token endpoint" value={created.tokenEndpoint} />
            </Grid>
            <FormGridSpacer />
          </>
        )}
      </Grid>
      <Box>
        <Button variant="contained" onClick={onDone}>
          Done
        </Button>
      </Box>
    </Stack>
  );
}

function AddOAuth2KeyForm({
  orgName,
  idps,
  types,
  returnTo,
}: {
  orgName: string;
  idps: TokenIdp[];
  types: TokenIdpType[];
  returnTo: string;
}) {
  const navigate = useNavigate();
  const create = useCreateOAuth2Key();
  const propertiesOf = (idp: TokenIdp | undefined) =>
    types.find((t) => t.type === idp?.type)?.keyProperties ?? [];
  const [tokenIdpId, setTokenIdpId] = useState(idps[0].id);
  const [values, setValues] = useState<KeyPropertyValues>(() =>
    initialKeyPropertyValues(propertiesOf(idps[0])),
  );
  const [created, setCreated] = useState<OAuth2Key | null>(null);

  const idp = idps.find((i) => i.id === tokenIdpId) ?? idps[0];
  const properties = propertiesOf(idp);
  // A token IdP that registers no applications records a client made in the identity server.
  const provide = !idp.canGenerateKeys;
  const errors = useMemo(() => keyPropertyErrors(properties, values), [properties, values]);
  const isDirty =
    !created && JSON.stringify(values) !== JSON.stringify(initialKeyPropertyValues(properties));
  const { allowNavigation } = useUnsavedChangesGuard(isDirty);

  const chooseTokenIdp = (id: string) => {
    setTokenIdpId(id);
    setValues(initialKeyPropertyValues(propertiesOf(idps.find((i) => i.id === id))));
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (Object.keys(errors).length > 0) return;
    const keyProperties = toKeyProperties(properties, values);
    try {
      setCreated(
        await create.mutateAsync({
          params: { orgName },
          body: { id: oauth2KeyHandle(keyProperties), tokenIdpId, properties: keyProperties },
        }),
      );
    } catch {
      // Shown above the form.
    }
  };

  if (created) {
    return <CreatedKey created={created} onDone={() => navigate(returnTo)} />;
  }

  const saveError = create.error
    ? (extractServerErrorMessage(create.error) ?? "Failed to create the OAuth2 key.")
    : null;

  return (
    <Box component="form" onSubmit={handleSubmit} noValidate>
      <Stack spacing={3}>
        {saveError && <Alert severity="error">{saveError}</Alert>}
        <Grid container spacing={2.5}>
          <Grid size={SHORT}>
            <TextInput
              select
              id="oauth2-key-token-idp"
              label="Token IdP"
              size="small"
              value={tokenIdpId}
              onChange={(e) => chooseTokenIdp(e.target.value)}
              disabled={create.isPending}
            >
              {idps.map((i) => (
                <MenuItem key={i.id} value={i.id}>
                  {i.displayName}
                </MenuItem>
              ))}
            </TextInput>
          </Grid>
          <FormGridSpacer columns={8} />
          <Grid size={LONG}>
            <Alert severity="info">
              {provide
                ? `Create the application in ${idp.displayName} first, then enter its client ID ` +
                  "here. No secret is issued."
                : `${idp.displayName} registers an application for the client credentials grant ` +
                  "and issues its client secret, which is shown once."}
            </Alert>
          </Grid>
          <FormGridSpacer />
          {properties.map((p) => (
            <Grid
              key={`${idp.id}-${p.name}`}
              size={p.type === "string" || p.type === "select" ? SHORT : LONG}
            >
              <KeyPropertyField
                property={p}
                value={values[p.name]}
                required={isKeyPropertyRequired(p, values)}
                error={isDirty ? errors[p.name] : undefined}
                disabled={create.isPending}
                onChange={(v) => setValues((prev) => ({ ...prev, [p.name]: v }))}
              />
            </Grid>
          ))}
        </Grid>
        <Stack direction="row" spacing={1} justifyContent="flex-start">
          <Button
            variant="outlined"
            onClick={() => allowNavigation(() => navigate(returnTo))}
            disabled={create.isPending}
          >
            Cancel
          </Button>
          <Button
            type="submit"
            variant="contained"
            disabled={Object.keys(errors).length > 0 || create.isPending}
          >
            {create.isPending ? "Creating…" : provide ? "Add key" : "Generate key"}
          </Button>
        </Stack>
      </Stack>
    </Box>
  );
}

/** The page that generates an OAuth2 key (`credentials/oauth2-keys/add`). */
export function AddOAuth2Key() {
  const { orgId = "" } = useParams<{ orgId: string }>();
  const navigate = useNavigate();
  const listPath = generatePath(absoluteRouteMap.children.org.children.credentials.path, { orgId });
  const returnTo = useReturnTo(listPath);
  const location = useLocation();
  const idps = useListTokenIdps({ orgName: orgId });
  const types = useListTokenIdpTypes({ orgName: orgId });
  const enabled = (idps.data?.list ?? []).filter((i) => i.enabled);

  const body = () => {
    if (idps.isLoading || types.isLoading) {
      return (
        <Stack spacing={2.5} sx={{ maxWidth: { xl: "66%" } }}>
          <Skeleton variant="rounded" height={40} sx={{ maxWidth: { md: "50%" } }} />
          <Skeleton variant="rounded" height={56} />
          <Skeleton variant="rounded" height={40} sx={{ maxWidth: { md: "50%" } }} />
        </Stack>
      );
    }
    if (!idps.data || !types.data) {
      return (
        <StateNotice
          icon={AlertTriangle}
          tone="error"
          title="Couldn't load the token IdPs"
          description={
            extractServerErrorMessage(idps.error ?? types.error) ??
            "An OAuth2 key is created on one of the organization's token IdPs."
          }
          actions={
            <Button
              variant="contained"
              onClick={() => void Promise.all([idps.refetch(), types.refetch()])}
            >
              Try again
            </Button>
          }
        />
      );
    }
    if (enabled.length === 0) {
      return (
        <StateNotice
          icon={KeyRound}
          title="No token IdP to create the key on"
          description="An OAuth2 key is created on an enabled token IdP. Add one, or enable an existing one."
          actions={
            <Button
              variant="contained"
              onClick={() =>
                navigate(
                  generatePath(absoluteRouteMap.children.org.children.tokenIdps.path, { orgId }),
                  { state: returnToState(location) },
                )
              }
            >
              Go to token IdPs
            </Button>
          }
        />
      );
    }
    return (
      <AddOAuth2KeyForm
        orgName={orgId}
        idps={enabled}
        types={types.data.list}
        returnTo={returnTo}
      />
    );
  };

  return (
    <PageLayout
      title="Generate OAuth2 key"
      description="An OAuth2 client on one of your token IdPs, for the client credentials grant."
      disableIcon
      backHref={returnTo}
      backLabel="Back to credentials"
    >
      {body()}
    </PageLayout>
  );
}
