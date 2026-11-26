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
import { httpDELETE, httpGET, httpPOST } from "../../shared/utils";
import {
  createOAuth2Key,
  deleteOAuth2Key,
  generateOAuth2KeyToken,
  getOAuth2Key,
  listOAuth2Keys,
  oauth2KeyFromDocument,
} from "./oauth2-keys";

vi.mock("../../shared/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../../shared/utils")>()),
  httpGET: vi.fn(),
  httpPOST: vi.fn(),
  httpDELETE: vi.fn(),
}));

// The organization comes from the token, so it is not in the path.
const BASE = "/api/v1/oauth2-keys";
const API_VERSION = "ai-control-plane.choreolabs.com/v1";
const getToken = async () => "jwt";

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

beforeEach(() => {
  vi.mocked(httpGET).mockReset().mockImplementation(async () => json({ count: 0, list: [] }));
  vi.mocked(httpPOST).mockReset().mockImplementation(async () => json({}, 201));
  vi.mocked(httpDELETE)
    .mockReset()
    .mockImplementation(async () => new Response(null, { status: 204 }));
});

describe("OAuth2 key API", () => {
  it("lists keys and reads one by its encoded name", async () => {
    await listOAuth2Keys({ orgName: "acme" }, getToken);
    await getOAuth2Key({ orgName: "acme", keyId: "a b" }, getToken);
    expect(httpGET).toHaveBeenNthCalledWith(1, BASE, { token: "jwt" });
    expect(httpGET).toHaveBeenNthCalledWith(2, `${BASE}/a%20b`, { token: "jwt" });
  });

  it("creates with an OAuth2Key document naming its token IdP", async () => {
    await createOAuth2Key(
      { orgName: "acme" },
      { id: "orders", tokenIdpId: "corp", properties: { client_name: "Orders" } },
      getToken,
    );
    expect(httpPOST).toHaveBeenCalledWith(
      BASE,
      {
        apiVersion: API_VERSION,
        kind: "OAuth2Key",
        metadata: { name: "orders" },
        spec: { tokenIdp: "corp", properties: { client_name: "Orders" } },
      },
      { token: "jwt" },
    );
  });

  it("asks for a token with the client secret in the body", async () => {
    vi.mocked(httpPOST).mockResolvedValueOnce(
      json({ accessToken: "eyJ", tokenType: "Bearer", expiresIn: 300, scopes: ["read"] }),
    );
    const token = await generateOAuth2KeyToken(
      { orgName: "acme", keyId: "orders" },
      { clientSecret: "s3cret", scopes: ["read"] },
      getToken,
    );
    expect(httpPOST).toHaveBeenCalledWith(
      `${BASE}/orders/token`,
      { clientSecret: "s3cret", scopes: ["read"] },
      { token: "jwt" },
    );
    expect(token.accessToken).toBe("eyJ");
  });

  it("throws the server's error body, which the UI shows", async () => {
    const refusal = { message: "The token IdP refused these credentials.", code: "BAD_REQUEST" };
    vi.mocked(httpPOST).mockResolvedValueOnce(json(refusal, 400));
    await expect(
      generateOAuth2KeyToken({ orgName: "acme", keyId: "orders" }, { clientSecret: "x" }, getToken),
    ).rejects.toEqual(refusal);
  });

  it("deletes without reading a body from the 204", async () => {
    await expect(deleteOAuth2Key({ orgName: "acme", keyId: "orders" }, getToken)).resolves.toBeUndefined();
    expect(httpDELETE).toHaveBeenCalledWith(`${BASE}/orders`, { token: "jwt" });
  });

  it("flattens a document, with the secret only when the response carried it", () => {
    const doc = {
      apiVersion: API_VERSION,
      kind: "OAuth2Key" as const,
      metadata: { name: "orders", creationTimestamp: "2026-01-01T00:00:00Z" },
      spec: { tokenIdp: "corp", properties: { client_name: "Orders" } },
      status: { displayName: "Orders", tokenIdpDisplayName: "Corporate", clientId: "c-1", clientSecret: "s" },
    };
    expect(oauth2KeyFromDocument(doc)).toMatchObject({
      id: "orders",
      displayName: "Orders",
      tokenIdpId: "corp",
      tokenIdpName: "Corporate",
      clientId: "c-1",
      clientSecret: "s",
    });
    expect(oauth2KeyFromDocument({ ...doc, status: undefined })).toMatchObject({
      displayName: "orders",
      tokenIdpName: "corp",
      clientId: "",
      clientSecret: undefined,
    });
  });

  it("refuses a missing name before calling the API", async () => {
    await expect(getOAuth2Key({ orgName: "acme", keyId: undefined }, getToken)).rejects.toThrow();
    expect(httpGET).not.toHaveBeenCalled();
  });
});
