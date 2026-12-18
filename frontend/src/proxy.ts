// The early check of sign-in (TPL-0030): a request for a page without a
// session that opens goes to sign in, and comes back to the path and the
// query that it asked for. Everything needs a session but sign-in itself
// (/auth/...), the health check (/healthz), which the load balancer and the
// container call, and the static files of the build.
//
// Only a request with which a person goes to a page is sent to sign in. A
// request in the background without a session, such as a prefetch of the
// router or a `fetch` of a script, is refused here: it shows the login page
// to nobody, and a sign-in that it started would end the one that is under
// way in another page (lib/session/navigation.ts). The router then goes to
// the page as a browser does, and that request is sent to sign in.
//
// This is not the check that holds. A Server Function is a POST to the page
// that holds its form, which this lets pass, and a matcher can miss a path:
// every page that calls an API and every Server Function reads the session
// itself (lib/session/server/session.ts). The proxy imports the pure modules
// of the session alone, which need nothing of the rendering of a page.
// https://nextjs.org/docs/app/api-reference/file-conventions/proxy
import { NextResponse, type NextRequest } from "next/server";

import { sessionCookie } from "./lib/session/cookies";
import { isNavigation, notANavigation } from "./lib/session/navigation";
import { openSession } from "./lib/session/sealed";
import { sessionSecrets, webOrigin } from "./lib/session/settings";

export async function proxy(request: NextRequest): Promise<Response> {
  if (request.method !== "GET" && request.method !== "HEAD") {
    return NextResponse.next();
  }
  const value = request.cookies.get(sessionCookie)?.value;
  const person =
    value === undefined
      ? undefined
      : await openSession(value, sessionSecrets(process.env), new Date());
  if (person !== undefined) {
    return NextResponse.next();
  }
  if (!isNavigation(request.headers)) {
    return notANavigation();
  }
  const signIn = new URL("/auth/sign-in", webOrigin(process.env));
  signIn.searchParams.set("return", request.nextUrl.pathname + request.nextUrl.search);
  return NextResponse.redirect(signIn);
}

export const config = {
  matcher: ["/((?!auth/|auth$|healthz$|_next/static/|_next/image|favicon\\.ico$).*)"],
};
