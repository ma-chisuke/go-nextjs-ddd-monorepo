import { signOut } from "./actions";
import { findCurrentPerson } from "./server/session";

/**
 * The email address of the person who signed in, and the button that signs
 * out, for the header; nothing without a session. It reads the session of
 * the request, so the layout renders it behind <Suspense>.
 */
export async function SignedIn() {
  const person = await findCurrentPerson();
  if (person === undefined) {
    return null;
  }
  return (
    <div className="signed-in">
      <span>{person.email}</span>
      <form action={signOut}>
        <button type="submit">Sign out</button>
      </form>
    </div>
  );
}
