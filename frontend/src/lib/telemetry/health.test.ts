import assert from "node:assert/strict";
import { test } from "node:test";

import { ROOT_CONTEXT, SpanKind, trace, type Attributes } from "@opentelemetry/api";
import {
  AlwaysOnSampler,
  createAlwaysRecordSampler,
  InMemorySpanExporter,
  ParentBasedSampler,
  SimpleSpanProcessor,
  TracerProvider,
  type Sampler,
} from "@opentelemetry/sdk-trace";

import { withoutHealthCheck } from "./health.ts";

// A provider with the sampler, and the names of the spans that it exports
// and of those that it records.
function provider(sampler: Sampler) {
  const exported = new InMemorySpanExporter();
  const recorded: string[] = [];
  const tracers = new TracerProvider({
    sampler,
    spanProcessors: [
      new SimpleSpanProcessor({ exporter: exported }),
      {
        onStart() {},
        onEnd(span) {
          recorded.push(span.name);
        },
        forceFlush: () => Promise.resolve(),
        shutdown: () => Promise.resolve(),
      },
    ],
  });
  return {
    tracer: tracers.getTracer("next.js"),
    exported: () => exported.getFinishedSpans().map((span) => span.name),
    recorded,
  };
}

// A request as Next.js starts its span: named after the method, with the
// path and the query in http.target.
function request(target: Attributes[string]): { kind: SpanKind; attributes: Attributes } {
  return {
    kind: SpanKind.SERVER,
    attributes: { "http.method": "GET", "http.target": target },
  };
}

test("a request of the health check makes no span, and neither does what Next.js does inside it", () => {
  const { tracer, exported, recorded } = provider(
    withoutHealthCheck(new ParentBasedSampler({ root: new AlwaysOnSampler() })),
  );
  const span = tracer.startSpan("GET", request("/healthz"));
  tracer.startSpan("render route (app) /healthz", {}, trace.setSpan(ROOT_CONTEXT, span)).end();
  span.end();
  tracer.startSpan("GET", request("/healthz?from=the-load-balancer")).end();
  assert.deepEqual(exported(), []);
  assert.deepEqual(recorded, []);
});

test("a request of the health check is not recorded for the metrics either", () => {
  const { tracer, recorded } = provider(
    withoutHealthCheck(createAlwaysRecordSampler(new AlwaysOnSampler())),
  );
  tracer.startSpan("GET /healthz", request("/healthz")).end();
  assert.deepEqual(recorded, []);
});

test("the span of loading the module of a route, started outside a request, is not recorded", () => {
  const { tracer, exported, recorded } = provider(
    withoutHealthCheck(createAlwaysRecordSampler(new AlwaysOnSampler())),
  );
  const load = { attributes: { "next.span_type": "LoadComponents.loadRouteModule" } };
  tracer.startSpan("load route module", load).end();
  assert.deepEqual(recorded, []);
  const span = tracer.startSpan("GET", request("/rooms"));
  tracer.startSpan("load route module", load, trace.setSpan(ROOT_CONTEXT, span)).end();
  tracer
    .startSpan("register instrumentation", {
      attributes: { "next.span_type": "Instrumentation.register" },
    })
    .end();
  span.end();
  assert.deepEqual(exported(), ["load route module", "register instrumentation", "GET"]);
});

test("every other request keeps its span", () => {
  const { tracer, exported } = provider(withoutHealthCheck(new AlwaysOnSampler()));
  tracer.startSpan("a page", request("/rooms")).end();
  tracer.startSpan("a longer path", request("/healthz/more")).end();
  tracer.startSpan("a path that only starts alike", request("/healthzz")).end();
  tracer.startSpan("a query that names the path", request("/rooms?next=/healthz")).end();
  tracer.startSpan("a target that is no text", request(["/healthz"])).end();
  tracer.startSpan("a span without a target").end();
  assert.deepEqual(exported(), [
    "a page",
    "a longer path",
    "a path that only starts alike",
    "a query that names the path",
    "a target that is no text",
    "a span without a target",
  ]);
});

test("the sampler says what it wraps", () => {
  assert.equal(
    String(withoutHealthCheck(new AlwaysOnSampler())),
    "WithoutHealthCheck{AlwaysOnSampler}",
  );
});
