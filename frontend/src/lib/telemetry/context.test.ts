import assert from "node:assert/strict";
import { test } from "node:test";

import { context, trace } from "@opentelemetry/api";

import { currentIds, meter, scope, service, traceId, tracer } from "./context.ts";
import { installInMemory } from "./in-memory.ts";

const telemetry = installInMemory();

test("the web server is the service web, and reports under the scope of this directory", async () => {
  assert.equal(service, "web");
  assert.equal(scope, "frontend/src/lib/telemetry");
  tracer().startSpan("a span").end();
  assert.equal(telemetry.spans.getFinishedSpans()[0]?.instrumentationScope.name, scope);
  meter().createCounter("a.counter").add(1);
  const scopes = await telemetry.collect();
  assert.deepEqual(
    scopes.map((s) => s.scope.name),
    [scope],
  );
});

test("in a span, the ids are those of the span", () => {
  tracer().startActiveSpan("a request", (span) => {
    const { traceId: trace, spanId } = span.spanContext();
    assert.deepEqual(currentIds(), { traceId: trace, spanId });
    assert.equal(traceId(), trace);
    assert.match(traceId(), /^[0-9a-f]{32}$/);
    span.end();
  });
});

test("outside a span, or in one whose ids are not valid, there are no ids", () => {
  assert.equal(currentIds(), undefined);
  assert.equal(traceId(), "00000000000000000000000000000000");
  const invalid = trace.wrapSpanContext({
    traceId: "00000000000000000000000000000000",
    spanId: "0000000000000000",
    traceFlags: 1,
  });
  context.with(trace.setSpan(context.active(), invalid), () => {
    assert.equal(currentIds(), undefined);
  });
});
