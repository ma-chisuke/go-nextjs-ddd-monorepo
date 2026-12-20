// The log of the web server (TPL-0035): one JSON object a line on standard
// output, in the form of the lines of the backend (platform/logging), so that
// one query reads both. Each line has time, level, msg, and service, which is
// web, then trace_id and span_id when it is written in a span, then the
// fields of the line. This is the one module that writes to the console or
// to standard output (the rules no-console and no-restricted-properties of
// eslint.config.mjs), and it writes four lines: an unexpected error, a call
// of an API that brought no problem, a failed sign-in, and a server that
// cannot start.
//
// No line holds a token, a key, a cookie, a header, a query, or the body of
// a request. A line names an error by its message, and the messages of its
// causes, never by its other properties, which may hold a response or the
// request that it answered.

import { digestOf } from "../digest.ts";
import { currentIds, service } from "./context.ts";

/** The levels of the lines that the web server writes, as the backend names them. */
type Level = "WARN" | "ERROR";

/** The fields of a line after the fixed ones; a field without a value is left out. */
type Fields = Readonly<Record<string, string | number | undefined>>;

/** What onRequestError of src/instrumentation.ts knows of the request that failed. */
interface FailedRequest {
  /** The path, with the query. */
  path: string;
  method: string;
}

/** What onRequestError knows of the route that failed. */
interface FailedRoute {
  /** The route of the file of the app, such as /rooms/[roomId]. */
  routePath: string;
}

/** The lines that the web server writes. */
export interface Log {
  /**
   * A request that failed in a way that no screen expects, such as a bug:
   * level ERROR, msg "unexpected error", with digest, the digest that the
   * screen for an unexpected error shows (../digest.ts), error, method, path
   * without the query, and route.
   */
  unexpectedError(error: unknown, request: FailedRequest, route: FailedRoute): void;
  /**
   * A call of an API that brought no problem: the API did not answer, or
   * answered with something else. Level ERROR, msg "a call of an API
   * failed", with api, the name that the screen gives the API, status, when
   * an answer came, and error.
   */
  apiFailed(api: string, cause: unknown, status?: number): void;
  /** A sign-in that failed: level WARN, msg "sign-in failed", with error. */
  signInFailed(cause: unknown): void;
  /**
   * A setting that the server needs is missing or wrong, and the server
   * ends (src/instrumentation.ts): level ERROR, msg "the server cannot
   * start", with error, the message of the setting. It resolves once the
   * line is out of the process, so that the process may end.
   */
  cannotStart(cause: unknown): Promise<void>;
}

/** Writes a line, and calls `written` once the line is out of the process. */
type Write = (line: string, written: () => void) => void;

/** A log that writes each line, with its line feed, with `write`, at the time that `now` gives. */
export function createLog(write: Write, now: () => Date = () => new Date()): Log {
  const line = (level: Level, msg: string, fields: Fields): Promise<void> =>
    new Promise((resolve) => {
      const ids = currentIds();
      const record = {
        time: now().toISOString(),
        level,
        msg,
        service,
        trace_id: ids?.traceId,
        span_id: ids?.spanId,
        ...fields,
      };
      // JSON leaves out a field whose value is undefined.
      write(`${JSON.stringify(record)}\n`, resolve);
    });
  return {
    unexpectedError(error, request, route) {
      void line("ERROR", "unexpected error", {
        digest: digestOf(error),
        error: describe(error),
        method: request.method,
        path: withoutQuery(request.path),
        route: route.routePath,
      });
    },
    apiFailed(api, cause, status) {
      void line("ERROR", "a call of an API failed", { api, status, error: describe(cause) });
    },
    signInFailed(cause) {
      void line("WARN", "sign-in failed", { error: describe(cause) });
    },
    cannotStart(cause) {
      return line("ERROR", "the server cannot start", { error: describe(cause) });
    },
  };
}

/** The log of the process, on standard output. */
export const log: Log = createLog((text, written) => {
  process.stdout.write(text, () => {
    written();
  });
});

/**
 * The words of an error: its message, then the message of each error that
 * caused it, as the text of a wrapped error of Go reads.
 */
function describe(cause: unknown): string {
  const messages: string[] = [];
  const seen = new Set<unknown>();
  for (let error = cause; error instanceof Error && !seen.has(error); error = error.cause) {
    seen.add(error);
    messages.push(error.message);
  }
  return messages.length > 0 ? messages.join(": ") : "a value that is not an Error";
}

/** A path without its query. */
function withoutQuery(path: string): string {
  const query = path.indexOf("?");
  return query === -1 ? path : path.slice(0, query);
}
