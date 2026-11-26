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

import { describe, expect, it } from "vitest";
import type { TokenIdp, TokenIdpType } from "@agent-management-platform/types";
import {
  defaultType,
  discoveredEndpoints,
  initialValues,
  isSecretHeld,
  joinWords,
  registeringTypes,
  toCreateRequest,
  tokenIdpHandle,
  tokenIdpFormSchema,
  toUpdateRequest,
  typeLabel,
  validateTokenIdpForm,
  type TokenIdpFormValues,
} from "./tokenIdpForm";

const TYPES: TokenIdpType[] = [
  { type: "custom", label: "Custom", keyCreation: "register", keyProperties: [] },
  { type: "provision", label: "Provision", keyCreation: "provide", keyProperties: [] },
  { type: "thunderid", label: "ThunderID", keyCreation: "register", keyProperties: [] },
  { type: "asgardeo", label: "Asgardeo", keyCreation: "register", keyProperties: [] },
];

const registerIdp: TokenIdp = {
  id: "asgardeo-prod",
  displayName: "Asgardeo",
  enabled: false,
  tokenEndpoint: "https://idp.example.com/oauth2/token",
  type: "asgardeo",
  canGenerateKeys: true,
  provisioning: {
    type: "asgardeo",
    registrationEndpoint: "https://idp.example.com/dcr/register",
    authMethod: "client_credentials",
    clientId: "provisioner",
    scopes: ["internal_dcr_create"],
    hasClientSecret: true,
    hasPassword: false,
    hasApiKey: false,
  },
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
};

const provisionIdp: TokenIdp = {
  id: "manual",
  displayName: "Manual",
  enabled: true,
  tokenEndpoint: "https://idp.example.com/oauth2/token",
  type: "provision",
  canGenerateKeys: false,
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
};

/** A filled-in add form in register mode. */
const newForm = (patch: Partial<TokenIdpFormValues> = {}): TokenIdpFormValues => ({
  ...initialValues(TYPES),
  displayName: " Corporate ",
  tokenEndpoint: " https://idp.example.com/oauth2/token ",
  registrationEndpoint: "https://idp.example.com/dcr/register",
  clientId: "provisioner",
  clientSecret: "s3cret",
  ...patch,
});

describe("types", () => {
  it("offers only registering drivers, Custom last, defaulting to ThunderID", () => {
    expect(registeringTypes(TYPES).map((t) => t.type)).toEqual(["thunderid", "asgardeo", "custom"]);
    expect(defaultType(TYPES)).toBe("thunderid");
    expect(defaultType(TYPES.filter((t) => t.type !== "thunderid"))).toBe("asgardeo");
    expect(defaultType([])).toBe("");
  });

  it("labels a driver by its registry label and provision as Provision", () => {
    expect(typeLabel("asgardeo", TYPES)).toBe("Asgardeo");
    expect(typeLabel("provision", undefined)).toBe("Provision");
    expect(typeLabel("unknown", TYPES)).toBe("unknown");
  });
});

describe("initialValues", () => {
  it("starts a new form on register mode and ThunderID", () => {
    const values = initialValues(TYPES);
    expect(values).toMatchObject({ mode: "register", type: "thunderid" });
  });

  it("fills an edit form from the stored token IdP but never its secrets", () => {
    const values = initialValues(TYPES, registerIdp);
    expect(values).toMatchObject({
      displayName: "Asgardeo",
      mode: "register",
      type: "asgardeo",
      authMethod: "client_credentials",
      clientId: "provisioner",
      scopes: ["internal_dcr_create"],
    });
    expect([values.clientSecret, values.password, values.apiKey]).toEqual(["", "", ""]);
    expect(initialValues(TYPES, provisionIdp).mode).toBe("provide");
  });
});

describe("toCreateRequest", () => {
  it("sends provisioning when the platform registers applications", () => {
    const body = toCreateRequest(
      newForm({ scopes: ["a", "b"], resource: "https://idp.example.com/api" }),
    );
    expect(body).toEqual({
      id: "corporate",
      displayName: "Corporate",
      tokenEndpoint: "https://idp.example.com/oauth2/token",
      provisioning: {
        type: "thunderid",
        registrationEndpoint: "https://idp.example.com/dcr/register",
        auth: {
          method: "client_credentials",
          clientId: "provisioner",
          clientSecret: "s3cret",
          scopes: ["a", "b"],
          resource: "https://idp.example.com/api",
        },
      },
    });
    expect(body).not.toHaveProperty("enabled");
  });

  it("sends no provisioning when applications are managed in the identity server", () => {
    const body = toCreateRequest(newForm({ mode: "provide" }));
    expect(body).toEqual({
      id: "corporate",
      displayName: "Corporate",
      tokenEndpoint: "https://idp.example.com/oauth2/token",
    });
  });

  it("sends only the selected authentication method's fields", () => {
    const basic = toCreateRequest(
      newForm({ authMethod: "basic", username: " admin ", password: "pw", apiKey: "stray" }),
    );
    expect(basic.provisioning?.auth).toEqual({ method: "basic", username: "admin", password: "pw" });

    const apiKey = toCreateRequest(newForm({ authMethod: "api_key", apiKey: "k", scheme: "Bearer" }));
    expect(apiKey.provisioning?.auth).toEqual({ method: "api_key", scheme: "Bearer", apiKey: "k" });
  });
});

