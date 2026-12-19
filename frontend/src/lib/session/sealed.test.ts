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
import { sessionSecrets, type Environment, type Secrets } from "./settings.ts";

const secret = "a sentence for local development and never a real secret";
const next = "the next secret that replaces the first one";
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

// The environments of the web tasks while the secret is replaced by the next
// one, in three changes (settings.ts): the next secret joins as the second,
// the two change places, and the old one goes. The tasks change one after the
// other, so a task opens what a task of the state before or after sealed.
const replacement = {
  before: { SESSION_KEY_1: secret },
  joined: { SESSION_KEY_1: secret, SESSION_KEY_2: next },
  swapped: { SESSION_KEY_1: next, SESSION_KEY_2: secret },
  after: { SESSION_KEY_1: next },
} satisfies Record<string, Environment>;

type State = keyof typeof replacement;

function secretsIn(state: State): Secrets {
  return sessionSecrets(replacement[state]);
}

// The person of the session in the value, for a task in the state.
function opensIn(value: string, state: State): ReturnType<typeof openSession> {
  return openSession(value, secretsIn(state), now);
}

test("a session sealed under the old secret opens in each state in which that secret is present", async () => {
  for (const sealedIn of ["before", "joined"] as const) {
    const sealed = await sealSession(person, secretsIn(sealedIn), now);
    for (const state of ["before", "joined", "swapped"] as const) {
      assert.deepEqual(await opensIn(sealed.value, state), person, `${sealedIn} in ${state}`);
    }
    assert.equal(await opensIn(sealed.value, "after"), undefined, `${sealedIn} after`);
  }
});

test("the second secret opens a session and seals none: the next secret seals once it is the first", async () => {
  const swapped = await sealSession(person, secretsIn("swapped"), now);
  for (const state of ["joined", "swapped", "after"] as const) {
    assert.deepEqual(await opensIn(swapped.value, state), person, state);
  }
  assert.equal(await opensIn(swapped.value, "before"), undefined);
  // A task that has the next secret as its second still seals with the old
  // one, so a task without the next secret opens what it sealed.
  const joined = await sealSession(person, secretsIn("joined"), now);
  assert.deepEqual(await opensIn(joined.value, "before"), person);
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
