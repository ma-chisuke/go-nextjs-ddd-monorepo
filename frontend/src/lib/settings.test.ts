import assert from "node:assert/strict";
import { test } from "node:test";

import { exportPKCS8, generateKeyPair } from "jose";

import { checkSettings } from "./settings.ts";

const { privateKey } = await generateKeyPair("ES256", { extractable: true });

// The settings of a server that may start: a public client, without a way
// to sign out of its own, and without a second secret of the session.
const complete = {
  SESSION_KEY_1: "a".repeat(32),
  WEB_ORIGIN: "http://127.0.0.1:13000",
  OIDC_ISSUER_URL: "https://id.example.com",
  OIDC_CLIENT_ID: "web",
  OIDC_ROLES_CLAIM: "groups",
  API_TOKEN_SIGNING_KEY: await exportPKCS8(privateKey),
};

test("a server with every setting that a request needs may start", async () => {
  await checkSettings(complete);
  await checkSettings({
    ...complete,
    SESSION_KEY_2: "b".repeat(32),
    OIDC_CLIENT_SECRET: "secret",
    OIDC_SIGN_OUT_URL: "https://id.example.com/logout",
  });
});

test("a setting that is missing or wrong stops the start with its message", async () => {
  for (const [change, message] of [
    [{ SESSION_KEY_1: undefined }, /^SESSION_KEY_1 is not set: /],
    [{ SESSION_KEY_1: "short" }, /^SESSION_KEY_1 has 5 characters: /],
    [{ SESSION_KEY_2: "b,".repeat(16) }, /^SESSION_KEY_2 has a comma: /],
    [{ WEB_ORIGIN: undefined }, /^WEB_ORIGIN is not set: /],
    [{ WEB_ORIGIN: "http://127.0.0.1:13000/" }, /^WEB_ORIGIN is "http:\/\/127.0.0.1:13000\/"/],
    [{ OIDC_ISSUER_URL: "http://id.example.com" }, /^OIDC_ISSUER_URL is not a URL of https: /],
    [{ OIDC_CLIENT_ID: undefined }, /^OIDC_CLIENT_ID is not set: /],
    [{ OIDC_CLIENT_SECRET: "" }, /^OIDC_CLIENT_SECRET is empty: /],
    [{ OIDC_SIGN_OUT_URL: "" }, /^OIDC_SIGN_OUT_URL is empty: /],
    [{ OIDC_ROLES_CLAIM: undefined }, /^OIDC_ROLES_CLAIM is not set: /],
    [{ API_TOKEN_SIGNING_KEY: undefined }, /^API_TOKEN_SIGNING_KEY is not set: /],
    [{ API_TOKEN_SIGNING_KEY: "not a key" }, /^API_TOKEN_SIGNING_KEY does not hold /],
  ] as const) {
    await assert.rejects(checkSettings({ ...complete, ...change }), { message });
  }
});
