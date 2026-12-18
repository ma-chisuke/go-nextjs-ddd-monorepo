import assert from "node:assert/strict";
import { test } from "node:test";

import { EncryptJWT, type JWTPayload } from "jose";

import { deriveKey, type Purpose } from "./keys.ts";
import {
  openSession,
  openSignIn,
  sealSession,
  sealSignIn,
  sessionSeconds,
  signInSeconds,
  type SignIn,
} from "./sealed.ts";
import type { Secrets } from "./settings.ts";

const secret = "a sentence for local development and never a real secret";
const next = "the next secret, which replaces the first one";
const secrets: Secrets = [secret];

// A moment with milliseconds, long ago, so that a clock of today finds every
// value of these tests ended.
const now = new Date("2020-06-01T09:00:00.250Z");
const second = 1000;

function later(seconds: number): Date {
  return new Date(now.getTime() + seconds * second);
}

const person = { id: "a1b2", email: "staff-1@example.com", roles: ["staff"] };
const signIn: SignIn = {
  verifier: "the verifier",
  state: "the state",
  nonce: "the nonce",
  returnTo: "/rooms/1?date=2026-12-18",
};

// A value sealed for a purpose with any claims, as sealed.ts would seal it.
async function sealedWith(claims: JWTPayload, purpose: Purpose, at = now): Promise<string> {
  const issued = Math.floor(at.getTime() / second);
  return new EncryptJWT(claims)
    .setProtectedHeader({ alg: "dir", enc: "A256GCM" })
    .setIssuedAt(issued)
    .setExpirationTime(issued + 60)
    .encrypt(await deriveKey(secret, purpose));
}

test("a session opens as the person who signed in", async () => {
  const sealed = await sealSession(person, secrets, now);
  assert.deepEqual(await openSession(sealed.value, secrets, now), person);
  assert.deepEqual(await openSession(sealed.value, secrets, later(60)), person);
  assert.deepEqual(
    await openSession(
      (await sealSession({ ...person, roles: [] }, secrets, now)).value,
      secrets,
      now,
    ),
    { ...person, roles: [] },
  );
});

test("a session ends an hour after sign-in, to the second", async () => {
  assert.equal(sessionSeconds, 3600);
  const sealed = await sealSession(person, secrets, now);
  assert.deepEqual(sealed.ends, new Date("2020-06-01T10:00:00Z"));
  assert.deepEqual(
    await openSession(sealed.value, secrets, new Date("2020-06-01T09:59:59.999Z")),
    person,
  );
  assert.equal(
    await openSession(sealed.value, secrets, new Date("2020-06-01T10:00:00Z")),
    undefined,
  );
  assert.equal(await openSession(sealed.value, secrets, later(2 * sessionSeconds)), undefined);
});

test("the first secret seals a session, and each secret opens it", async () => {
  const before = await sealSession(person, [secret], now);
  const after = await sealSession(person, [next, secret], now);
  // While the secret is replaced, both open each session.
  assert.deepEqual(await openSession(before.value, [next, secret], now), person);
  assert.deepEqual(await openSession(after.value, [next, secret], now), person);
  // The new secret sealed the second, so the old one alone does not open it.
  assert.equal(await openSession(after.value, [secret], now), undefined);
  assert.deepEqual(await openSession(after.value, [next], now), person);
  assert.equal(await openSession(before.value, [next], now), undefined);
});

test("what is not a session of these secrets is no session", async () => {
  const sealed = await sealSession(person, secrets, now);
  for (const value of [
    "",
    "a1b2",
    `${sealed.value}x`,
    sealed.value.replace(/\.[^.]+\./, ".AAAA."),
    (await sealSignIn(signIn, secrets, now)).value,
  ]) {
    assert.equal(await openSession(value, secrets, now), undefined, value);
  }
});

test("a session whose content has the wrong shape is no session", async () => {
  const claims = { sub: "a1b2", email: "staff-1@example.com", roles: ["staff"] };
  assert.deepEqual(await openSession(await sealedWith(claims, "session"), secrets, now), person);
  for (const wrong of [
    { ...claims, sub: undefined },
    { ...claims, email: "" },
    { ...claims, roles: "staff" },
  ]) {
    assert.equal(
      await openSession(await sealedWith(wrong, "session"), secrets, now),
      undefined,
      JSON.stringify(wrong),
    );
  }
});

test("a session without an end is no session", async () => {
  const value = await new EncryptJWT({ sub: "a1b2", email: "staff-1@example.com", roles: [] })
    .setProtectedHeader({ alg: "dir", enc: "A256GCM" })
    .encrypt(await deriveKey(secret, "session"));
  assert.equal(await openSession(value, secrets, now), undefined);
});

test("the state of a sign-in opens as it was sealed, and as nothing else", async () => {
  const sealed = await sealSignIn(signIn, secrets, now);
  assert.deepEqual(await openSignIn(sealed.value, secrets, now), signIn);
  assert.deepEqual(await openSignIn(sealed.value, [next, secret], now), signIn);
  assert.equal(await openSignIn(sealed.value, [next], now), undefined);
  assert.equal(
    await openSignIn((await sealSession(person, secrets, now)).value, secrets, now),
    undefined,
  );
  assert.equal(await openSignIn("a1b2", secrets, now), undefined);
});

test("the state of a sign-in ends ten minutes after the redirect", async () => {
  assert.equal(signInSeconds, 600);
  const sealed = await sealSignIn(signIn, secrets, now);
  assert.deepEqual(sealed.ends, new Date("2020-06-01T09:10:00Z"));
  assert.deepEqual(
    await openSignIn(sealed.value, secrets, new Date("2020-06-01T09:09:59.999Z")),
    signIn,
  );
  assert.equal(
    await openSignIn(sealed.value, secrets, new Date("2020-06-01T09:10:00Z")),
    undefined,
  );
});

test("the state of a sign-in whose content has the wrong shape is nothing", async () => {
  for (const wrong of [
    { ...signIn, verifier: undefined },
    { ...signIn, state: "" },
    { ...signIn, nonce: 1 },
    { ...signIn, returnTo: undefined },
  ]) {
    assert.equal(
      await openSignIn(await sealedWith(wrong, "sign-in"), secrets, now),
      undefined,
      JSON.stringify(wrong),
    );
  }
});

test("the state of a sign-in returns to a path of this site alone", async () => {
  const value = await sealedWith({ ...signIn, returnTo: "//example.com" }, "sign-in");
  assert.deepEqual(await openSignIn(value, secrets, now), { ...signIn, returnTo: "/" });
});
