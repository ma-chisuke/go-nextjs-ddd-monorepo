import assert from "node:assert/strict";
import { createServer, type IncomingHttpHeaders } from "node:http";
import type { AddressInfo } from "node:net";
import { after, before, beforeEach, test } from "node:test";

import { SpanKind, SpanStatusCode, trace } from "@opentelemetry/api";
import type { HistogramMetricData } from "@opentelemetry/sdk-metrics";

import { serverPort, tracedFetch } from "./client.ts";
import { installInMemory } from "./in-memory.ts";

const telemetry = installInMemory();

// A stand-in for an API: it answers with the status that the path names,
// after a moment, and resets the connection on /reset. It keeps the headers
// of each request.
const seen: IncomingHttpHeaders[] = [];
const api = createServer((request, response) => {
  seen.push(request.headers);
  const path = request.url ?? "/";
  if (path.startsWith("/reset")) {
    request.socket.destroy();
    return;
  }
  setTimeout(() => {
    response.writeHead(Number(path.slice(1, 4)), { "content-type": "application/json" });
    response.end("{}");
  }, 50);
});
let base = "";
let port = 0;

before(async () => {
  await new Promise<void>((resolve) => api.listen(0, "127.0.0.1", resolve));
  port = (api.address() as AddressInfo).port;
  base = `http://127.0.0.1:${String(port)}`;
});

after(() => {
  api.close();
});

beforeEach(() => {
  seen.length = 0;
  telemetry.spans.reset();
});

// Runs `call` in a span that stands for the span that Next.js starts for a
// request, and returns that span.
async function inRequest(call: () => Promise<unknown>) {
  return trace
    .getTracer("next.js")
    .startActiveSpan("GET /rooms", { kind: SpanKind.SERVER }, async (span) => {
      try {
        await call();
      } catch {
        // The test reads the spans.
      }
      span.end();
      return span;
    });
}

function clientSpan() {
  const span = telemetry.spans.getFinishedSpans().find((s) => s.kind === SpanKind.CLIENT);
  assert.ok(span, "a span of the client ended");
  return span;
}

async function clientDuration() {
  const scopes = await telemetry.collect();
  const scope = scopes.find((s) => s.scope.name === "frontend/src/lib/telemetry");
  const metric = scope?.metrics.find((m) => m.descriptor.name === "http.client.request.duration");
  assert.ok(metric, "the scope of the web server records http.client.request.duration");
  return metric as HistogramMetricData;
}

test("the API sees traceparent with the trace of the request and the span of the call", async () => {
  const request = await inRequest(() => tracedFetch(new Request(`${base}/200/rooms?limit=1`)));
  const call = clientSpan();
  assert.equal(seen.length, 1);
  const traceparent = seen[0]?.traceparent;
  assert.equal(
    traceparent,
    `00-${request.spanContext().traceId}-${call.spanContext().spanId}-01`,
    "the API continues the trace of the request, as a child of the span of the call",
  );
  assert.equal(call.spanContext().traceId, request.spanContext().traceId);
  assert.equal(call.parentSpanContext?.spanId, request.spanContext().spanId);
  assert.equal(call.instrumentationScope.name, "frontend/src/lib/telemetry");
});

test("the span of a call is named and described as the conventions of HTTP say", async () => {
  await inRequest(() =>
    tracedFetch(new Request(`${base}/201/rooms?limit=1`, { method: "POST", body: "{}" })),
  );
  const call = clientSpan();
  assert.equal(call.name, "POST");
  assert.deepEqual(call.attributes, {
    "http.request.method": "POST",
    "server.address": "127.0.0.1",
    "server.port": port,
    "url.full": `${base}/201/rooms?limit=1`,
    "http.response.status_code": 201,
  });
  assert.equal(call.status.code, SpanStatusCode.UNSET);
});

test("an answer of 400 or more is an error, by its status, and comes back", async () => {
  let status = 0;
  await inRequest(async () => {
    status = (await tracedFetch(new Request(`${base}/400/rooms`))).status;
  });
  assert.equal(status, 400);
  const call = clientSpan();
  assert.equal(call.attributes["http.response.status_code"], 400);
  assert.equal(call.attributes["error.type"], "400");
  assert.equal(call.status.code, SpanStatusCode.ERROR);

  telemetry.spans.reset();
  await inRequest(() => tracedFetch(new Request(`${base}/399/rooms`)));
  assert.equal(clientSpan().attributes["error.type"], undefined);
  assert.equal(clientSpan().status.code, SpanStatusCode.UNSET);
});

test("a call that fails is an error, by the name of the error, and fails", async () => {
  let failure: unknown;
  await inRequest(async () => {
    try {
      await tracedFetch(new Request(`${base}/reset`));
    } catch (cause) {
      failure = cause;
    }
  });
  assert.ok(failure instanceof TypeError, "the failure of fetch goes on");
  const call = clientSpan();
  assert.equal(call.attributes["error.type"], "TypeError");
  assert.equal(call.attributes["http.response.status_code"], undefined);
  assert.deepEqual(call.status, { code: SpanStatusCode.ERROR, message: "fetch failed" });
});

test("a call that ends with a value that is no Error is an error of the type _OTHER", async () => {
  // A value with the name and the message of an error, which is none.
  const reason = { name: "AbortError", message: "no time left" };
  await inRequest(() =>
    tracedFetch(new Request(`${base}/200/rooms`), { signal: AbortSignal.abort(reason) }),
  );
  const call = clientSpan();
  assert.equal(call.attributes["error.type"], "_OTHER");
  assert.deepEqual(call.status, { code: SpanStatusCode.ERROR });
});

test("the duration of each call is recorded in seconds, without its path", async () => {
  const before = performance.now();
  await inRequest(() =>
    tracedFetch(new Request(`${base}/204/rooms/1?limit=1`, { method: "DELETE" })),
  );
  const elapsed = (performance.now() - before) / 1000;
  await inRequest(() => tracedFetch(new Request(`${base}/reset/rooms`)));
  const metric = await clientDuration();
  assert.equal(metric.descriptor.unit, "s");
  assert.equal(
    metric.descriptor.description,
    "The duration of the calls of the web server to the APIs.",
  );
  const answered = metric.dataPoints.find((p) => p.attributes["http.request.method"] === "DELETE");
  assert.ok(answered);
  assert.deepEqual(answered.attributes, {
    "http.request.method": "DELETE",
    "server.address": "127.0.0.1",
    "server.port": port,
    "http.response.status_code": 204,
  });
  assert.equal(answered.value.count, 1);
  // The stand-in answers after 50 milliseconds, and the call lasts no
  // longer than the test waited for it.
  const sum = answered.value.sum ?? 0;
  assert.ok(sum >= 0.04 && sum <= elapsed, `${String(sum)} seconds, of ${String(elapsed)}`);
  assert.deepEqual(
    answered.value.buckets.boundaries,
    [0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10],
  );
  const failed = metric.dataPoints.find((p) => p.attributes["error.type"] === "TypeError");
  assert.ok(failed, "a call that failed is recorded with its error.type");
  assert.equal(failed.attributes["http.response.status_code"], undefined);
});

test("the port of the server is its own, or the default of its scheme", () => {
  assert.equal(serverPort(new URL("http://facility:8080/rooms")), 8080);
  assert.equal(serverPort(new URL("http://facility/rooms")), 80);
  assert.equal(serverPort(new URL("https://facility/rooms")), 443);
  assert.equal(serverPort(new URL("https://facility:8443/rooms")), 8443);
});
