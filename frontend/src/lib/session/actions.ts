"use server";

// Signing out, a Server Function behind the button of the header: Next.js
// takes a call of a Server Function only from a page of this origin, which a
// plain POST route would leave to its own code.
//
// It is the one Server Function that does not read the session first: a
// person whose session ended may still sign out at the provider.

import type { Route } from "next";
import { redirect } from "next/navigation";

import { signOutAt } from "./server/provider";
import { endSession } from "./server/session";

/**
 * Ends the session, then signs the person out at the provider when the
 * environment or the discovery document says where (signOutAt), and the
 * provider sends the person back to the origin; goes to the home page
 * otherwise.
 */
export async function signOut(): Promise<void> {
  await endSession();
  const provider = await signOutAt();
  // The typed routes of Next.js take a URL of another site by its scheme,
  // which the type of URL.href does not show.
  redirect((provider?.href ?? "/") as Route);
}
