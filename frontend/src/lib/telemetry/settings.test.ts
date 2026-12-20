import assert from "node:assert/strict";
import { test } from "node:test";

import { loggingErrorHandler, setGlobalErrorHandler } from "@opentelemetry/core";

import {
  endpointVariable,
  hasEndpoint,
  metricExport,
  metricsEndpointVariable,
  sampler,
  tracesEndpointVariable,
} from "./settings.ts";

test("the variables are the standard ones of OpenTelemetry", () => {
  assert.equal(endpointVariable, "OTEL_EXPORTER_OTLP_ENDPOINT");
  assert.equal(tracesEndpointVariable, "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT");
  assert.equal(metricsEndpointVariable, "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT");
});

test("without an address, or with an empty one, nothing goes out", () => {
  assert.equal(hasEndpoint({}, tracesEndpointVariable), false);
  assert.equal(
    hasEndpoint(
      { [tracesEndpointVariable]: "", [endpointVariable]: "", OTHER: "http://x" },
      tracesEndpointVariable,
    ),
    false,
  );
});

test("the address of the signal or the common address sends", () => {
  for (const env of [
    { [tracesEndpointVariable]: "http://collector:4318/v1/traces" },
    { [endpointVariable]: "https://collector:4318" },
    { [tracesEndpointVariable]: "", [endpointVariable]: "http://collector:4318" },
  ]) {
    assert.equal(hasEndpoint(env, tracesEndpointVariable), true, JSON.stringify(env));
  }
  // The address of another signal does not count.
  assert.equal(
    hasEndpoint({ [metricsEndpointVariable]: "http://collector:4318" }, tracesEndpointVariable),
    false,
  );
});

test("an address that is not an absolute URL of HTTP stops the start, and is not repeated", () => {
  for (const [env, name] of [
    [{ [tracesEndpointVariable]: "collector:4318" }, tracesEndpointVariable],
    [{ [tracesEndpointVariable]: "secret-password@collector" }, tracesEndpointVariable],
    [{ [endpointVariable]: "grpc://collector:4317" }, endpointVariable],
    // The address of the signal is read first, and wins.
    [
      { [tracesEndpointVariable]: "ftp://collector", [endpointVariable]: "http://collector:4318" },
      tracesEndpointVariable,
    ],
  ] as const) {
    assert.throws(
      () => hasEndpoint(env, tracesEndpointVariable),
      (error: Error) => {
        assert.equal(
          error.message,
          `${name} is not an absolute URL of HTTP, such as http://localhost:4318`,
        );
        return true;
      },
    );
  }
  // A good address of the signal hides a bad common one, as in the SDK of Go.
  assert.equal(
    hasEndpoint(
      { [tracesEndpointVariable]: "http://collector:4318", [endpointVariable]: "collector" },
      tracesEndpointVariable,
    ),
    true,
  );
});

