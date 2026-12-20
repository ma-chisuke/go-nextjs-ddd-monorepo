// The digest of an unexpected error: the id with which Next.js names an error
// of the server, a hash of the error. In production, the screen for an
// unexpected error gets the digest instead of the message of the error, and
// the line of the log about the error holds it beside the ids of the trace
// and of the span (lib/telemetry/log.ts), so that a person who quotes the
// digest leads to the trace. An error of a component in the browser has no
// digest.
// https://nextjs.org/docs/app/api-reference/file-conventions/error#errordigest

/** The digest of an error that Next.js caught on the server; undefined for any other value. */
export function digestOf(error: unknown): string | undefined {
  const digest: unknown =
    typeof error === "object" && error !== null ? Reflect.get(error, "digest") : undefined;
  return typeof digest === "string" ? digest : undefined;
}
