// How the client of this frontend authenticates at the token endpoint of the
// provider, when it exchanges a code for the tokens (TPL-0030). A client with
// a secret sends it in the body (client_secret_post), as the client of the
// local system does. A public client, as the client in AWS is, sends its id
// alone; PKCE proves that the code is its own. This module chooses, from the
// settings, and does not leave it to openid-client, which would take an
// empty secret for none.
import * as oidc from "openid-client";

/**
 * The authentication of the client at the token endpoint: its id and its
 * secret in the body when it has a secret, and its id alone when it has
 * none.
 */
export function clientAuthentication(clientSecret: string | undefined): oidc.ClientAuth {
  return clientSecret === undefined ? oidc.None() : oidc.ClientSecretPost(clientSecret);
}