describe("tokenIdpHandle", () => {
  it("derives the handle from the name", () => {
    expect(tokenIdpHandle("  Asgardeo (EU) prod ")).toBe("asgardeo-eu-prod");
    expect(tokenIdpHandle("!!!")).toMatch(/^token-idp-[a-z0-9]+$/);
  });
});

describe("toUpdateRequest", () => {
  it("leaves out a blank secret and enabled", () => {
    const values = { ...initialValues(TYPES, registerIdp), displayName: "Asgardeo EU" };
    const body = toUpdateRequest(values, registerIdp);
    expect(body).toEqual({
      displayName: "Asgardeo EU",
      tokenEndpoint: "https://idp.example.com/oauth2/token",
      provisioning: {
        type: "asgardeo",
        registrationEndpoint: "https://idp.example.com/dcr/register",
        auth: {
          method: "client_credentials",
          clientId: "provisioner",
          scopes: ["internal_dcr_create"],
        },
      },
    });
  });

  it("sends a newly typed secret", () => {
    const values = { ...initialValues(TYPES, registerIdp), clientSecret: "rotated" };
    expect(toUpdateRequest(values, registerIdp).provisioning?.auth.clientSecret).toBe("rotated");
  });

  it("never sends provisioning for a token IdP created without it", () => {
    const values = { ...initialValues(TYPES, provisionIdp), registrationEndpoint: "https://x" };
    expect(toUpdateRequest(values, provisionIdp)).toEqual({
      displayName: "Manual",
      tokenEndpoint: "https://idp.example.com/oauth2/token",
    });
  });
});

describe("validation", () => {
  it("needs a name and an http(s) token endpoint", () => {
    const errors = validateTokenIdpForm({
      ...newForm({ mode: "provide" }),
      displayName: " ",
      tokenEndpoint: "ftp://idp.example.com",
    });
    expect(errors).toEqual({
      displayName: "Name is required",
      tokenEndpoint: "URL must use http or https",
    });
  });

  it("checks registration fields only in register mode", () => {
    const blank = { ...newForm(), registrationEndpoint: "", clientId: "", clientSecret: "" };
    expect(validateTokenIdpForm({ ...blank, mode: "provide" })).toEqual({});
    expect(Object.keys(validateTokenIdpForm(blank)).sort()).toEqual([
      "clientId",
      "clientSecret",
      "registrationEndpoint",
    ]);
  });

  it("needs each method's own credential", () => {
    expect(validateTokenIdpForm(newForm({ authMethod: "basic" }))).toEqual({
      username: "Username is required",
      password: "Password is required",
    });
    expect(validateTokenIdpForm(newForm({ authMethod: "api_key" }))).toEqual({
      apiKey: "API key is required",
    });
  });

  it("lets a stored secret be left blank only while the method is unchanged", () => {
    const stored = registerIdp.provisioning;
    const values = initialValues(TYPES, registerIdp);
    expect(isSecretHeld(stored, "client_credentials")).toBe(true);
    expect(validateTokenIdpForm(values, stored)).toEqual({});

    const switched = { ...values, authMethod: "basic" as const, username: "admin" };
    expect(isSecretHeld(stored, "basic")).toBe(false);
    expect(validateTokenIdpForm(switched, stored)).toEqual({ password: "Password is required" });
  });

  it("reports the same errors through the zod schema, by field", () => {
    const result = tokenIdpFormSchema().safeParse(newForm({ clientId: "" }));
    expect(result.success).toBe(false);
    expect(result.error?.issues.map((i) => [i.path[0], i.message])).toEqual([
      ["clientId", "Client ID is required"],
    ]);
  });
});

describe("discovery", () => {
  it("fills only the endpoints the document declared", () => {
    const { patch, filled } = discoveredEndpoints(
      { tokenEndpoint: "https://idp/token", registrationEndpoint: "https://idp/register" },
      "register",
    );
    expect(patch).toEqual({
      tokenEndpoint: "https://idp/token",
      registrationEndpoint: "https://idp/register",
    });
    expect(joinWords(filled)).toBe("token and registration");
  });

  it("names only the endpoints the form shows", () => {
    const found = { tokenEndpoint: "https://idp/token", registrationEndpoint: "https://idp/register" };
    expect(discoveredEndpoints(found, "register").filled).toEqual(["token", "registration"]);
    expect(discoveredEndpoints(found, "provide").filled).toEqual(["token"]);
    expect(discoveredEndpoints({ registrationEndpoint: "https://idp/register" }, "provide").filled)
      .toEqual([]);
  });
});

