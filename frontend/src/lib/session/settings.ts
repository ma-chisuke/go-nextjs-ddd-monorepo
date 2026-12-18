// The settings of sign-in and of the session (TPL-0030). The server reads
// them from its environment at run time, so that one image runs in every
// environment. Each function reads the variables that it needs when they are
// needed, and fails with an error that names the variable and what it holds.
// No error repeats a secret.

/** The variables of the environment of the server, such as process.env. */
export type Environment = Readonly<Record<string, string | undefined>>;

/** The secrets of the session: the first seals, and each of them opens. */
export type Secrets = readonly [string, ...string[]];

/** The provider of OpenID Connect, and the client of this frontend at it. */
export interface Provider {
  /** The issuer, whose discovery document names the endpoints. */
  issuer: URL;
  clientId: string;
  clientSecret: string;
}

/** The fewest characters of a secret of SESSION_KEYS. */
export const shortestSecret = 32;

// The most secrets of SESSION_KEYS: the one that seals, and the one that it
// replaces, which still opens the sessions that it sealed.
const mostSecrets = 2;

function required(env: Environment, variable: string, holds: string): string {
  const value = env[variable];
  if (!value) {
    throw new Error(`${variable} is not set: it holds ${holds}`);
  }
  return value;
}

/**
 * The provider of OpenID Connect: OIDC_ISSUER_URL, OIDC_CLIENT_ID, and
 * OIDC_CLIENT_SECRET. The issuer is reached over https alone, also in the
 * local system, whose stand-in has a certificate of its own.
 */
export function provider(env: Environment): Provider {
  const holds =
    "the https URL of the issuer of OpenID Connect, under which its discovery document lies at /.well-known/openid-configuration, such as https://id.example.com";
  const issuer = URL.parse(required(env, "OIDC_ISSUER_URL", holds));
  if (issuer?.protocol !== "https:") {
    throw new Error(`OIDC_ISSUER_URL is not a URL of https: it holds ${holds}`);
  }
  return {
    issuer,
    clientId: required(
      env,
      "OIDC_CLIENT_ID",
      "the id of the client of this frontend at the issuer",
    ),
    clientSecret: required(
      env,
      "OIDC_CLIENT_SECRET",
      "the secret of the client of this frontend at the issuer",
    ),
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

/**
 * The secrets of the session: SESSION_KEYS, one or two secrets separated by
 * a comma, each of at least 32 characters. The first seals; both open, so
 * that a secret can be replaced without ending the sessions.
 */
export function sessionSecrets(env: Environment): Secrets {
  const holds = `one or two secrets of at least ${String(shortestSecret)} characters each, separated by a comma: the first seals the session, and both open it`;
  // A split gives one part at least.
  const secrets = required(env, "SESSION_KEYS", holds).split(",") as [string, ...string[]];
  if (secrets.length > mostSecrets) {
    throw new Error(`SESSION_KEYS holds ${String(secrets.length)} secrets: it holds ${holds}`);
  }
  secrets.forEach((secret, index) => {
    if (secret.length < shortestSecret) {
      throw new Error(
        `SESSION_KEYS: secret ${String(index + 1)} has ${String(secret.length)} characters: it holds ${holds}`,
      );
    }
  });
  return secrets;
}
