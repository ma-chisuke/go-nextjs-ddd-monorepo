// The settings that each request of a person who signed in needs, checked
// once when the server starts (register in src/instrumentation.ts): the
// secrets of the session, the origin of the frontend, the provider of
// OpenID Connect, the claim of the roles, and the key that signs the tokens
// for the APIs. A server with a setting that is missing or wrong stops
// before it answers a request, with the message of that setting, instead of
// failing each request of a person. The modules that use a setting read it
// again where they need it; this check only reads each once, as they do.

import { signingKey } from "./api/token.ts";
import {
  provider,
  rolesClaim,
  sessionSecrets,
  webOrigin,
  type Environment,
} from "./session/settings.ts";

/** Fails with the message of the first setting of `env` that is missing or wrong. */
export async function checkSettings(env: Environment): Promise<void> {
  sessionSecrets(env);
  webOrigin(env);
  provider(env);
  rolesClaim(env);
  await signingKey(env);
}
