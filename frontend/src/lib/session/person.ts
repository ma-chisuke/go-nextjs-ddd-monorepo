// The person who signed in, as the session holds it (TPL-0030): the id that
// the provider gives the person (`sub`), the email address, and the roles.
// No token of the provider is kept.

/** The person who signed in. */
export interface Person {
  /** The id of the person at the provider: the claim `sub` of the ID token. */
  id: string;
  email: string;
  /** The roles, such as "staff"; none for most people. */
  roles: string[];
}

/** Whether a value is a string with one character at least. */
export function isText(value: unknown): value is string {
  return typeof value === "string" && value !== "";
}

function isRoles(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((role) => typeof role === "string");
}

/**
 * The person whom the claims name: `sub`, `email`, and the roles under the
 * claim `rolesClaim`, a list of strings. A missing claim of roles means no
 * roles. Claims without `sub` or `email`, with an address that the provider
 * says it has not verified (`email_verified` is false), or with roles that
 * are not a list of strings, name no one. Claims without `email_verified`
 * leave the address to the provider, which checks it before it signs a
 * person in, or does not need to.
 */
export function personOf(
  claims: Readonly<Record<string, unknown>>,
  rolesClaim: string,
): Person | undefined {
  const { sub, email } = claims;
  const roles = Object.hasOwn(claims, rolesClaim) ? claims[rolesClaim] : [];
  if (!isText(sub) || !isText(email) || claims.email_verified === false || !isRoles(roles)) {
    return undefined;
  }
  return { id: sub, email, roles };
}
