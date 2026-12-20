// What Next.js runs when the server starts, and for each error that it
// catches on the server (TPL-0035).
// https://nextjs.org/docs/app/api-reference/file-conventions/instrumentation
//
// register checks the settings and starts OpenTelemetry (lib/start.ts)
// before the server answers a request; a setting that is missing or wrong
// ends the process. The build does not call register, so `next build` needs
// no setting. The app runs on the runtime of Node.js alone, the proxy too,
// but Next.js builds this file for the Edge runtime as well: the code for
// Node.js comes in by an import that only that runtime runs.

import type { Instrumentation } from "next";

export async function register(): Promise<void> {
  if (process.env.NEXT_RUNTIME === "nodejs") {
    const { start } = await import("./lib/start");
    await start();
  }
}

// One line of the log for each error that no screen expects, with the digest
// that the screen for it shows (app/error.tsx), in the span of the request.
export const onRequestError: Instrumentation.onRequestError = async (error, request, context) => {
  if (process.env.NEXT_RUNTIME === "nodejs") {
    const { log } = await import("./lib/telemetry/log");
    log.unexpectedError(error, request, context);
  }
};
