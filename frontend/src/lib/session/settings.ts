// The settings of sign-in and of the session (TPL-0030). The server reads
// them from its environment at run time, so that one image runs in every
// environment. Each function reads the variables that it needs when they are
// needed, and fails with an error that names the variable and what it holds.
// No error repeats a secret.

/** The variables of the environment of the server, such as process.env. */
export type Environment = Readonly<Record<string, string | undefined>>;

/**
 * The secrets of the session: the first seals and opens, and the second,
 * while the first is replaced, opens alone.
 */
export type Secrets = readonly [seals: string] | readonly [seals: string, opens: string];

/** The provider of OpenID Connect, and the client of this frontend at it. */
export interface Provider {
  /** The issuer, whose discovery document names the endpoints. */
  issuer: URL;
  clientId: string;
  /**
   * The secret with which the client authenticates at the token endpoint;
   * undefined for a public client, which has no secret, and whose code PKCE
   * alone proves.
   */
  clientSecret: string | undefined;
  /**
   * Where a person signs out at the provider, the whole URL with its query;
   * undefined when the discovery document of the issuer says where.
   */
  signOut: URL | undefined;
}

/** The fewest characters of a secret of the session. */
export const shortestSecret = 32;

function required(env: Environment, variable: string, holds: string): string {
  const value = env[variable];
  if (!value) {
    throw new Error(`${variable} is not set: it holds ${holds}`);
  }
  return value;
}

// A variable that may be left unset, which `unset` says the meaning of. An
// empty value is refused, and does not mean unset: a variable that the
// environment names and leaves empty is a value that went missing, such as a
// secret that nobody filled in, more often than a decision to have none.
function optional(
  env: Environment,
  variable: string,
  unset: string,
  holds: string,
): string | undefined {
  const value = env[variable];
  if (value === "") {
    throw new Error(`${variable} is empty: leave it unset ${unset}, or set it to ${holds}`);
  }
  return value;
}

// An https URL in the variable, which holds what `holds` says.
function httpsUrl(variable: string, value: string, holds: string): URL {
  const url = URL.parse(value);
  if (url?.protocol !== "https:") {
    throw new Error(`${variable} is not a URL of https: it holds ${holds}`);
  }
  return url;
}

/**
 * The provider of OpenID Connect: OIDC_ISSUER_URL, OIDC_CLIENT_ID,
 * OIDC_CLIENT_SECRET, and OIDC_SIGN_OUT_URL. The issuer is reached over
 * https alone, also in the local system, whose stand-in has a certificate of
 * its own. OIDC_CLIENT_SECRET unset makes the client a public one, and
 * OIDC_SIGN_OUT_URL unset leaves where a person signs out to the discovery
 * document; either set and empty is an error.
 */
export function provider(env: Environment): Provider {
  const holdsIssuer =
    "the https URL of the issuer of OpenID Connect, under which its discovery document lies at /.well-known/openid-configuration, such as https://id.example.com";
  const holdsSignOut =
    "the https URL at which a person signs out at the provider, with the whole query that the provider needs, such as https://id.example.com/logout?client_id=web";
  const signOut = optional(
    env,
    "OIDC_SIGN_OUT_URL",
    "to sign a person out at the end_session_endpoint of the discovery document of the issuer",
    holdsSignOut,
  );
  return {
    issuer: httpsUrl("OIDC_ISSUER_URL", required(env, "OIDC_ISSUER_URL", holdsIssuer), holdsIssuer),
    clientId: required(
      env,
      "OIDC_CLIENT_ID",
      "the id of the client of this frontend at the issuer",
    ),
    clientSecret: optional(
      env,
      "OIDC_CLIENT_SECRET",
      "for a public client, which has no secret and proves its code with PKCE alone",
      "the secret of the client of this frontend at the issuer",
    ),
    signOut:
      signOut === undefined ? undefined : httpsUrl("OIDC_SIGN_OUT_URL", signOut, holdsSignOut),
  };
}

/** The claim of the ID token that lists the roles of a person: OIDC_ROLES_CLAIM. */
export function rolesClaim(env: Environment): string {
  return required(
    env,
    "OIDC_ROLES_CLAIM",
    "the name of the claim of the ID token that lists the roles of a person, such as groups",
  );
}

