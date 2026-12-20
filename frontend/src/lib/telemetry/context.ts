// The trace of the request that the web server handles, as the other modules
// of the server see it (TPL-0035): the ids that a line of the log and a
// problem carry, and the tracer and the meter of the spans and the metrics
// that this directory reports. Next.js starts the span of each request
// itself, once start.ts has installed the SDK.

import {
  context,
  INVALID_TRACEID,
  metrics,
  trace,
  type Meter,
  type Tracer,
} from "@opentelemetry/api";

/** The name of the service of the web server, in its log, its traces, and its metrics. */
export const service = "web";

/** The instrumentation scope of the spans and the metrics that this directory reports. */
export const scope = "frontend/src/lib/telemetry";

/** The tracer of the spans that this directory starts, from the provider of the process at the time of the call. */
export function tracer(): Tracer {
  return trace.getTracer(scope);
}

/** The meter of the metrics that this directory records, from the provider of the process at the time of the call. */
export function meter(): Meter {
  return metrics.getMeter(scope);
}

/**
 * The ids of the trace and of the span of the current context, in lower case
 * hexadecimal as W3C Trace Context writes them; undefined outside a span.
 */
export function currentIds(): { traceId: string; spanId: string } | undefined {
  const span = trace.getSpanContext(context.active());
  return span !== undefined && trace.isSpanContextValid(span)
    ? { traceId: span.traceId, spanId: span.spanId }
    : undefined;
}

/**
 * The id of the trace of the current context, which a problem of the web
 * server carries as trace_id. Every request has one, because Next.js starts
 * a span for it; outside a span, it is the invalid id of 32 zeros.
 */
export function traceId(): string {
  return currentIds()?.traceId ?? INVALID_TRACEID;
}
