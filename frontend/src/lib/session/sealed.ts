// What the server keeps in a cookie, sealed (TPL-0030): the session, and the
// state of a sign-in between the redirect to the provider and the return
// from it. Each is a JWT in a JWE with direct encryption, AES-256-GCM, under
// the key of its purpose (keys.ts), so the browser can neither read nor
// change it, and only a web task, which holds the secrets, opens it.
//
// The first secret, SESSION_KEY_1, seals; each secret opens (settings.ts says
// how a secret is replaced). A value that does not open with
// any of them, that has ended, or whose content has the wrong shape is
// nothing: never an error.

import { EncryptJWT, jwtDecrypt, type JWTPayload } from "jose";

import { deriveKey, type Purpose } from "./keys.ts";
import { isText, personOf, type Person } from "./person.ts";
import { returnPath } from "./return-path.ts";
import type { Secrets } from "./settings.ts";

/** How long a session lasts after sign-in: an hour. */
export const sessionSeconds = 60 * 60;

/** How long a sign-in may take between the redirect to the provider and the return: ten minutes. */
export const signInSeconds = 10 * 60;

/** A sealed value, and when it ends. */
export interface Sealed {
  value: string;
  ends: Date;
}

/** What a sign-in remembers between its two requests. */
export interface SignIn {
  /** The code verifier of PKCE. */
  verifier: string;
  state: string;
  nonce: string;
  /** The path to return to after the sign-in (return-path.ts). */
  returnTo: string;
}

async function seal(
  claims: JWTPayload,
  purpose: Purpose,
  secrets: Secrets,
  now: Date,
  seconds: number,
): Promise<Sealed> {
  const issued = Math.floor(now.getTime() / 1000);
  const ends = issued + seconds;
  const value = await new EncryptJWT(claims)
    .setProtectedHeader({ alg: "dir", enc: "A256GCM" })
    .setIssuedAt(issued)
    .setExpirationTime(ends)
    .encrypt(await deriveKey(secrets[0], purpose));
  return { value, ends: new Date(ends * 1000) };
}

// The claims of a value that one of the secrets sealed for the purpose, and
// that has not ended at `now`; undefined for any other value.
async function open(
  value: string,
  purpose: Purpose,
  secrets: Secrets,
  now: Date,
): Promise<JWTPayload | undefined> {
  for (const secret of secrets) {
    try {
      const { payload } = await jwtDecrypt(value, await deriveKey(secret, purpose), {
        currentDate: now,
        keyManagementAlgorithms: ["dir"],
        contentEncryptionAlgorithms: ["A256GCM"],
        requiredClaims: ["exp"],
      });
      return payload;
    } catch {
      // Sealed with another secret, ended, or not sealed at all.
    }
  }
  return undefined;
}

/** The session of the person, sealed at `now`, which ends an hour later. */
export async function sealSession(person: Person, secrets: Secrets, now: Date): Promise<Sealed> {
  const claims = { sub: person.id, email: person.email, roles: person.roles };
  return seal(claims, "session", secrets, now, sessionSeconds);
}

/** The person of a sealed session at `now`, or undefined: no session. */
export async function openSession(
  value: string,
  secrets: Secrets,
  now: Date,
): Promise<Person | undefined> {
  const claims = await open(value, "session", secrets, now);
  return claims === undefined ? undefined : personOf(claims, "roles");
}

/** The state of a sign-in, sealed at `now`, which ends ten minutes later. */
export async function sealSignIn(signIn: SignIn, secrets: Secrets, now: Date): Promise<Sealed> {
  const { verifier, state, nonce, returnTo } = signIn;
  return seal({ verifier, state, nonce, returnTo }, "sign-in", secrets, now, signInSeconds);
}

/** The state of a sign-in at `now`, or undefined. */
export async function openSignIn(
  value: string,
  secrets: Secrets,
  now: Date,
): Promise<SignIn | undefined> {
  const claims = await open(value, "sign-in", secrets, now);
  if (claims === undefined) {
    return undefined;
  }
  const { verifier, state, nonce, returnTo } = claims;
  if (!isText(verifier) || !isText(state) || !isText(nonce) || !isText(returnTo)) {
    return undefined;
  }
  return { verifier, state, nonce, returnTo: returnPath(returnTo) };
}
