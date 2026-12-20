// The provider of OpenID Connect, through openid-client (TPL-0030). Next.js
// is its only client: it signs a person in with the authorization code flow
// and PKCE, verifies the ID token once, takes the person from it, and drops
// every token of the provider. The provider is the issuer that the
// environment names (settings.ts); discovery finds its endpoints, and nothing
// here names one provider. The client may have a secret or be a public one
// (client.ts).
import "server-only";

import * as oidc from "openid-client";

import { clientAuthentication } from "../client";
import { callbackPath } from "../cookies";
import { personOf, type Person } from "../person";
import type { SignIn } from "../sealed";
import { provider, rolesClaim, webOrigin } from "../settings";

// What a sign-in asks the provider for: an ID token with the email address.
const scope = "openid email";

// The configuration that discovery found, once for the process. A discovery
// that failed is forgotten, so that the next request tries again.
let discovered: Promise<oidc.Configuration> | undefined;

function configuration(): Promise<oidc.Configuration> {
  if (discovered === undefined) {
    const { issuer, clientId, clientSecret } = provider(process.env);
    // openid-client trusts an ID token from the token endpoint because TLS
    // proves where it comes from. The signature is verified as well, with the
    // keys that the provider publishes, so that the token itself proves it.
    const found = oidc.discovery(
      issuer,
      clientId,
      clientSecret,
      clientAuthentication(clientSecret),
      { execute: [oidc.enableNonRepudiationChecks] },
    );
    discovered = found;
    found.catch(() => {
      if (discovered === found) {
        discovered = undefined;
      }
    });
  }
  return discovered;
}

// The address to which the provider sends a person back: from WEB_ORIGIN,
// never from the Host header of a request.
function callbackUrl(): URL {
  return new URL(callbackPath, webOrigin(process.env));
}

/**
 * The URL of the provider that signs a person in, and the state that the
 * sign-in must keep until the person comes back: the code verifier of PKCE
 * (S256), the state, and the nonce.
 */
export async function signInAt(returnTo: string): Promise<{ url: URL; signIn: SignIn }> {
  const config = await configuration();
  const signIn: SignIn = {
    verifier: oidc.randomPKCECodeVerifier(),
    state: oidc.randomState(),
    nonce: oidc.randomNonce(),
    returnTo,
  };
  const url = oidc.buildAuthorizationUrl(config, {
    redirect_uri: callbackUrl().href,
    scope,
    code_challenge: await oidc.calculatePKCECodeChallenge(signIn.verifier),
    code_challenge_method: "S256",
    state: signIn.state,
    nonce: signIn.nonce,
  });
  return { url, signIn };
}

/**
 * The person whom the provider signed in, from the answer that it sent the
 * person back with (`search`, the query of the callback): it checks the
 * state, exchanges the code with the verifier of PKCE, and verifies the ID
 * token and its nonce. Undefined when any of that fails, when the provider
 * answered with an error, or when the ID token names no `sub` or no `email`.
 * The tokens of the provider go no further.
 */
export async function signedIn(search: string, signIn: SignIn): Promise<Person | undefined> {
  const roles = rolesClaim(process.env);
  const config = await configuration();
  const answer = new URL(`${callbackPath}${search}`, webOrigin(process.env));
  try {
    const tokens = await oidc.authorizationCodeGrant(config, answer, {
      pkceCodeVerifier: signIn.verifier,
      expectedState: signIn.state,
      expectedNonce: signIn.nonce,
      idTokenExpected: true,
    });
    const claims = tokens.claims();
    return claims === undefined ? undefined : personOf(claims, roles);
  } catch (cause) {
    // For the operators; the person sees that signing in failed, and nothing
    // of what the provider sent.
    console.error(`sign-in: ${cause instanceof Error ? cause.message : String(cause)}`);
    return undefined;
  }
}

/**
 * Where a person goes to sign out at the provider too. OIDC_SIGN_OUT_URL,
 * when it is set, as it is: a provider whose end_session_endpoint takes
 * other parameters than those of OpenID Connect gets the whole URL from the
 * environment, and nothing here names them. Otherwise the end_session_endpoint
 * of the discovery document, with the id of the client (openid-client adds
 * it) and the origin to come back to. Undefined when there is neither.
 */
export async function signOutAt(): Promise<URL | undefined> {
  const { signOut } = provider(process.env);
  if (signOut !== undefined) {
    return signOut;
  }
  const config = await configuration();
  if (config.serverMetadata().end_session_endpoint === undefined) {
    return undefined;
  }
  return oidc.buildEndSessionUrl(config, {
    post_logout_redirect_uri: webOrigin(process.env).origin,
  });
}
