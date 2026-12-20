// What Next.js runs when the server starts (TPL-0035).
// https://nextjs.org/docs/app/api-reference/file-conventions/instrumentation
//
// register starts OpenTelemetry before the server answers a request. The
// build does not call it. The app runs on the runtime of Node.js alone, the
// proxy too, but Next.js builds this file for the Edge runtime as well: the
// code for Node.js comes in by an import that only that runtime runs.

export async function register(): Promise<void> {
  if (process.env.NEXT_RUNTIME === "nodejs") {
    const { startTelemetry } = await import("./lib/telemetry/start");
    startTelemetry(process.env);
  }
}
