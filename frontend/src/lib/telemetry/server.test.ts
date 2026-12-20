import assert from "node:assert/strict";
import { test } from "node:test";

import { SpanKind, trace, type Attributes, type HrTime } from "@opentelemetry/api";
import type { HistogramMetricData } from "@opentelemetry/sdk-metrics";

import { installInMemory } from "./in-memory.ts";
import { knownMethod, ServerDuration } from "./server.ts";

const telemetry = installInMemory((meter) => [new ServerDuration(meter)]);

// A span as Next.js ends one: the span of a request has the type
// BaseServer.handleRequest, and the names of an older version of the
// conventions. It lasts from `start` to `end`, each as seconds and
// nanoseconds: the kit reads a number as the time since the process started
// when it is smaller than that, so a number would mean one thing or another
// by how long the test took to start.
function nextSpan(
  attributes: Attributes,
  start: HrTime = [1, 0],
  end: HrTime = [2, 250_000_000],
): void {
  const span = trace.getTracer("next.js").startSpan("GET /rooms/[roomId]", {
    kind: SpanKind.SERVER,
    startTime: start,
    attributes,
  });
  span.end(end);
}

const request = {
  "next.span_type": "BaseServer.handleRequest",
  "http.method": "GET",
  "http.target": "/rooms/0199a3e5-1111-7222-8333-444455556666?date=2026-12-20",
  "http.status_code": 200,
  "http.route": "/rooms/[roomId]",
  "next.route": "/rooms/[roomId]",
};

async function serverDuration(): Promise<HistogramMetricData | undefined> {
  const scopes = await telemetry.collect();
  return scopes
    .flatMap((scope) => scope.metrics)
    .find((metric) => metric.descriptor.name === "http.server.request.duration") as
    HistogramMetricData | undefined;
}

test("each request that Next.js handles is recorded once, in seconds, by its route and never its path", async () => {
  nextSpan(request);
  const metric = await serverDuration();
  assert.ok(metric);
  assert.equal(metric.descriptor.unit, "s");
  assert.equal(
    metric.descriptor.description,
    "The duration of the requests that the web server handles.",
  );
  assert.equal(metric.dataPoints.length, 1);
  const [point] = metric.dataPoints;
  assert.ok(point);
  assert.deepEqual(point.attributes, {
    "http.request.method": "GET",
    "url.scheme": "http",
    "http.response.status_code": 200,
    "http.route": "/rooms/[roomId]",
  });
  assert.equal(point.value.count, 1);
  assert.equal(point.value.sum, 1.25);
  assert.deepEqual(
    point.value.buckets.boundaries,
    [0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10],
  );
});

test("a request that failed is recorded with the error.type of its span", async () => {
  nextSpan({ ...request, "http.status_code": 500, "error.type": "500" }, [5, 0], [5, 300_000_000]);
  const metric = await serverDuration();
  const failed = metric?.dataPoints.find((p) => p.attributes["error.type"] === "500");
  assert.ok(failed);
  assert.equal(failed.attributes["http.response.status_code"], 500);
  assert.equal(failed.value.sum, 0.3);
});

test("a request without a route, such as a file of the build, has none in the metric", async () => {
  nextSpan({
    "next.span_type": "BaseServer.handleRequest",
    "http.method": "HEAD",
    "http.target": "/_next/static/chunk.js",
    "http.status_code": 200,
  });
  const metric = await serverDuration();
  const file = metric?.dataPoints.find((p) => p.attributes["http.request.method"] === "HEAD");
  assert.ok(file);
  assert.deepEqual(file.attributes, {
    "http.request.method": "HEAD",
    "url.scheme": "http",
    "http.response.status_code": 200,
  });
});

// How many requests the metric has counted with the route `route`, or without one.
async function counted(route?: string): Promise<number> {
  return ((await serverDuration())?.dataPoints ?? [])
    .filter((p) => p.attributes["http.route"] === route)
    .reduce((sum, p) => sum + p.value.count, 0);
}

test("a request that the proxy lets through counts once, by the span of its route", async () => {
  const routed = await counted("/rooms/[roomId]");
  const unrouted = await counted();
  const passedOn = {
    "next.span_type": "BaseServer.handleRequest",
    "http.method": "GET",
    "http.status_code": 200,
    "next.bubble": true,
  };
  nextSpan(passedOn);
  nextSpan(request);
  assert.equal(await counted("/rooms/[roomId]"), routed + 1);
  assert.equal(await counted(), unrouted);
  // A request that the proxy answers itself, such as with a redirect to
  // sign in, has one span, which passes nothing on.
  nextSpan({ ...passedOn, "next.bubble": false, "http.status_code": 307 });
  assert.equal(await counted(), unrouted + 1);
});

test("the other spans of Next.js and of the clients are no requests", async () => {
  const before = await serverDuration();
  const count = (before?.dataPoints ?? []).reduce((sum, p) => sum + p.value.count, 0);
  nextSpan({ ...request, "next.span_type": "AppRender.getBodyResult" });
  nextSpan({ "http.request.method": "GET" });
  const after = await serverDuration();
  assert.equal(
    (after?.dataPoints ?? []).reduce((sum, p) => sum + p.value.count, 0),
    count,
  );
});

test("a method that the conventions do not name is _OTHER", () => {
  for (const method of [
    "CONNECT",
    "DELETE",
    "GET",
    "HEAD",
    "OPTIONS",
    "PATCH",
    "POST",
    "PUT",
    "TRACE",
  ]) {
    assert.equal(knownMethod(method), method);
  }
  for (const method of ["get", "PROPFIND", "", undefined, 1]) {
    assert.equal(knownMethod(method), "_OTHER", String(method));
  }
});
