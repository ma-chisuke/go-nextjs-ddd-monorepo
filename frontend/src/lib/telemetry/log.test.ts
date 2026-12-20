import assert from "node:assert/strict";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { test } from "node:test";

import { tracedFetch } from "./client.ts";
import { tracer } from "./context.ts";
import { installInMemory } from "./in-memory.ts";
import { checkSettings } from "../settings.ts";
import { createLog, log } from "./log.ts";

installInMemory();

const at = new Date("2026-12-20T09:03:31.213Z");

// A log that keeps its lines, written at `at`.
function memoryLog() {
  const written: string[] = [];
  return {
    log: createLog(
      (text, done) => {
        written.push(text);
        done();
      },
      () => at,
    ),
    written,
    lines: () => written.map((text) => JSON.parse(text) as Record<string, unknown>),
  };
}

// Runs `write` in a span, as a request runs, and returns the ids of the span.
function inSpan(write: () => void): { traceId: string; spanId: string } {
  return tracer().startActiveSpan("GET /rooms", (span) => {
    write();
    span.end();
    return span.spanContext();
  });
}

const request = { method: "GET", path: "/rooms/1?date=2026-12-20" };
const route = { routePath: "/rooms/[roomId]" };

test("a line is one JSON object with the fixed fields first, in the order of the backend", () => {
  const memory = memoryLog();
  const ids = inSpan(() => {
    memory.log.apiFailed("Facility", new Error("fetch failed"), 502);
  });
  assert.equal(memory.written.length, 1);
  assert.match(memory.written[0] ?? "", /^\{[^\n]*\}\n$/);
  const [line] = memory.lines();
  assert.deepEqual(line, {
    time: "2026-12-20T09:03:31.213Z",
    level: "ERROR",
    msg: "a call of an API failed",
    service: "web",
    trace_id: ids.traceId,
    span_id: ids.spanId,
    api: "Facility",
    status: 502,
    error: "fetch failed",
  });
  assert.deepEqual(Object.keys(line).slice(0, 6), [
    "time",
    "level",
    "msg",
    "service",
    "trace_id",
    "span_id",
  ]);
});

test("a line outside a span has no ids, and a field without a value is left out", () => {
  const memory = memoryLog();
  memory.log.apiFailed("Reservation", new Error("The operation was aborted due to timeout"));
  assert.deepEqual(memory.lines(), [
    {
      time: "2026-12-20T09:03:31.213Z",
      level: "ERROR",
      msg: "a call of an API failed",
      service: "web",
      api: "Reservation",
      error: "The operation was aborted due to timeout",
    },
  ]);
});

test("an unexpected error has its digest, its message, the method, the path without the query, and the route", () => {
  const memory = memoryLog();
  const error = Object.assign(new Error("rendering failed"), { digest: "2876543210" });
  const ids = inSpan(() => {
    memory.log.unexpectedError(error, request, route);
  });
  assert.deepEqual(memory.lines(), [
    {
      time: "2026-12-20T09:03:31.213Z",
      level: "ERROR",
      msg: "unexpected error",
      service: "web",
      trace_id: ids.traceId,
      span_id: ids.spanId,
      digest: "2876543210",
      error: "rendering failed",
      method: "GET",
      path: "/rooms/1",
      route: "/rooms/[roomId]",
    },
  ]);
});

test("the path of a request without a query is as it came, and an empty query goes too", () => {
  const memory = memoryLog();
  memory.log.unexpectedError(new Error("x"), { method: "POST", path: "/rooms/new" }, route);
  memory.log.unexpectedError(new Error("x"), { method: "GET", path: "/?" }, route);
  assert.deepEqual(
    memory.lines().map((line) => line.path),
    ["/rooms/new", "/"],
  );
});

