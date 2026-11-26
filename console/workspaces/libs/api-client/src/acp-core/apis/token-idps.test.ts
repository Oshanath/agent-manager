/**
 * Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
 *
 * WSO2 LLC. licenses this file to you under the Apache License,
 * Version 2.0 (the "License"); you may not use this file except
 * in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

import { beforeEach, describe, expect, it, vi } from "vitest";
import { httpDELETE, httpGET, httpPOST, httpPUT } from "../../shared/utils";
import {
  createTokenIdp,
  deleteTokenIdp,
  discoverTokenIdpEndpoints,
  getTokenIdp,
  listTokenIdps,
  listTokenIdpTypes,
  tokenIdpFromDocument,
  updateTokenIdp,
} from "./token-idps";

vi.mock("../../shared/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../../shared/utils")>()),
  httpGET: vi.fn(),
  httpPOST: vi.fn(),
  httpPUT: vi.fn(),
  httpDELETE: vi.fn(),
}));

// The organization comes from the token, so it is not in the path.
const BASE = "/api/v1/token-idps";
const API_VERSION = "ai-control-plane.choreolabs.com/v1";
const getToken = async () => "jwt";

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const noContent = () => new Response(null, { status: 204 });

beforeEach(() => {
  vi.mocked(httpGET).mockReset().mockImplementation(async () => json({ count: 0, list: [] }));
  vi.mocked(httpPOST).mockReset().mockImplementation(async () => json({}, 201));
  vi.mocked(httpPUT).mockReset().mockImplementation(async () => json({}));
  vi.mocked(httpDELETE).mockReset().mockImplementation(async () => noContent());
});

describe("token IdP API", () => {
  it("lists token IdPs and their types", async () => {
    await listTokenIdps({ orgName: "acme" }, getToken);
    await listTokenIdpTypes({ orgName: "acme" }, getToken);
    expect(httpGET).toHaveBeenNthCalledWith(1, BASE, { token: "jwt" });
    expect(httpGET).toHaveBeenNthCalledWith(2, `${BASE}/types`, { token: "jwt" });
  });

  it("encodes the token IdP id in its path", async () => {
    await getTokenIdp({ orgName: "acme", tokenIdpId: "a b" }, getToken);
    expect(httpGET).toHaveBeenCalledWith(`${BASE}/a%20b`, { token: "jwt" });
  });

  it("creates and updates with TokenIdp documents named by the handle", async () => {
    const spec = { displayName: "Asgardeo", tokenEndpoint: "https://idp.example.com/token" };
    await createTokenIdp({ orgName: "acme" }, { id: "asgardeo", ...spec }, getToken);
    expect(httpPOST).toHaveBeenCalledWith(
      BASE,
      { apiVersion: API_VERSION, kind: "TokenIdp", metadata: { name: "asgardeo" }, spec },
      { token: "jwt" },
    );

    await updateTokenIdp({ orgName: "acme", tokenIdpId: "idp1" }, { ...spec, enabled: false }, getToken);
    expect(httpPUT).toHaveBeenCalledWith(
      `${BASE}/idp1`,
      {
        apiVersion: API_VERSION,
        kind: "TokenIdp",
        metadata: { name: "idp1" },
        spec: { ...spec, enabled: false },
      },
      { token: "jwt" },
    );
  });

  it("flattens a document, reporting the stored secret under its method", () => {
    const idp = tokenIdpFromDocument({
      apiVersion: API_VERSION,
      kind: "TokenIdp",
      metadata: { name: "prod", creationTimestamp: "2026-01-01T00:00:00Z" },
      spec: {
        displayName: "Prod",
        enabled: false,
        tokenEndpoint: "https://idp.example.com/token",
        provisioning: {
          type: "thunderid",
          registrationEndpoint: "https://idp.example.com/register",
          auth: { method: "basic", username: "admin" },
        },
      },
      status: { type: "thunderid", canGenerateKeys: true, credentialStored: true },
    });
    expect(idp).toMatchObject({ id: "prod", displayName: "Prod", enabled: false, type: "thunderid" });
    expect(idp.provisioning).toMatchObject({
      authMethod: "basic",
      username: "admin",
      hasPassword: true,
      hasClientSecret: false,
      hasApiKey: false,
    });
  });

  it("deletes without reading a body from the 204", async () => {
    await expect(
      deleteTokenIdp({ orgName: "acme", tokenIdpId: "idp1" }, getToken),
    ).resolves.toBeUndefined();
    expect(httpDELETE).toHaveBeenCalledWith(`${BASE}/idp1`, { token: "jwt" });
  });

  it("posts the discovery URL", async () => {
    const url = "https://idp.example.com/.well-known/openid-configuration";
    await discoverTokenIdpEndpoints({ orgName: "acme" }, { url }, getToken);
    expect(httpPOST).toHaveBeenCalledWith(`${BASE}/discovery`, { url }, { token: "jwt" });
  });

  it("refuses a missing id before calling the API", async () => {
    await expect(
      getTokenIdp({ orgName: "acme", tokenIdpId: undefined }, getToken),
    ).rejects.toThrow();
    expect(httpGET).not.toHaveBeenCalled();
  });
});
