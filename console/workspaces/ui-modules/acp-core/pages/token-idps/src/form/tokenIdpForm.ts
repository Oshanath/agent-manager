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

import { z } from "zod";
import {
  deriveResourceName,
  validateEndpointUrl,
} from "@agent-management-platform/shared-component";
import {
  INPUT_LIMITS,
  TOKEN_IDP_PROVISION_TYPE,
  type TokenIdp,
  type TokenIdpAuthMethod,
  type TokenIdpKeyCreation,
  type TokenIdpCreateRequest,
  type TokenIdpDiscoveryResponse,
  type TokenIdpProvisioning,
  type TokenIdpProvisioningAuthRequest,
  type TokenIdpProvisioningRequest,
  type TokenIdpType,
  type TokenIdpUpdateRequest,
} from "@agent-management-platform/types";

/** The service's limits (TokenIdpCreateRequest and its provisioning schemas). */
export const TOKEN_IDP_LIMITS = {
  displayName: INPUT_LIMITS.SHORT_TEXT,
  url: INPUT_LIMITS.URL,
  clientId: INPUT_LIMITS.SHORT_TEXT,
  username: INPUT_LIMITS.SHORT_TEXT,
  headerName: INPUT_LIMITS.SHORT_TEXT,
  scheme: 64,
  secret: INPUT_LIMITS.SECRET,
} as const;

/**
 * `register`: the platform registers OAuth2 applications on the identity server (sends
 * `provisioning`). `provide`: they are created in the identity server and only their
 * client IDs are recorded (sends none, stored as type `provision`).
 */
export type TokenIdpMode = TokenIdpKeyCreation;

/** What a fresh form starts on, when this build ships it. */
export const DEFAULT_TOKEN_IDP_TYPE = "thunderid";

const formShape = z.object({
  displayName: z.string(),
  mode: z.enum(["register", "provide"]),
  type: z.string(),
  tokenEndpoint: z.string(),
  registrationEndpoint: z.string(),
  authMethod: z.enum(["client_credentials", "basic", "api_key"]),
  clientId: z.string(),
  clientSecret: z.string(),
  scopes: z.array(z.string()),
  resource: z.string(),
  username: z.string(),
  password: z.string(),
  headerName: z.string(),
  scheme: z.string(),
  apiKey: z.string(),
});

export type TokenIdpFormValues = z.infer<typeof formShape>;
export type TokenIdpFormErrors = Partial<Record<keyof TokenIdpFormValues, string>>;

/** The drivers the Type field offers: those that register applications, Custom last. */
export function registeringTypes(types: TokenIdpType[]): TokenIdpType[] {
  return types
    .filter((t) => t.keyCreation === "register")
    .sort((a, b) => Number(a.type === "custom") - Number(b.type === "custom"));
}

/** ThunderID when this build ships it, else the first registering driver. */
export function defaultType(types: TokenIdpType[]): string {
  const offered = registeringTypes(types);
  return (offered.find((t) => t.type === DEFAULT_TOKEN_IDP_TYPE) ?? offered[0])?.type ?? "";
}

/** The list's Type column: the driver's label, or "Provision". */
export function typeLabel(type: string, types: TokenIdpType[] | undefined): string {
  if (type === TOKEN_IDP_PROVISION_TYPE) return "Provision";
  return types?.find((t) => t.type === type)?.label ?? type;
}

/** A token IdP that cannot generate keys has its applications made in the identity server. */
export const modeOf = (idp: TokenIdp): TokenIdpMode =>
  idp.canGenerateKeys ? "register" : "provide";

export function initialValues(types: TokenIdpType[], stored?: TokenIdp): TokenIdpFormValues {
  const p = stored?.provisioning;
  return {
    displayName: stored?.displayName ?? "",
    mode: stored ? modeOf(stored) : "register",
    type: p?.type ?? (stored ? "" : defaultType(types)),
    tokenEndpoint: stored?.tokenEndpoint ?? "",
    registrationEndpoint: p?.registrationEndpoint ?? "",
    authMethod: p?.authMethod ?? "client_credentials",
    clientId: p?.clientId ?? "",
    scopes: p?.scopes ?? [],
    resource: p?.resource ?? "",
    username: p?.username ?? "",
    headerName: p?.headerName ?? "",
    scheme: p?.scheme ?? "",
    // Secrets are write-only: never filled from the stored token IdP.
    clientSecret: "",
    password: "",
    apiKey: "",
  };
}

/** The form field holding each authentication method's secret. */
export const SECRET_FIELD: Record<TokenIdpAuthMethod, "clientSecret" | "password" | "apiKey"> = {
  client_credentials: "clientSecret",
  basic: "password",
  api_key: "apiKey",
};

/**
 * Whether a blank secret keeps a stored one: only while the authentication method is
 * the one it was stored with.
 */
export function isSecretHeld(
  stored: TokenIdpProvisioning | undefined,
  method: TokenIdpAuthMethod,
): boolean {
  if (!stored || stored.authMethod !== method) return false;
  switch (method) {
    case "client_credentials":
      return stored.hasClientSecret;
    case "basic":
      return stored.hasPassword;
    case "api_key":
      return stored.hasApiKey;
  }
}

/**
 * Field errors for the values. `stored` is the provisioning of the token IdP being
 * edited, whose secrets may be left blank.
 */