test("a failed sign-in is a warning with its error", () => {
  const memory = memoryLog();
  memory.log.signInFailed(new Error("unexpected JWT claim value", { cause: new Error("nonce") }));
  assert.deepEqual(memory.lines(), [
    {
      time: "2026-12-20T09:03:31.213Z",
      level: "WARN",
      msg: "sign-in failed",
      service: "web",
      error: "unexpected JWT claim value: nonce",
    },
  ]);
});

test("an error is its message and the messages of its causes, and nothing else", () => {
  const memory = memoryLog();
  const looped = new Error("outer");
  const inner = new Error("inner", { cause: looped });
  looped.cause = inner;
  for (const [cause, expected] of [
    [
      new Error("fetch failed", { cause: new Error("connect ECONNREFUSED 10.0.0.3:8080") }),
      "fetch failed: connect ECONNREFUSED 10.0.0.3:8080",
    ],
    // A cause that is no Error ends the words.
    [new Error("fetch failed", { cause: { message: "not an Error" } }), "fetch failed"],
    // A cause that comes back ends them too.
    [looped, "outer: inner"],
    ["a string", "a value that is not an Error"],
    [{ name: "Error", message: "shaped like an error" }, "a value that is not an Error"],
    [undefined, "a value that is not an Error"],
  ] as const) {
    memory.log.signInFailed(cause);
    assert.equal(memory.lines().at(-1)?.error, expected);
  }
});

test("a message that spans lines stays on one line of the log", () => {
  const memory = memoryLog();
  memory.log.signInFailed(new Error("first line\nsecond line"));
  assert.equal(memory.written[0]?.split("\n").length, 2);
  assert.equal(memory.lines()[0]?.error, "first line\nsecond line");
});

test("a server that cannot start says why, and waits until the line is out", async () => {
  let done = (): void => undefined;
  const written: string[] = [];
  const later = createLog(
    (text, written_) => {
      written.push(text);
      done = written_;
    },
    () => at,
  );
  let resolved = false;
  const out = later
    .cannotStart(new Error("SESSION_KEY_1 is not set: it holds a secret"))
    .then(() => {
      resolved = true;
    });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(resolved, false, "the line is not out yet");
  done();
  await out;
  assert.deepEqual(
    written.map((text) => JSON.parse(text) as unknown),
    [
      {
        time: "2026-12-20T09:03:31.213Z",
        level: "ERROR",
        msg: "the server cannot start",
        service: "web",
        error: "SESSION_KEY_1 is not set: it holds a secret",
      },
    ],
  );
});

test("the log of the process writes each line to standard output, at the time of the line", async () => {
  const written: string[] = [];
  const write = process.stdout.write.bind(process.stdout);
  const before = Date.now();
  // The test runner reports on standard output too: the test keeps the
  // lines of the web server, and passes the others on.
  process.stdout.write = (text: string | Uint8Array, ...rest: unknown[]) => {
    if (!String(text).includes('"service":"web"')) {
      return write(text, ...(rest as []));
    }
    written.push(String(text));
    const callback = rest.find((value) => typeof value === "function") as (() => void) | undefined;
    setImmediate(() => callback?.());
    return true;
  };
  try {
    log.signInFailed(new Error("state mismatch"));
    await log.cannotStart(new Error("WEB_ORIGIN is not set"));
  } finally {
    process.stdout.write = write;
  }
  assert.equal(written.length, 2);
  const line = JSON.parse(written[0] ?? "") as { time: string; msg: string };
  assert.equal(line.msg, "sign-in failed");
  const time = Date.parse(line.time);
  assert.ok(time >= before && time <= Date.now(), line.time);
  assert.equal((JSON.parse(written[1] ?? "") as { msg: string }).msg, "the server cannot start");
});

// No line holds a token, a key, a cookie, a header, a query, or the body of a
// request (TPL-0035), whatever the error and the request hold.
// Markers that stand for each secret, which no other text of a line holds.
const token = "marker-of-a-token";
const cookie = "session=marker-of-a-session";
const inQuery = "marker-of-a-query";
const inBody = "marker-of-a-body";
const key = "-----BEGIN PRIVATE KEY-----\nmarker-of-a-key\n-----END PRIVATE KEY-----";

