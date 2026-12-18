// The early check of sign-in (TPL-0030): a request for a page without a
// session that opens goes to sign in, and comes back to the path and the
// query that it asked for. Everything needs a session but sign-in itself
// (/auth/...), the health check (/healthz), which the load balancer and the
// container call, and the static files of the build.
//
// This is not the check that holds. A Server Function is a POST to the page
// that holds its form, which this lets pass, and a matcher can miss a path:
// every page that calls an API and every Server Function reads the session
// itself (lib/session/server/session.ts). The proxy imports the pure modules
// of the session alone, which need nothing of the rendering of a page.
// https://nextjs.org/docs/app/api-reference/file-conventions/proxy
import { NextResponse, type NextRequest } from "next/server";

import { sessionCookie } from "./lib/session/cookies";
import { openSession } from "./lib/session/sealed";
import { sessionSecrets, webOrigin } from "./lib/session/settings";

export async function proxy(request: NextRequest): Promise<NextResponse> {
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
  const signIn = new URL("/auth/sign-in", webOrigin(process.env));
  signIn.searchParams.set("return", request.nextUrl.pathname + request.nextUrl.search);
  return NextResponse.redirect(signIn);
}

export const config = {
  matcher: ["/((?!auth/|auth$|healthz$|_next/static/|_next/image|favicon\\.ico$).*)"],
};
