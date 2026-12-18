// GET /auth/callback: where the provider sends a person back with the answer
// of a sign-in (TPL-0030). With the state that /auth/sign-in kept, it checks
// the answer, exchanges the code, and takes the person from the verified ID
// token; the tokens of the provider go no further. It then starts the
// session, and returns to the page that the person asked for.
//
// When anything fails, such as a missing state, a state that does not match,
// an error of the provider, or an ID token without `sub` or `email`, the
// person sees a page that says that signing in failed, and nothing of what
// the provider sent.
import { NextResponse, type NextRequest } from "next/server";

import { signedIn } from "@/lib/session/server/provider";
import { startSession, takeSignIn } from "@/lib/session/server/session";
import { webOrigin } from "@/lib/session/settings";

export async function GET(request: NextRequest): Promise<NextResponse> {
  const signIn = await takeSignIn();
  const person = signIn && (await signedIn(request.nextUrl.search, signIn));
  const origin = webOrigin(process.env);
  if (signIn === undefined || person === undefined) {
    return NextResponse.redirect(new URL("/auth/failed", origin));
  }
  await startSession(person);
  return NextResponse.redirect(new URL(signIn.returnTo, origin));
}
