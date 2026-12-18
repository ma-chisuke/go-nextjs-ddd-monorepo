// The two cookies of sign-in (TPL-0030): the session, and the state that a
// sign-in keeps between its two requests, the redirect to the provider and
// the return from it. Both hold what sealed.ts sealed, which only the server
// can open, and JavaScript in the browser cannot read them.

/** The cookie of the session. */
export const sessionCookie = "session";

/** The cookie of the state of a sign-in, which only the return from the provider reads. */
export const signInCookie = "sign-in";

/** The path to which the provider sends a person back with the answer of a sign-in. */
export const callbackPath = "/auth/callback";

/** The attributes of a cookie, in the words of the cookies of Next.js. */
export interface CookieOptions {
  httpOnly: true;
  secure: boolean;
  sameSite: "lax";
  path: string;
  expires: Date;
}

/**
 * The attributes of a cookie for the path, which ends at `expires`. It is
 * `Secure` when the browser reaches the site over https (WEB_ORIGIN), and
 * `SameSite=Lax`, so that it goes along with the return from the provider,
 * a navigation from another site, and with no request that another site
 * sends in the background.
 */
export function cookieOptions(origin: URL, path: string, expires: Date): CookieOptions {
  return { httpOnly: true, secure: origin.protocol === "https:", sameSite: "lax", path, expires };
}
