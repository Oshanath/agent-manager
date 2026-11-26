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

import { deriveResourceName } from "@agent-management-platform/shared-component";
import type { TokenIdpKeyProperty } from "@agent-management-platform/types";

// The OAuth2 key form is built from the properties the token IdP's driver declares
// (`keyProperties` on /token-idps/types), so it needs no code per identity server.

export type KeyPropertyValue = string | string[] | boolean;
export type KeyPropertyValues = Record<string, KeyPropertyValue>;

const isList = (p: TokenIdpKeyProperty) => p.type === "string_list" || p.type === "multiselect";

/** An empty value for each property. */
export function initialKeyPropertyValues(properties: TokenIdpKeyProperty[]): KeyPropertyValues {
  return Object.fromEntries(
    properties.map((p) => [p.name, isList(p) ? [] : p.type === "boolean" ? false : ""]),
  );
}

function isEmpty(value: KeyPropertyValue | undefined): boolean {
  if (Array.isArray(value)) return value.length === 0;
  return typeof value === "string" ? value.trim() === "" : value === undefined;
}

/** Whether the property is required with these values, including through `requiredWhen`. */
export function isKeyPropertyRequired(p: TokenIdpKeyProperty, values: KeyPropertyValues): boolean {
  if (p.required) return true;
  if (!p.requiredWhen) return false;
  const held = values[p.requiredWhen.property];
  const heldValues = Array.isArray(held) ? held : [String(held ?? "")];
  return p.requiredWhen.anyOf.some((v) => heldValues.includes(v));
}

/** An error per property that is invalid; empty when the form can be submitted. */
export function keyPropertyErrors(
  properties: TokenIdpKeyProperty[],
  values: KeyPropertyValues,
): Record<string, string> {
  const errors: Record<string, string> = {};
  for (const p of properties) {
    const value = values[p.name];
    if (isEmpty(value)) {
      if (isKeyPropertyRequired(p, values)) errors[p.name] = `${p.label} is required`;
      continue;
    }
    if (p.type === "number" && !Number.isFinite(Number(value))) {
      errors[p.name] = `${p.label} must be a number`;
    } else if (p.type === "uri" && !URL.canParse(String(value).trim())) {
      errors[p.name] = `${p.label} must be a URL`;
    }
  }
  return errors;
}

/** The request's `properties`: trimmed, empties left out, numbers as numbers. */
export function toKeyProperties(
  properties: TokenIdpKeyProperty[],
  values: KeyPropertyValues,
): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const p of properties) {
    const value = values[p.name];
    if (isEmpty(value) || value === false) continue;
    if (Array.isArray(value)) out[p.name] = value.map((v) => v.trim()).filter(Boolean);
    else if (typeof value === "string") {
      out[p.name] = p.type === "number" ? Number(value) : value.trim();
    } else out[p.name] = value;
  }
  return out;
}

/** The longest handle (metadata.name) the service accepts. */
const HANDLE_MAX_LENGTH = 255;

/**
 * The handle (metadata.name) a new key gets: from its RFC 7591 client_name, or for a client
 * created in the identity server, its client_id. With neither, a generated one, so two such keys
 * do not collide.
 */
export function oauth2KeyHandle(properties: Record<string, unknown>): string {
  const from = [properties.client_name, properties.client_id].find(
    (v): v is string => typeof v === "string" && v.trim() !== "",
  );
  return (
    deriveResourceName(from ?? "", HANDLE_MAX_LENGTH) ||
    `oauth2-key-${Math.random().toString(36).slice(2, 10)}`
  );
}
