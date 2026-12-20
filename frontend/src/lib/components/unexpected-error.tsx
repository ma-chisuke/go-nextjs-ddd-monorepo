"use client";

import { digestOf } from "@/lib/digest";

import { IdToQuote } from "./id-to-quote";

/**
 * What a person sees of a failure that no screen expects, such as a bug
 * (app/error.tsx, app/global-error.tsx). It never shows the message of the
 * error: Next.js gives the browser a message of its own for an error of the
 * server, and the digest of the error, which the screen shows to quote. The
 * line of the log about the error holds the digest beside the id of the
 * trace (lib/telemetry/log.ts). An error in the browser has no digest, and
 * the screen shows no id.
 */
export function UnexpectedError({ error, retry }: { error: unknown; retry: () => void }) {
  const digest = digestOf(error);
  return (
    <>
      <h1>Something went wrong</h1>
      <p>The page could not be shown. Try again, and if it fails again, come back later.</p>
      {digest === undefined ? null : <IdToQuote id={digest} />}
      <button
        type="button"
        onClick={() => {
          retry();
        }}
      >
        Try again
      </button>
    </>
  );
}