function assertHoldsNoSecret(written: string[]): void {
  assert.ok(written.length > 0, "a line was written");
  const text = written.join("");
  for (const [what, secret] of [
    ["the token", token],
    ["the cookie", "marker-of-a-session"],
    ["the query", inQuery],
    ["the body", inBody],
    ["the key", "marker-of-a-key"],
  ] as const) {
    assert.ok(!text.includes(secret), `the log holds ${what}:\n${text}`);
  }
}

test("the line of an unexpected error holds no secret of the request or of the error", () => {
  const memory = memoryLog();
  const error = Object.assign(new Error("rendering failed"), {
    digest: "1",
    request: { headers: { authorization: `Bearer ${token}`, cookie } },
    body: inBody,
    key,
  });
  memory.log.unexpectedError(
    error,
    {
      method: "POST",
      path: `/rooms/new?code=${inQuery}`,
      headers: { authorization: `Bearer ${token}`, cookie },
    } as typeof request,
    route,
  );
  assertHoldsNoSecret(memory.written);
});

test("the line of a call of an API that failed holds no secret of the request", async () => {
  // A stand-in for an API that reads the request and resets the connection.
  const api = createServer((incoming) => {
    incoming.resume();
    incoming.on("end", () => incoming.socket.destroy());
  });
  await new Promise<void>((resolve) => api.listen(0, "127.0.0.1", resolve));
  const { port } = api.address() as AddressInfo;
  const memory = memoryLog();
  try {
    await tracedFetch(
      new Request(`http://127.0.0.1:${String(port)}/notes?tag=${inQuery}`, {
        method: "POST",
        headers: { authorization: `Bearer ${token}`, cookie, "content-type": "application/json" },
        body: JSON.stringify({ text: inBody }),
      }),
    );
    assert.fail("the call does not fail");
  } catch (cause) {
    memory.log.apiFailed("Notes", cause);
  } finally {
    api.close();
  }
  assertHoldsNoSecret(memory.written);
  assert.equal(memory.lines()[0]?.error, "fetch failed: other side closed");
});

test("the line of a failed sign-in holds no secret of the answer of the provider", () => {
  const memory = memoryLog();
  // openid-client keeps the answer of the provider in the properties of its
  // errors, and in a cause that is no Error.
  const error = Object.assign(new Error("invalid_grant"), {
    cause: { access_token: token, id_token: token },
    response: { body: inBody, headers: { "set-cookie": cookie } },
    code: inQuery,
  });
  memory.log.signInFailed(error);
  assertHoldsNoSecret(memory.written);
  assert.equal(memory.lines()[0]?.error, "invalid_grant");
});

test("the line of a server that cannot start holds no secret of the settings", async () => {
  const memory = memoryLog();
  for (const wrong of [
    { SESSION_KEY_1: "marker-of-a-session" },
    { SESSION_KEY_1: "marker-of-a-session,".repeat(2) },
    { API_TOKEN_SIGNING_KEY: key },
    {
      OIDC_CLIENT_SECRET: "",
      OIDC_CLIENT_ID: undefined,
      SESSION_KEY_1: "marker-of-a-session".repeat(2),
    },
  ]) {
    try {
      await checkSettings({
        SESSION_KEY_1: "marker-of-a-session".repeat(2),
        WEB_ORIGIN: "http://127.0.0.1:13000",
        OIDC_ISSUER_URL: "https://id.example.com",
        OIDC_CLIENT_ID: "web",
        OIDC_ROLES_CLAIM: "groups",
        API_TOKEN_SIGNING_KEY: key,
        ...wrong,
      });
      assert.fail("the settings are wrong");
    } catch (cause) {
      await memory.log.cannotStart(cause);
    }
  }
  assertHoldsNoSecret(memory.written);
  assert.equal(memory.written.length, 4);
});
