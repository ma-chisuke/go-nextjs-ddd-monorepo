import type { Metadata } from "next";

export const metadata: Metadata = { title: "Signing in failed" };

// Where /auth/callback sends a person whose sign-in failed. It says nothing
// of what the provider sent. The link starts a new sign-in. It is a plain
// link, not a <Link>: /auth/sign-in is a Route Handler, not a page, and it
// refuses the prefetch of the router, which is not a person going to a page.
export default function SignInFailedPage() {
  return (
    <>
      <h1>Signing in failed</h1>
      <p>You are not signed in. Try again, and if it fails again, come back later.</p>
      <p>
        <a href="/auth/sign-in">Try again</a>
      </p>
    </>
  );
}
