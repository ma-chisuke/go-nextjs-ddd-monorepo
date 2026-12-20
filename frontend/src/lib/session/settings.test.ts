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
  assert.equal(read.signOut, undefined);
});

test("provider reads a client without a secret as a public client", () => {
  const read = provider({ OIDC_ISSUER_URL: "https://id.example.com/pool", OIDC_CLIENT_ID: "web" });
  assert.equal(read.clientId, "web");
  assert.equal(read.clientSecret, undefined);
});

test("provider reads where a person signs out, with its query as it is", () => {
  const url =
    "https://web.auth.example.com/logout?client_id=web&logout_uri=https%3A%2F%2Fwww.example.com";
  const read = provider({
    OIDC_ISSUER_URL: "https://id.example.com/pool",
    OIDC_CLIENT_ID: "web",
    OIDC_SIGN_OUT_URL: url,
  });
  assert.equal(read.signOut?.href, url);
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
});

test("provider refuses an empty secret and an empty address of sign-out, which are not unset", () => {
  const complete = { OIDC_ISSUER_URL: "https://id.example.com", OIDC_CLIENT_ID: "web" };
  assert.throws(() => provider({ ...complete, OIDC_CLIENT_SECRET: "" }), {
    message:
      "OIDC_CLIENT_SECRET is empty: leave it unset for a public client, which has no secret and proves its code with PKCE alone, or set it to the secret of the client of this frontend at the issuer",
  });
  assert.throws(() => provider({ ...complete, OIDC_SIGN_OUT_URL: "" }), {
    message:
      "OIDC_SIGN_OUT_URL is empty: leave it unset to sign a person out at the end_session_endpoint of the discovery document of the issuer, or set it to the https URL at which a person signs out at the provider, with the whole query that the provider needs, such as https://id.example.com/logout?client_id=web",
  });
});

test("provider refuses an address of sign-out that is not a URL of https", () => {
  const complete = { OIDC_ISSUER_URL: "https://id.example.com", OIDC_CLIENT_ID: "web" };
  for (const url of ["http://id.example.com/logout", "/logout", "id.example.com/logout"]) {
    assert.throws(() => provider({ ...complete, OIDC_SIGN_OUT_URL: url }), {
      message:
        "OIDC_SIGN_OUT_URL is not a URL of https: it holds the https URL at which a person signs out at the provider, with the whole query that the provider needs, such as https://id.example.com/logout?client_id=web",
    });
  }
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

test("sessionSecrets reads the secret that seals, and the one that opens alone when it is set", () => {
  assert.deepEqual(sessionSecrets({ SESSION_KEY_1: secret }), [secret]);
  assert.deepEqual(sessionSecrets({ SESSION_KEY_1: secret, SESSION_KEY_2: "" }), [secret]);
  assert.deepEqual(sessionSecrets({ SESSION_KEY_1: other, SESSION_KEY_2: secret }), [
    other,
    secret,
  ]);
  // A readable sentence of local development is a secret too.
  const sentence = "a sentence for local development and never a real secret";
  assert.deepEqual(sessionSecrets({ SESSION_KEY_1: sentence }), [sentence]);
});

const holdsSealing =
  "it holds the secret that seals the session and opens it, one secret of at least 32 characters, without a comma";
const holdsOpening =
  "it holds one more secret that opens the session and seals none, while the secret of SESSION_KEY_1 is replaced, one secret of at least 32 characters, without a comma";

test("sessionSecrets refuses no secret, a short one, and one with a comma, in either variable", () => {
  assert.throws(() => sessionSecrets({}), { message: `SESSION_KEY_1 is not set: ${holdsSealing}` });
  assert.throws(() => sessionSecrets({ SESSION_KEY_1: "" }), {
    message: `SESSION_KEY_1 is not set: ${holdsSealing}`,
  });
  assert.throws(() => sessionSecrets({ SESSION_KEY_1: "a".repeat(shortestSecret - 1) }), {
    message: `SESSION_KEY_1 has 31 characters: ${holdsSealing}`,
  });
  assert.throws(() => sessionSecrets({ SESSION_KEY_1: secret, SESSION_KEY_2: "short" }), {
    message: `SESSION_KEY_2 has 5 characters: ${holdsOpening}`,
  });
  // Two secrets separated by a comma, as the variable of before held them, are no secret.
  assert.throws(() => sessionSecrets({ SESSION_KEY_1: `${other},${secret}` }), {
    message: `SESSION_KEY_1 has a comma: ${holdsSealing}`,
  });
  assert.throws(() => sessionSecrets({ SESSION_KEY_1: secret, SESSION_KEY_2: `${secret},` }), {
    message: `SESSION_KEY_2 has a comma: ${holdsOpening}`,
  });
});

test("sessionSecrets refuses a secret that opens without one that seals", () => {
  assert.throws(() => sessionSecrets({ SESSION_KEY_2: secret }), {
    message:
      "SESSION_KEY_2 is set, and SESSION_KEY_1 is not: SESSION_KEY_1 holds the secret that seals the session and opens it, and SESSION_KEY_2 one more that opens it while that secret is replaced",
  });
});

test("sessionSecrets refuses SESSION_KEYS, the variable of before, also beside the new ones", () => {
  const message =
    "SESSION_KEYS is no longer read: each secret of the session has a variable of its own, SESSION_KEY_1, which seals the session and opens it, and, while a secret is replaced, SESSION_KEY_2, which opens it";
  assert.throws(() => sessionSecrets({ SESSION_KEYS: secret }), { message });
  assert.throws(
    () => sessionSecrets({ SESSION_KEYS: `${other},${secret}`, SESSION_KEY_1: secret }),
    { message },
  );
});

test("no error repeats a secret", () => {
  const short = "a secret that is too short";
  for (const env of [
    { SESSION_KEY_1: secret, SESSION_KEY_2: short },
    { SESSION_KEY_1: short },
    { SESSION_KEY_1: `${secret},${other}` },
    { SESSION_KEYS: secret, SESSION_KEY_1: other },
  ]) {
    assert.throws(
      () => sessionSecrets(env),
      (error: unknown) =>
        error instanceof Error &&
        !error.message.includes(short) &&
        !error.message.includes(secret) &&
        !error.message.includes(other),
    );
  }
});
