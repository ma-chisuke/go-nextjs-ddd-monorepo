// The token with which the server of Next.js tells an API who calls
// (TPL-0030). For each call, it signs a JWT with ES256 as the issuer web, for
// the API of one context (the audience), that names the person who signed in,
// the email address and the roles of the person, and lasts a minute. Signing needs no network,
// so nothing keeps a token for another call. The APIs verify it with the
// public key of web (backend/internal/platform/apitoken).
//
// The key is the private key of web, which only the web task holds:
// API_TOKEN_SIGNING_KEY, read when the first call needs it. No error repeats
// it.

import { importPKCS8, SignJWT } from "jose";

import type { Person } from "../session/person.ts";
import type { Environment } from "../session/settings.ts";

/** The issuer of the tokens that this server signs. */
export const issuer = "web";

/** How long a token lasts after it is signed: a minute. */
export const tokenSeconds = 60;

const algorithm = "ES256";

const signingKeyVariable = "API_TOKEN_SIGNING_KEY";

/** The claims of a token. */
export type TokenClaims = {
  iss: string;
  /** The context whose API the token is for, such as facility. */
  aud: string;
  /** The id of the person. */
  sub: string;
  /** The email address of the person, which an API needs to mail the person. */
  email: string;
  roles: string[];
  /** When the token was signed, and when it ends, in seconds since 1970. */
  iat: number;
  exp: number;
};

/** The claims of a token of the person for the API of the context `audience`, signed at `now`. */
export function tokenClaims(person: Person, audience: string, now: Date): TokenClaims {
  const iat = Math.floor(now.getTime() / 1000);
  return {
    iss: issuer,
    aud: audience,
    sub: person.id,
    email: person.email,
    roles: [...person.roles],
    iat,
    exp: iat + tokenSeconds,
  };
}

/**
 * The private key of web: API_TOKEN_SIGNING_KEY, the PEM of an ECDSA key of
 * P-256 in PKCS#8, as `make up` makes one on a machine of development.
 */
export async function signingKey(env: Environment): Promise<CryptoKey> {
  const holds =
    "the private key with which this server signs a token for each call of an API, an ECDSA key of P-256 in PEM, PKCS#8 (BEGIN PRIVATE KEY)";
  const pem = env[signingKeyVariable];
  if (!pem) {
    throw new Error(`${signingKeyVariable} is not set: it holds ${holds}`);
  }
  try {
    return await importPKCS8(pem, algorithm);
  } catch {
    throw new Error(`${signingKeyVariable} does not hold ${holds}`);
  }
}

/** A token of the person for the API of the context `audience`, signed with `key` at `now`. */
export function signToken(
  person: Person,
  audience: string,
  key: CryptoKey,
  now: Date,
): Promise<string> {
  return new SignJWT({ ...tokenClaims(person, audience, now) })
    .setProtectedHeader({ alg: algorithm, typ: "JWT" })
    .sign(key);
}
