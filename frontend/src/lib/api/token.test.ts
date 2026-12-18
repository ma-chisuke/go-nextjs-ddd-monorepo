import assert from "node:assert/strict";
import { generateKeyPairSync } from "node:crypto";
import { test } from "node:test";

import { decodeProtectedHeader, exportPKCS8, generateKeyPair, jwtVerify } from "jose";

import type { Person } from "../session/person.ts";
import { issuer, signingKey, signToken, tokenClaims, tokenSeconds } from "./token.ts";

const person: Person = { id: "person-1", email: "person-1@example.com", roles: ["staff"] };

// A moment with milliseconds, long ago.
const now = new Date("2020-06-01T09:00:00.750Z");
const seconds = Date.parse("2020-06-01T09:00:00Z") / 1000;

const holds =
  "the private key with which this server signs a token for each call of an API, an ECDSA key of P-256 in PEM, PKCS#8 (BEGIN PRIVATE KEY)";

test("a token names web, the API, the person with the address, and the roles, and lasts a minute", () => {
  assert.equal(issuer, "web");
  assert.equal(tokenSeconds, 60);
  const claims = tokenClaims(person, "facility", now);
  assert.deepEqual(claims, {
    iss: "web",
    aud: "facility",
    sub: "person-1",
    email: "person-1@example.com",
    roles: ["staff"],
    iat: seconds,
    exp: seconds + 60,
  });
  // The roles are a copy: the token does not change with the person.
  assert.notEqual(claims.roles, person.roles);
});

test("a person without roles has an empty list of roles", () => {
  assert.deepEqual(tokenClaims({ ...person, roles: [] }, "reservation", now).roles, []);
});

test("the token is signed with ES256, and the public key of web verifies it", async () => {
  const { privateKey, publicKey } = await generateKeyPair("ES256", { extractable: true });
  const key = await signingKey({ API_TOKEN_SIGNING_KEY: await exportPKCS8(privateKey) });
  const token = await signToken(person, "facility", key, now);
  assert.deepEqual(decodeProtectedHeader(token), { alg: "ES256", typ: "JWT" });
  const { payload } = await jwtVerify(token, publicKey, {
    algorithms: ["ES256"],
    issuer: "web",
    audience: "facility",
    currentDate: now,
  });
  assert.deepEqual(payload, tokenClaims(person, "facility", now));
});

test("the key comes from API_TOKEN_SIGNING_KEY, and nothing else", async () => {
  for (const value of [undefined, ""]) {
    await assert.rejects(signingKey({ API_TOKEN_SIGNING_KEY: value }), {
      message: `API_TOKEN_SIGNING_KEY is not set: it holds ${holds}`,
    });
  }
  const { privateKey } = await generateKeyPair("ES256", { extractable: true });
  await assert.rejects(signingKey({ SIGNING_KEY: await exportPKCS8(privateKey) }), {
    message: /^API_TOKEN_SIGNING_KEY is not set/,
  });
});

test("the key is a private key of P-256 in PKCS#8, and the error does not repeat it", async () => {
  const pkcs8 = { type: "pkcs8", format: "pem" } as const;
  const keys = {
    "text that is no key": "the secret of the local system",
    "a key of P-384": generateKeyPairSync("ec", { namedCurve: "P-384" }).privateKey.export(pkcs8),
    "an RSA key": generateKeyPairSync("rsa", { modulusLength: 2048 }).privateKey.export(pkcs8),
    "a key of SEC 1": generateKeyPairSync("ec", { namedCurve: "P-256" }).privateKey.export({
      type: "sec1",
      format: "pem",
    }),
    "a public key": generateKeyPairSync("ec", { namedCurve: "P-256" }).publicKey.export({
      type: "spki",
      format: "pem",
    }),
  };
  for (const [name, text] of Object.entries(keys)) {
    await assert.rejects(
      signingKey({ API_TOKEN_SIGNING_KEY: text }),
      (error: Error) => {
        assert.equal(error.message, `API_TOKEN_SIGNING_KEY does not hold ${holds}`, name);
        assert.ok(!error.message.includes(text.trim().split("\n")[1] ?? text), name);
        return true;
      },
      name,
    );
  }
});
