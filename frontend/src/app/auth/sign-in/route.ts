// GET /auth/sign-in?return=<path>: the start of a sign-in (TPL-0030). It
// keeps the state of the sign-in in a cookie of ten minutes, sealed like the
// session, and sends the person to the provider. The provider sends the
// person back to /auth/callback, which returns to the path, a path of this
// site, or to the home page.
import { NextResponse, type NextRequest } from "next/server";

import { returnPath } from "@/lib/session/return-path";
import { signInAt } from "@/lib/session/server/provider";
import { keepSignIn } from "@/lib/session/server/session";

export async function GET(request: NextRequest): Promise<NextResponse> {
  const { url, signIn } = await signInAt(returnPath(request.nextUrl.searchParams.get("return")));
  await keepSignIn(signIn);
  return NextResponse.redirect(url);
}
