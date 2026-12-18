import assert from "node:assert/strict";
import { test } from "node:test";

import { provider, rolesClaim, sessionSecrets, shortestSecret, webOrigin } from "./settings.ts";

const secret = "a".repeat(shortestSecret);
const other = "b".repeat(shortestSecret);

test("provider reads the issuer and the client", () => {
  const read = provider({
    OIDC_ISSUER_URL: "https://id.example.com/pool",
    OIDC_CLIENT_ID: "web",
    OIDC_CLIENT_SECRET: "the secret",
  });
  assert.equal(read.issuer.href, "https://id.example.com/pool");
  assert.equal(read.clientId, "web");
  assert.equal(read.clientSecret, "the secret");
});

test("provider names each variable that is missing, and what it holds", () => {
  const complete = {
    OIDC_ISSUER_URL: "https://id.example.com",
    OIDC_CLIENT_ID: "web",
    OIDC_CLIENT_SECRET: "the secret",
  };
  assert.throws(() => provider({ ...complete, OIDC_ISSUER_URL: undefined }), {
    message:
      "OIDC_ISSUER_URL is not set: it holds the https URL of the issuer of OpenID Connect, under which its discovery document lies at /.well-known/openid-configuration, such as https://id.example.com",
  });
  assert.throws(() => provider({ ...complete, OIDC_CLIENT_ID: "" }), {
    message:
      "OIDC_CLIENT_ID is not set: it holds the id of the client of this frontend at the issuer",
  });
  assert.throws(() => provider({ ...complete, OIDC_CLIENT_SECRET: undefined }), {
    message:
      "OIDC_CLIENT_SECRET is not set: it holds the secret of the client of this frontend at the issuer",
  });
});

test("provider refuses an issuer that is not a URL of https, also one of http", () => {
  const client = { OIDC_CLIENT_ID: "web", OIDC_CLIENT_SECRET: "the secret" };
  for (const issuer of [
    "http://oidc.localhost:18090/default",
    "id.example.com",
    "ftp://id.example.com",
    "file:///issuer",
  ]) {
    assert.throws(() => provider({ ...client, OIDC_ISSUER_URL: issuer }), {
      message:
        /^OIDC_ISSUER_URL is not a URL of https: it holds the https URL of the issuer of OpenID Connect, /,
    });
  }
});

test("rolesClaim names the claim of the roles", () => {
  assert.equal(rolesClaim({ OIDC_ROLES_CLAIM: "groups" }), "groups");
  assert.throws(() => rolesClaim({}), {
    message:
      "OIDC_ROLES_CLAIM is not set: it holds the name of the claim of the ID token that lists the roles of a person, such as groups",
  });
});

test("webOrigin reads an origin of http or https", () => {
  assert.equal(
    webOrigin({ WEB_ORIGIN: "http://127.0.0.1:13000" }).origin,
    "http://127.0.0.1:13000",
  );
  assert.equal(webOrigin({ WEB_ORIGIN: "https://www.example.com" }).protocol, "https:");
});

test("webOrigin refuses what is not an origin", () => {
  const holds =
    "it holds the origin that the browser uses for this frontend: http or https, the host, and the port when it is not the default one, without a path, such as https://www.example.com";
  assert.throws(() => webOrigin({}), { message: `WEB_ORIGIN is not set: ${holds}` });
  for (const value of [
    "https://www.example.com/",
    "https://www.example.com/app",
    "https://www.example.com:443",
    "ws://www.example.com",
    "www.example.com",
  ]) {
    assert.throws(() => webOrigin({ WEB_ORIGIN: value }), {
      message: `WEB_ORIGIN is "${value}", which is not an origin: ${holds}`,
    });
  }
});

test("sessionSecrets reads one or two secrets, the first of them first", () => {
  assert.deepEqual(sessionSecrets({ SESSION_KEYS: secret }), [secret]);
  assert.deepEqual(sessionSecrets({ SESSION_KEYS: `${other},${secret}` }), [other, secret]);
  // A readable sentence of local development is a secret too.
  const sentence = "a sentence for local development and never a real secret";
  assert.deepEqual(sessionSecrets({ SESSION_KEYS: sentence }), [sentence]);
});

test("sessionSecrets refuses no secret, a short one, and more than two", () => {
  const holds =
    "it holds one or two secrets of at least 32 characters each, separated by a comma: the first seals the session, and both open it";
  assert.throws(() => sessionSecrets({}), { message: `SESSION_KEYS is not set: ${holds}` });
  assert.throws(() => sessionSecrets({ SESSION_KEYS: "" }), {
    message: `SESSION_KEYS is not set: ${holds}`,
  });
  assert.throws(() => sessionSecrets({ SESSION_KEYS: "a".repeat(shortestSecret - 1) }), {
    message: `SESSION_KEYS: secret 1 has 31 characters: ${holds}`,
  });
  assert.throws(() => sessionSecrets({ SESSION_KEYS: `${secret},short` }), {
    message: `SESSION_KEYS: secret 2 has 5 characters: ${holds}`,
  });
  assert.throws(() => sessionSecrets({ SESSION_KEYS: "," }), {
    message: `SESSION_KEYS: secret 1 has 0 characters: ${holds}`,
  });
  assert.throws(() => sessionSecrets({ SESSION_KEYS: `${secret},${other},${secret}` }), {
    message: `SESSION_KEYS holds 3 secrets: ${holds}`,
  });
});

test("no error repeats a secret", () => {
  const short = "a secret that is too short";
  assert.throws(
    () => sessionSecrets({ SESSION_KEYS: `${secret},${short}` }),
    (error: unknown) =>
      error instanceof Error && !error.message.includes(short) && !error.message.includes(secret),
  );
});