test("the sampler follows the parent, and keeps every trace without one, by default", () => {
  const parentBasedAlwaysOn = String(sampler({ OTEL_TRACES_SAMPLER: "parentbased_always_on" }));
  assert.match(parentBasedAlwaysOn, /^ParentBased\{root=AlwaysOnSampler,/);
  for (const name of [undefined, "", "jaeger_remote", "xray"]) {
    assert.equal(String(sampler({ OTEL_TRACES_SAMPLER: name })), parentBasedAlwaysOn, name);
  }
});

test("each sampler that the specification names, as the SDK of Go reads it", () => {
  for (const [env, expected] of [
    [{ OTEL_TRACES_SAMPLER: "always_on" }, "AlwaysOnSampler"],
    [{ OTEL_TRACES_SAMPLER: " ALWAYS_OFF " }, "AlwaysOffSampler"],
    [
      { OTEL_TRACES_SAMPLER: "traceidratio", OTEL_TRACES_SAMPLER_ARG: " 0.25 " },
      "TraceIdRatioBased{0.25}",
    ],
    [{ OTEL_TRACES_SAMPLER: "traceidratio", OTEL_TRACES_SAMPLER_ARG: "0" }, "TraceIdRatioBased{0}"],
    [{ OTEL_TRACES_SAMPLER: "traceidratio", OTEL_TRACES_SAMPLER_ARG: "1" }, "TraceIdRatioBased{1}"],
    // Without an argument, or with one that is no ratio, every trace.
    [{ OTEL_TRACES_SAMPLER: "traceidratio" }, "TraceIdRatioBased{1}"],
    [{ OTEL_TRACES_SAMPLER: "traceidratio", OTEL_TRACES_SAMPLER_ARG: "" }, "TraceIdRatioBased{1}"],
    [
      { OTEL_TRACES_SAMPLER: "traceidratio", OTEL_TRACES_SAMPLER_ARG: "  " },
      "TraceIdRatioBased{1}",
    ],
    [
      { OTEL_TRACES_SAMPLER: "traceidratio", OTEL_TRACES_SAMPLER_ARG: "half" },
      "TraceIdRatioBased{1}",
    ],
    [
      { OTEL_TRACES_SAMPLER: "traceidratio", OTEL_TRACES_SAMPLER_ARG: "-0.5" },
      "TraceIdRatioBased{1}",
    ],
    [
      { OTEL_TRACES_SAMPLER: "traceidratio", OTEL_TRACES_SAMPLER_ARG: "1.5" },
      "TraceIdRatioBased{1}",
    ],
  ] as const) {
    assert.equal(String(sampler(env)), expected, JSON.stringify(env));
  }
  assert.match(
    String(sampler({ OTEL_TRACES_SAMPLER: "parentbased_always_off" })),
    /^ParentBased\{root=AlwaysOffSampler,/,
  );
  assert.match(
    String(
      sampler({ OTEL_TRACES_SAMPLER: "parentbased_traceidratio", OTEL_TRACES_SAMPLER_ARG: "0.1" }),
    ),
    /^ParentBased\{root=TraceIdRatioBased\{0\.1\},/,
  );
  // The argument of a sampler that takes none changes nothing.
  assert.equal(
    String(sampler({ OTEL_TRACES_SAMPLER: "always_on", OTEL_TRACES_SAMPLER_ARG: "0.1" })),
    "AlwaysOnSampler",
  );
});

test("the SDK takes each sampler without a complaint", () => {
  const complaints: unknown[] = [];
  setGlobalErrorHandler((error) => complaints.push(error));
  try {
    for (const name of [
      undefined,
      "always_on",
      "always_off",
      "traceidratio",
      "parentbased_always_on",
      "parentbased_always_off",
      "parentbased_traceidratio",
    ]) {
      sampler({ OTEL_TRACES_SAMPLER: name });
    }
  } finally {
    setGlobalErrorHandler(loggingErrorHandler());
  }
  assert.deepEqual(complaints, []);
});

test("the metrics go out once a minute, within 30 seconds, by default", () => {
  assert.deepEqual(metricExport({}), { intervalMs: 60_000, timeoutMs: 30_000 });
  for (const wrong of ["", "0", "-1000", "1.5", "soon"]) {
    assert.deepEqual(
      metricExport({ OTEL_METRIC_EXPORT_INTERVAL: wrong, OTEL_METRIC_EXPORT_TIMEOUT: wrong }),
      { intervalMs: 60_000, timeoutMs: 30_000 },
      wrong,
    );
  }
});

test("the interval and the timeout of the metrics, the timeout at most the interval", () => {
  assert.deepEqual(
    metricExport({ OTEL_METRIC_EXPORT_INTERVAL: "15000", OTEL_METRIC_EXPORT_TIMEOUT: "5000" }),
    { intervalMs: 15_000, timeoutMs: 5000 },
  );
  assert.deepEqual(metricExport({ OTEL_METRIC_EXPORT_INTERVAL: "1000" }), {
    intervalMs: 1000,
    timeoutMs: 1000,
  });
  assert.deepEqual(metricExport({ OTEL_METRIC_EXPORT_TIMEOUT: "1" }), {
    intervalMs: 60_000,
    timeoutMs: 1,
  });
});