export function validateTokenIdpForm(
  values: TokenIdpFormValues,
  stored?: TokenIdpProvisioning,
): TokenIdpFormErrors {
  const errors: TokenIdpFormErrors = {};
  const required = (field: keyof TokenIdpFormValues, label: string) => {
    const value = values[field];
    if (typeof value === "string" && !value.trim()) errors[field] = `${label} is required`;
  };
  const url = (field: keyof TokenIdpFormValues, label: string) => {
    const error = validateEndpointUrl(values[field] as string, {
      requiredMessage: `${label} is required`,
    });
    if (error) errors[field] = error;
  };

  required("displayName", "Name");
  url("tokenEndpoint", "Token endpoint");
  if (values.mode === "provide") return errors;

  if (!values.type) errors.type = "Choose a type";
  url("registrationEndpoint", "Registration endpoint");
  const secretHeld = isSecretHeld(stored, values.authMethod);
  switch (values.authMethod) {
    case "client_credentials":
      required("clientId", "Client ID");
      if (!secretHeld) required("clientSecret", "Client secret");
      break;
    case "basic":
      required("username", "Username");
      if (!secretHeld) required("password", "Password");
      break;
    case "api_key":
      if (!secretHeld) required("apiKey", "API key");
      break;
  }
  return errors;
}

/** The form's schema for `useFormValidation`; every rule is in `validateTokenIdpForm`. */
export const tokenIdpFormSchema = (stored?: TokenIdpProvisioning) =>
  formShape.superRefine((values, ctx) => {
    for (const [field, message] of Object.entries(validateTokenIdpForm(values, stored))) {
      ctx.addIssue({ code: "custom", path: [field], message });
    }
  });

const optional = (value: string) => value.trim() || undefined;

/** Only the selected method's fields; a blank secret is left out so the stored one is kept. */
function toAuthRequest(values: TokenIdpFormValues): TokenIdpProvisioningAuthRequest {
  const auth: TokenIdpProvisioningAuthRequest = { method: values.authMethod };
  switch (values.authMethod) {
    case "client_credentials":
      auth.clientId = values.clientId.trim();
      auth.clientSecret = optional(values.clientSecret);
      if (values.scopes.length) auth.scopes = values.scopes;
      auth.resource = optional(values.resource);
      break;
    case "basic":
      auth.username = values.username.trim();
      auth.password = optional(values.password);
      break;
    case "api_key":
      auth.headerName = optional(values.headerName);
      auth.scheme = optional(values.scheme);
      auth.apiKey = optional(values.apiKey);
      break;
  }
  return auth;
}

function toProvisioningRequest(values: TokenIdpFormValues): TokenIdpProvisioningRequest {
  return {
    type: values.type,
    registrationEndpoint: values.registrationEndpoint.trim(),
    auth: toAuthRequest(values),
  };
}

/**
 * The handle (metadata.name) a new token IdP gets from its name; a generated one when the name
 * has no letters or digits, so two such token IdPs do not collide.
 */
export const tokenIdpHandle = (displayName: string): string =>
  deriveResourceName(displayName, TOKEN_IDP_LIMITS.displayName) ||
  `token-idp-${Math.random().toString(36).slice(2, 10)}`;

export function toCreateRequest(values: TokenIdpFormValues): TokenIdpCreateRequest {
  return {
    id: tokenIdpHandle(values.displayName),
    displayName: values.displayName.trim(),
    tokenEndpoint: values.tokenEndpoint.trim(),
    provisioning: values.mode === "register" ? toProvisioningRequest(values) : undefined,
  };
}

/**
 * The edit form's update. `enabled` is left out (the list's switch owns it), and
 * `provisioning` is sent only for a token IdP that has it.
 */
export function toUpdateRequest(
  values: TokenIdpFormValues,
  stored: TokenIdp,
): TokenIdpUpdateRequest {
  return {
    displayName: values.displayName.trim(),
    tokenEndpoint: values.tokenEndpoint.trim(),
    provisioning: modeOf(stored) === "register" ? toProvisioningRequest(values) : undefined,
  };
}

const DISCOVERED_FIELDS = [
  { field: "tokenEndpoint", label: "token", registerOnly: false },
  { field: "registrationEndpoint", label: "registration", registerOnly: true },
] as const;

export type DiscoveredEndpoints = Partial<
  Pick<TokenIdpFormValues, "tokenEndpoint" | "registrationEndpoint">
>;

/**
 * The endpoints a discovery document declared, as a patch for the form: one it leaves
 * out keeps what was typed. `filled` names those the form shows in `mode`.
 */
export function discoveredEndpoints(
  found: TokenIdpDiscoveryResponse,
  mode: TokenIdpMode,
): { patch: DiscoveredEndpoints; filled: string[] } {
  const patch: DiscoveredEndpoints = {};
  const filled: string[] = [];
  for (const { field, label, registerOnly } of DISCOVERED_FIELDS) {
    const value = found[field]?.trim();
    if (!value) continue;
    patch[field] = value;
    if (!registerOnly || mode === "register") filled.push(label);
  }
  return { patch, filled };
}

/** "token", "token and registration", "a, b and c". */
export function joinWords(words: string[]): string {
  if (words.length < 2) return words.join("");
  return `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`;
}
