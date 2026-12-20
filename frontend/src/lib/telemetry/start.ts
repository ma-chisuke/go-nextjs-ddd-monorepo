// The telemetry of the web server (TPL-0035): the SDK of OpenTelemetry, which
// src/instrumentation.ts starts once, when the server starts and before it
// answers a request. This directory is the one place that imports a package
// of OpenTelemetry, beside src/instrumentation.ts, which calls it (the rule
// no-restricted-imports of eslint.config.mjs).
//
// Next.js starts a span for each request that it handles, as soon as a tracer
// provider is installed, and continues the trace that the header traceparent
// of the request names. The clients of the APIs add a span for each call,
// and carry the trace on (client.ts). The spans go with OTLP over HTTP, in
// protobuf, to the address that OTEL_EXPORTER_OTLP_ENDPOINT, or
// OTEL_EXPORTER_OTLP_TRACES_ENDPOINT for the traces alone, names, and the
// metrics to OTEL_EXPORTER_OTLP_ENDPOINT, or
// OTEL_EXPORTER_OTLP_METRICS_ENDPOINT. The other variables of the exporters,
// such as their headers and their timeout, work as the specification says,
// and so do OTEL_TRACES_SAMPLER, OTEL_TRACES_SAMPLER_ARG,
// OTEL_METRIC_EXPORT_INTERVAL, OTEL_METRIC_EXPORT_TIMEOUT, and
// OTEL_RESOURCE_ATTRIBUTES (settings.ts). The name of the service is web,
// whatever OTEL_SERVICE_NAME says, as the processes of the backend name
// themselves.
//
// Without an address, the process builds no exporter and opens no
// connection, as in the local system and the tests; its spans and their ids
// exist all the same, in its log, in its problems, and in traceparent. The
// trace goes from one process to the next in traceparent alone: no baggage
// goes along, which would carry the values of the web server into the APIs.

import { context, metrics, propagation, trace } from "@opentelemetry/api";
import { AsyncLocalStorageContextManager } from "@opentelemetry/context-async-hooks";
import { W3CTraceContextPropagator } from "@opentelemetry/core";
import { OTLPMetricExporter } from "@opentelemetry/exporter-metrics-otlp-proto";
import { OTLPTraceExporter } from "@opentelemetry/exporter-trace-otlp-proto";
import {
  defaultResource,
  detectResources,
  resourceAttributesEnvDetector,
  resourceFromAttributes,
} from "@opentelemetry/resources";
import { MeterProvider, PeriodicExportingMetricReader } from "@opentelemetry/sdk-metrics";
import {
  BatchSpanProcessor,
  createAlwaysRecordSampler,
  TracerProvider,
  type SpanProcessor,
} from "@opentelemetry/sdk-trace";
import { ATTR_SERVICE_NAME } from "@opentelemetry/semantic-conventions";

import type { Environment } from "../session/settings.ts";
import { scope, service } from "./context.ts";
import { withoutHealthCheck } from "./health.ts";
import { spanProcessors } from "./queryless.ts";
import { ServerDuration } from "./server.ts";
import {
  hasEndpoint,
  metricExport,
  metricsEndpointVariable,
  sampler,
  tracesEndpointVariable,
} from "./settings.ts";

/**
 * Installs the SDK of OpenTelemetry for the process, with the exporters that
 * the environment names. It throws when an address is not an absolute URL of
 * HTTP, and the server then does not start.
 */
export function startTelemetry(env: Environment): void {
  const sendsTraces = hasEndpoint(env, tracesEndpointVariable);
  const sendsMetrics = hasEndpoint(env, metricsEndpointVariable);
  const resource = defaultResource()
    .merge(detectResources({ detectors: [resourceAttributesEnvDetector] }))
    .merge(resourceFromAttributes({ [ATTR_SERVICE_NAME]: service }));

  context.setGlobalContextManager(new AsyncLocalStorageContextManager().enable());
  propagation.setGlobalPropagator(new W3CTraceContextPropagator());

  const exporting: SpanProcessor[] = [];
  if (sendsMetrics) {
    const { intervalMs, timeoutMs } = metricExport(env);
    // The exporter reads the variables of OTLP from the environment itself.
    const meters = new MeterProvider({
      resource,
      readers: [
        new PeriodicExportingMetricReader({
          exporter: new OTLPMetricExporter(),
          exportIntervalMillis: intervalMs,
          exportTimeoutMillis: timeoutMs,
        }),
      ],
    });
    metrics.setGlobalMeterProvider(meters);
    exporting.push(new ServerDuration(meters.getMeter(scope)));
  }
  if (sendsTraces) {
    exporting.push(new BatchSpanProcessor({ exporter: new OTLPTraceExporter() }));
  }
  trace.setGlobalTracerProvider(
    new TracerProvider({
      resource,
      // The metric of the requests comes from their spans, so every span
      // records while metrics go out; the exporter sends the sampled ones
      // alone. A request of the health check is neither recorded nor sent.
      sampler: withoutHealthCheck(
        sendsMetrics ? createAlwaysRecordSampler(sampler(env)) : sampler(env),
      ),
      spanProcessors: spanProcessors(exporting),
    }),
  );
}
