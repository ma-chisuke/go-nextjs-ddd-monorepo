import assert from "node:assert/strict";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { after, before, beforeEach, test } from "node:test";

import { context, SpanKind, trace } from "@opentelemetry/api";

import { tracedFetch } from "./client.ts";
import { installInMemory } from "./in-memory.ts";
import { withoutQuery } from "./queryless.ts";

const telemetry = installInMemory();

// A stand-in for an API, which answers each request with 204.
const api = createServer((_request, response) => {
  response.writeHead(204);
  response.end();
});
let base = "";

before(async () => {
  await new Promise<void>((resolve) => api.listen(0, "127.0.0.1", resolve));
  base = `http://127.0.0.1:${String((api.address() as AddressInfo).port)}`;
});

after(() => {
  api.close();
});

beforeEach(() => {
  telemetry.spans.reset();
});

test("each URL and path in a text loses its query and its fragment, and nothing else", () => {
  for (const [text, expected] of [
    ["/auth/callback?code=a&state=b", "/auth/callback"],
    ["/?q=x", "/"],
    ["/rooms#top", "/rooms"],
    ["/rooms?a=1?b=2", "/rooms"],
    ["/a#b?c", "/a"],
    ["http://facility:8080/rooms?limit=100", "http://facility:8080/rooms"],
    ["http://facility:8080?limit=100", "http://facility:8080"],
    ["fetch GET http://h/a?x=1", "fetch GET http://h/a"],
    ["http://h/a?x=1 and /b?y=2", "http://h/a and /b"],
    ["/rooms/[roomId]", "/rooms/[roomId]"],
    ["GET /rooms", "GET /rooms"],
    ["is this a question?", "is this a question?"],
    ["", ""],
  ] as const) {
    assert.equal(withoutQuery(text), expected, text);
  }
});

test("no span leaves with a query, in its name or in an attribute", async () => {
  const tracer = trace.getTracer("next.js");
  // A span of a request as Next.js makes one: http.target holds the path with
  // its query, and the name and the route come as the span ends.
  const request = tracer.startSpan("GET", {
    kind: SpanKind.SERVER,
    attributes: {
      "next.span_type": "BaseServer.handleRequest",
      "http.method": "GET",
      "http.target": "/auth/callback?code=secret-code&state=secret-state",
      "next.span_name": "GET",
    },
  });
  // The span of a call of fetch as Next.js makes one, which the image turns
  // off, with the attributes of the conventions for a query and a fragment.
  const url = `${base}/rooms?limit=secret-limit#secret-fragment`;
  tracer
    .startSpan(`fetch GET ${url}`, {
      kind: SpanKind.CLIENT,
      attributes: {
        "http.url": url,
        "next.span_name": `fetch GET ${url}`,
        "url.query": "limit=secret-limit",
        "url.fragment": "secret-fragment",
        "http.status_code": 204,
      },
    })
    .end();
  // A call of an API with a query, through the client of the web server.
  await context.with(trace.setSpan(context.active(), request), () =>
    tracedFetch(new Request(`${base}/rooms?limit=secret-limit`)),
  );
  request.setAttributes({
    "http.status_code": 307,
    "http.route": "/auth/callback",
    "next.span_name": "GET /auth/callback",
  });
  request.updateName("GET /auth/callback");
  request.end();

  const spans = telemetry.spans.getFinishedSpans();
  const exported = JSON.stringify(spans.map((s) => ({ name: s.name, attributes: s.attributes })));
  for (const secret of [
    "secret-code",
    "secret-state",
    "secret-limit",
    "secret-fragment",
    "?",
    "#",
  ]) {
    assert.ok(!exported.includes(secret), `${secret} in ${exported}`);
  }
  assert.deepEqual(
    spans.map((s) => [s.name, s.attributes]),
    [
      [
        `fetch GET ${base}/rooms`,
        {
          "http.url": `${base}/rooms`,
          "next.span_name": `fetch GET ${base}/rooms`,
          "url.query": "",
          "url.fragment": "",
          "http.status_code": 204,
        },
      ],
      [
        "GET",
        {
          "http.request.method": "GET",
          "server.address": "127.0.0.1",
          "server.port": Number(new URL(base).port),
          "url.full": `${base}/rooms`,
          "http.response.status_code": 204,
        },
      ],
      [
        "GET /auth/callback",
        {
          "next.span_type": "BaseServer.handleRequest",
          "http.method": "GET",
          "http.target": "/auth/callback",
          "next.span_name": "GET /auth/callback",
          "http.status_code": 307,
          "http.route": "/auth/callback",
        },
      ],
    ],
  );
});
