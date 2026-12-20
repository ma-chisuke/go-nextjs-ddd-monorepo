import "server-only";

import { unstable_rethrow } from "next/navigation";
import { connection } from "next/server";

import { isProblem, unavailable, type Result } from "@/lib/problem";
import { log } from "@/lib/telemetry/log";

/**
 * Turns one call to an API into a Result: the value of a successful answer,
 * or the problem of a failed one. An API that does not answer, or answers
 * with something that is not a problem, becomes a problem too, so a screen
 * has one way to show every failure. The log holds the cause under the id
 * of the trace of the request: one line, "a call of an API failed"
 * (lib/telemetry/log.ts).
 *
 * The call waits for a request. The data of the contexts is live, and the
 * build has no API to ask: without this, a call that fails before it reaches
 * the network would be rendered into the static page at build time.
 *
 * What Next.js throws on purpose goes on, such as the redirect to sign in of
 * a client that finds no session (clients.ts).
 */
export async function outcome<Value>(
  service: string,
  call: () => Promise<{ data?: Value; error?: unknown; response?: Response }>,
): Promise<Result<Value>> {
  await connection();
  try {
    const { data, error, response } = await call();
    if (data !== undefined) {
      return { ok: true, value: data };
    }
    if (isProblem(error)) {
      return { ok: false, problem: error };
    }
    const notProblem = new Error("the answer was not a problem (RFC 9457)");
    log.apiFailed(service, notProblem, response?.status);
    return { ok: false, problem: unavailable(service, notProblem) };
  } catch (cause) {
    unstable_rethrow(cause);
    log.apiFailed(service, cause);
    return { ok: false, problem: unavailable(service, cause) };
  }
}