/**
 * The origin that the browser uses for this frontend: WEB_ORIGIN. The
 * address that the provider sends a person back to is built from it, never
 * from the Host header of a request. It may be http, as in the local system;
 * the cookies are Secure when it is https.
 */
export function webOrigin(env: Environment): URL {
  const holds =
    "the origin that the browser uses for this frontend: http or https, the host, and the port when it is not the default one, without a path, such as https://www.example.com";
  const value = required(env, "WEB_ORIGIN", holds);
  const origin = URL.parse(value);
  if (origin?.origin !== value || (origin.protocol !== "http:" && origin.protocol !== "https:")) {
    throw new Error(`WEB_ORIGIN is "${value}", which is not an origin: it holds ${holds}`);
  }
  return origin;
}

// The secrets of the session, each in a variable of its own, so that each
// can be a secret of Secrets Manager of its own in AWS: Amazon ECS gives one
// secret to one variable, and Terraform, which makes a secret without keeping
// it in its state, cannot join two into one variable. SESSION_KEY_1 holds the
// secret that seals the session, and opens it; SESSION_KEY_2, while that
// secret is replaced, holds one more that opens a session and seals none.
// The number is the place of a secret, not its age, so a secret is replaced
// in three changes of the environment of the web tasks, and a person keeps
// the session throughout, though the tasks change one after the other:
//
//  1. The new secret joins as SESSION_KEY_2. Every task still seals with the
//     old one, and opens with both.
//  2. The two change places: the new secret seals, and the old one opens
//     what it sealed before. A task of step 1 opens what the new one seals.
//  3. The old secret goes, once no session that it sealed lives: an hour
//     after the last task of step 2 started.
//
// SESSION_KEYS held one or two secrets separated by a comma, before each had
// a variable of its own. The server refuses it while it is set, so that an
// environment that was not changed fails, and does not run without the
// secrets that it meant.
const sealing = "SESSION_KEY_1";
const opening = "SESSION_KEY_2";
const retired = "SESSION_KEYS";

const form = `one secret of at least ${String(shortestSecret)} characters, without a comma`;
const holdsSealing = `the secret that seals the session and opens it, ${form}`;
const holdsOpening = `one more secret that opens the session and seals none, while the secret of ${sealing} is replaced, ${form}`;

// The secret in the variable, which holds what `holds` says. A secret has no
// comma, as it had none when a comma separated two: a variable that holds
// two secrets of before so is refused, and is not read as one.
function secretIn(variable: string, secret: string, holds: string): string {
  if (secret.length < shortestSecret) {
    throw new Error(`${variable} has ${String(secret.length)} characters: it holds ${holds}`);
  }
  if (secret.includes(",")) {
    throw new Error(`${variable} has a comma: it holds ${holds}`);
  }
  return secret;
}

/**
 * The secrets of the session: SESSION_KEY_1, which seals the session and
 * opens it, and SESSION_KEY_2, when it is set, which opens it alone, so that
 * a secret can be replaced without ending the sessions. Each holds one
 * secret of at least 32 characters, without a comma. SESSION_KEY_2 without
 * SESSION_KEY_1 is an error, and so is SESSION_KEYS, the variable of before.
 */
export function sessionSecrets(env: Environment): Secrets {
  if (env[retired]) {
    throw new Error(
      `${retired} is no longer read: each secret of the session has a variable of its own, ${sealing}, which seals the session and opens it, and, while a secret is replaced, ${opening}, which opens it`,
    );
  }
  const first = env[sealing];
  const second = env[opening];
  if (!first) {
    if (second) {
      throw new Error(
        `${opening} is set, and ${sealing} is not: ${sealing} holds the secret that seals the session and opens it, and ${opening} one more that opens it while that secret is replaced`,
      );
    }
    throw new Error(`${sealing} is not set: it holds ${holdsSealing}`);
  }
  const seals = secretIn(sealing, first, holdsSealing);
  return second ? [seals, secretIn(opening, second, holdsOpening)] : [seals];
}
