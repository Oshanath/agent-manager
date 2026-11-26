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

import { describe, expect, it } from "vitest";
import type { TokenIdpKeyProperty } from "@agent-management-platform/types";
import {
  initialKeyPropertyValues,
  isKeyPropertyRequired,
  keyPropertyErrors,
  oauth2KeyHandle,
  toKeyProperties,
} from "./keyProperties";

const PROPERTIES: TokenIdpKeyProperty[] = [
  { name: "client_name", label: "Application name", type: "string", required: true },
  {
    name: "token_endpoint_auth_method",
    label: "Client authentication method",
    type: "select",
    required: false,
    options: [
      { value: "client_secret_basic", label: "Basic" },
      { value: "private_key_jwt", label: "Private key" },
    ],
  },
  {
    name: "jwks_uri",
    label: "JWKS URL",
    type: "uri",
    required: false,
    requiredWhen: { property: "token_endpoint_auth_method", anyOf: ["private_key_jwt"] },
  },
  { name: "scope", label: "Scopes", type: "string_list", required: false },
  {
    name: "ext_application_token_lifetime",
    label: "Token lifetime",
    type: "number",
    required: false,
  },
  { name: "ext_public_client", label: "Public client", type: "boolean", required: false },
];

describe("OAuth2 key properties", () => {
  it("starts every property empty", () => {
    expect(initialKeyPropertyValues(PROPERTIES)).toEqual({
      client_name: "",
      token_endpoint_auth_method: "",
      jwks_uri: "",
      scope: [],
      ext_application_token_lifetime: "",
      ext_public_client: false,
    });
  });

  it("asks for required properties, and for conditional ones only when their condition holds", () => {
    const values = initialKeyPropertyValues(PROPERTIES);
    expect(Object.keys(keyPropertyErrors(PROPERTIES, values))).toEqual(["client_name"]);

    values.client_name = "Orders";
    values.token_endpoint_auth_method = "private_key_jwt";
    expect(isKeyPropertyRequired(PROPERTIES[2], values)).toBe(true);
    expect(keyPropertyErrors(PROPERTIES, values)).toEqual({ jwks_uri: "JWKS URL is required" });

    values.token_endpoint_auth_method = "client_secret_basic";
    expect(keyPropertyErrors(PROPERTIES, values)).toEqual({});
  });

  it("checks numbers and URLs", () => {
    const values = { ...initialKeyPropertyValues(PROPERTIES), client_name: "Orders" };
    expect(
      keyPropertyErrors(PROPERTIES, {
        ...values,
        ext_application_token_lifetime: "soon",
        jwks_uri: "nope",
      }),
    ).toEqual({
      ext_application_token_lifetime: "Token lifetime must be a number",
      jwks_uri: "JWKS URL must be a URL",
    });
  });

  it("sends trimmed values and leaves empty ones out", () => {
    expect(
      toKeyProperties(PROPERTIES, {
        ...initialKeyPropertyValues(PROPERTIES),
        client_name: "  Orders ",
        scope: ["orders:read", " "],
        ext_application_token_lifetime: "3600",
        ext_public_client: true,
      }),
    ).toEqual({
      client_name: "Orders",
      scope: ["orders:read"],
      ext_application_token_lifetime: 3600,
      ext_public_client: true,
    });
  });
});

describe("oauth2KeyHandle", () => {
  it("names the key after its client, or its client ID when recorded", () => {
    expect(oauth2KeyHandle({ client_name: "Orders Service" })).toBe("orders-service");
    expect(oauth2KeyHandle({ client_id: "abc_123" })).toBe("abc123");
    expect(oauth2KeyHandle({})).toMatch(/^oauth2-key-[a-z0-9]+$/);
  });
});
