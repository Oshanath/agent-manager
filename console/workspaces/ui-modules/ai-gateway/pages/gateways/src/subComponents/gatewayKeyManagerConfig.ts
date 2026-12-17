/**
 * Copyright (c) 2026, Choreo Labs LLC. (https://choreolabs.com).
 *
 * Choreo Labs LLC licenses this file to you under the Apache License,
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

export interface KeyManagerInputs {
  name: string;
  issuer: string;
  jwksUri: string;
  skipTlsVerify: boolean;
}

// Characters a TOML basic string can't hold as they are: the backslash, the quote and the
// control characters other than tab.
// eslint-disable-next-line no-control-regex
const TOML_ESCAPED = /[\\"\u0000-\u0008\u000a-\u001f\u007f]/g;
const TOML_SHORT_ESCAPES: Record<string, string> = {
  "\\": "\\\\",
  '"': '\\"',
  "\b": "\\b",
  "\n": "\\n",
  "\f": "\\f",
  "\r": "\\r",
};

const unicodeEscape = (c: string) => `\\u${c.charCodeAt(0).toString(16).padStart(4, "0")}`;

/**
 * TOML basic string, escaped so an entered value cannot break the document. For a template,
 * every "{" is escaped too, so the renderer can't read part of a value as a {{NAME}} tag.
 */
function tomlString(value: string, forTemplate: boolean): string {
  let escaped = value.replace(TOML_ESCAPED, (c) => TOML_SHORT_ESCAPES[c] ?? unicodeEscape(c));
  if (forTemplate) escaped = escaped.replace(/\{/g, unicodeEscape);
  return `"${escaped}"`;
}

/**
 * The key manager entry a self-hosted gateway needs in its config.toml to accept tokens
 * from an identity provider. The gateway reads it at start, so the gateway is restarted
 * after adding or removing it. forTemplate gives the entry for the Docker bundle's
 * config.toml.tmpl, which the gateway-config service renders into config.toml.
 */
export function buildKeyManagerConfig(i: KeyManagerInputs, forTemplate = false): string {
  const str = (v: string) => tomlString(v, forTemplate);
  return [
    "[[policy_configurations.jwtauth_v1.keymanagers]]",
    `name = ${str(i.name || "<identity-provider-name>")}`,
    `issuer = ${str(i.issuer || "<issuer>")}`,
    "[policy_configurations.jwtauth_v1.keymanagers.jwks.remote]",
    `uri = ${str(i.jwksUri || "<jwks-uri>")}`,
    `skipTlsVerify = ${i.skipTlsVerify ? "true" : "false"}`,
  ].join("\n");
}

/** The Helm values file the setup steps' release takes the entry from. */
export const KEY_MANAGER_VALUES_FILE = "identity-providers.yaml";

// Characters JSON leaves as they are that a YAML double-quoted scalar can't hold as they are:
// DEL and the C1 controls are refused, and NEL and the line and paragraph separators are
// read as line breaks.
const YAML_ESCAPED = /[\u007f-\u009f\u2028\u2029\ufffe\uffff]/g;

/** YAML double-quoted scalar: a JSON string with the characters above escaped as \uXXXX. */
function yamlString(value: string): string {
  return JSON.stringify(value).replace(YAML_ESCAPED, unicodeEscape);
}

/**
 * The same entry as Helm values for the product chart, whose gateway puts it after Agent
 * Manager's own key managers.
 */
export function buildKeyManagerValues(i: KeyManagerInputs): string {
  return [
    "gateway:",
    "  config:",
    "    policy_configurations:",
    "      jwtauth_v1:",
    "        keymanagers:",
    `          - name: ${yamlString(i.name || "<identity-provider-name>")}`,
    `            issuer: ${yamlString(i.issuer || "<issuer>")}`,
    "            jwks:",
    "              remote:",
    `                uri: ${yamlString(i.jwksUri || "<jwks-uri>")}`,
    `                skipTlsVerify: ${i.skipTlsVerify ? "true" : "false"}`,
  ].join("\n");
}

/** Applies the values file to the release the setup steps installed; the pods roll on it. */
export function helmUpgradeCommand(opts: {
  release: string;
  chartRef: string;
  version: string;
  namespace: string;
}): string {
  return [
    `helm upgrade ${opts.release} ${opts.chartRef} --version ${opts.version} -n ${opts.namespace} \\`,
    `  --reuse-values -f ${KEY_MANAGER_VALUES_FILE}`,
  ].join("\n");
}
