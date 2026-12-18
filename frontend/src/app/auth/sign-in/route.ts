// GET /auth/sign-in?return=<path>: the start of a sign-in (TPL-0030). It
// keeps the state of the sign-in in a cookie of ten minutes, sealed like the
// session, and sends the person to the provider. The provider sends the
// person back to /auth/callback, which returns to the path, a path of this
// site, or to the home page.
//
// Only a request with which a person goes to a page starts a sign-in. A
// request in the background, such as a prefetch of the router, would replace
// the state of a sign-in that is under way in another page, and the answer of
// the provider to that sign-in would be refused (lib/session/navigation.ts).
import { NextResponse, type NextRequest } from "next/server";

import { isNavigation, notANavigation } from "@/lib/session/navigation";
import { returnPath } from "@/lib/session/return-path";
import { signInAt } from "@/lib/session/server/provider";
import { keepSignIn } from "@/lib/session/server/session";

export async function GET(request: NextRequest): Promise<Response> {
  if (!isNavigation(request.headers)) {
    return notANavigation();
  }
  const { url, signIn } = await signInAt(returnPath(request.nextUrl.searchParams.get("return")));
  await keepSignIn(signIn);
  return NextResponse.redirect(url);
}
