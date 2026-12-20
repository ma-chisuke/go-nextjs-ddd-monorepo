// The start of the web server, on the runtime of Node.js, which register in
// src/instrumentation.ts runs before the server answers a request. It checks
// the settings that each request of a person who signed in needs
// (settings.ts), then starts OpenTelemetry (telemetry/start.ts). A setting
// that is missing or wrong ends the process with status 1, after one line of
// the log with the message of the setting: Next.js 16 would keep a server
// whose register failed alive, and answer each request with 500.

import { checkSettings } from "./settings.ts";
import { log } from "./telemetry/log.ts";
import { startTelemetry } from "./telemetry/start.ts";

/** Starts what the server needs, or ends the process. */
export async function start(): Promise<void> {
  try {
    await checkSettings(process.env);
    startTelemetry(process.env);
  } catch (cause) {
    await log.cannotStart(cause);
    process.exit(1);
  }
}
