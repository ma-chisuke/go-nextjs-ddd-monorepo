// The session of the request, in its cookie (TPL-0030). Every page that
// calls an API and every Server Function reads the person through
// currentPerson before anything else: the proxy (src/proxy.ts) sends a person
// without a session to sign in early, and this is the check that holds,
// close to the data, also for a Server Function, which the proxy lets pass.
import "server-only";

import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { cache } from "react";

import { callbackPath, cookieOptions, sessionCookie, signInCookie } from "../cookies";
import type { Person } from "../person";
import { openSession, openSignIn, sealSession, sealSignIn, type SignIn } from "../sealed";
import { sessionSecrets, webOrigin } from "../settings";

/**
 * The person who signed in, or undefined without a session: for what shows
 * with a session and without one, such as the header. It reads the request,
 * so a page renders it behind <Suspense>. The answer is kept for the rest of
 * the request (React cache).
 */
export const findCurrentPerson = cache(async (): Promise<Person | undefined> => {
  // The cookie first: the build never gets past it, and needs no settings.
  const value = (await cookies()).get(sessionCookie)?.value;
  if (value === undefined) {
    return undefined;
  }
  return openSession(value, sessionSecrets(process.env), new Date());
});

/**
 * The person who signed in. A person without a session goes to sign in, and
 * comes back to the home page. Every page that calls an API and every Server
 * Function calls it before anything else.
 */
export async function currentPerson(): Promise<Person> {
  const person = await findCurrentPerson();
  if (person === undefined) {
    redirect("/auth/sign-in");
  }
  return person;
}

/** Starts the session of the person who signed in: a Route Handler calls it. */
export async function startSession(person: Person): Promise<void> {
  const sealed = await sealSession(person, sessionSecrets(process.env), new Date());
  (await cookies()).set(
    sessionCookie,
    sealed.value,
    cookieOptions(webOrigin(process.env), "/", sealed.ends),
  );
}

/** Ends the session: a Server Function calls it. */
export async function endSession(): Promise<void> {
  (await cookies()).delete(sessionCookie);
}

/** Keeps the state of a sign-in until the provider sends the person back. */
export async function keepSignIn(signIn: SignIn): Promise<void> {
  const sealed = await sealSignIn(signIn, sessionSecrets(process.env), new Date());
  (await cookies()).set(
    signInCookie,
    sealed.value,
    cookieOptions(webOrigin(process.env), callbackPath, sealed.ends),
  );
}

/** The state of the sign-in that the person returns from, which this ends; undefined without one. */
export async function takeSignIn(): Promise<SignIn | undefined> {
  const jar = await cookies();
  const value = jar.get(signInCookie)?.value;
  if (value === undefined) {
    return undefined;
  }
  jar.delete({ name: signInCookie, path: callbackPath });
  return openSignIn(value, sessionSecrets(process.env), new Date());
}
