import assert from "node:assert/strict";
import { test } from "node:test";

import type * as oidc from "openid-client";

import { clientAuthentication } from "./client.ts";

const server: oidc.ServerMetadata = {
  issuer: "https://id.example.com",
  token_endpoint: "https://id.example.com/token",
};
const client: oidc.ClientMetadata = { client_id: "web" };

// What a request to the token endpoint carries after the authentication of
// the client: the fields of its body, and its header Authorization.
function sent(auth: oidc.ClientAuth): { body: Record<string, string>; authorization: unknown } {
  const body = new URLSearchParams({ grant_type: "authorization_code", code: "the code" });
  const headers = new Headers();
  auth(server, client, body, headers);
  return { body: Object.fromEntries(body), authorization: headers.get("authorization") };
}

test("a client with a secret sends its id and its secret in the body", () => {
  assert.deepEqual(sent(clientAuthentication("the secret")), {
    body: {
      grant_type: "authorization_code",
      code: "the code",
      client_id: "web",
      client_secret: "the secret",
    },
    authorization: null,
  });
});

test("a client without a secret sends its id alone, and no secret anywhere", () => {
  assert.deepEqual(sent(clientAuthentication(undefined)), {
    body: { grant_type: "authorization_code", code: "the code", client_id: "web" },
    authorization: null,
  });
});
