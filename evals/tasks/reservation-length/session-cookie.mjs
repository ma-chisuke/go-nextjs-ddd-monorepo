// The cookie of a session of the frontend, for the grader of the task
// reservation-length (evals/): every page asks a person to sign in
// (TPL-0030), and the grader has no provider to sign in at. The session is
// sealed by the modules of the copy itself, with the secret that the grader
// gives the frontend as SESSION_KEY_1, so the frontend opens it.
//
// Usage: node session-cookie.mjs <secret>, in the root of the copy. It prints
// the cookie as `name=value`.
import path from "node:path";
import { pathToFileURL } from "node:url";

const [secret] = process.argv.slice(2);
if (secret === undefined) {
  console.error("usage: node session-cookie.mjs <secret>");
  process.exit(2);
}

const session = (file) =>
  import(pathToFileURL(path.resolve("frontend/src/lib/session", file)).href);
const { sealSession } = await session("sealed.ts");
const { sessionCookie } = await session("cookies.ts");

const person = { id: "eval", email: "eval@example.com", roles: [] };
const sealed = await sealSession(person, [secret], new Date());
process.stdout.write(`${sessionCookie}=${sealed.value}\n`);
