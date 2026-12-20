// The settings of the telemetry of the web server (TPL-0035): the standard
// variables of OpenTelemetry, with the meaning and the defaults that the SDK
// of Go gives them in the processes of the backend
// (backend/internal/platform/telemetry). Only what the SDK of JavaScript
// does not read itself is read here; the exporters read their own variables,
// such as OTEL_EXPORTER_OTLP_HEADERS and OTEL_EXPORTER_OTLP_TIMEOUT.

import {
  AlwaysOffSampler,
  AlwaysOnSampler,
  ParentBasedSampler,
  TraceIdRatioBasedSampler,
  type Sampler,
} from "@opentelemetry/sdk-trace";

import type { Environment } from "../session/settings.ts";

/** The base URL of a collector, to which an exporter adds /v1/traces or /v1/metrics. */
export const endpointVariable = "OTEL_EXPORTER_OTLP_ENDPOINT";
/** The whole URL to which the spans go, which wins over endpointVariable. */
export const tracesEndpointVariable = "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT";
/** The whole URL to which the metrics go, which wins over endpointVariable. */
export const metricsEndpointVariable = "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT";

/**
 * Whether the environment names an address for the spans or the metrics:
 * the variable of the signal, or endpointVariable. An empty variable is not
 * set, as the SDK of Go reads it. An address that is not an absolute URL of
 * HTTP is an error: the exporter would ignore it, and send to its default
 * address instead. The error does not repeat the value, which may hold a
 * password.
 */
export function hasEndpoint(env: Environment, signal: string): boolean {
  for (const name of [signal, endpointVariable]) {
    const value = env[name];
    if (value === undefined || value === "") {
      continue;
    }
    const url = URL.parse(value);
    if (url === null || (url.protocol !== "http:" && url.protocol !== "https:")) {
      throw new Error(`${name} is not an absolute URL of HTTP, such as http://localhost:4318`);
    }
    return true;
  }
  return false;
}

/**
 * The sampler that OTEL_TRACES_SAMPLER and OTEL_TRACES_SAMPLER_ARG name, as
 * the SDK of Go reads them: parentbased_always_on without them or with a
 * name that it does not know, and a ratio of 1 without an argument or with
 * one that is not a number from 0 to 1.
 */
export function sampler(env: Environment): Sampler {
  const name = env.OTEL_TRACES_SAMPLER?.trim().toLowerCase();
  const arg = env.OTEL_TRACES_SAMPLER_ARG;
  switch (name) {
    case "always_on":
      return new AlwaysOnSampler();
    case "always_off":
      return new AlwaysOffSampler();
    case "traceidratio":
      return new TraceIdRatioBasedSampler(ratio(arg));
    case "parentbased_always_off":
      return new ParentBasedSampler({ root: new AlwaysOffSampler() });
    case "parentbased_traceidratio":
      return new ParentBasedSampler({ root: new TraceIdRatioBasedSampler(ratio(arg)) });
    default:
      return new ParentBasedSampler({ root: new AlwaysOnSampler() });
  }
}

// The share of the traces that a sampler keeps, from its argument: 1 without
// a number of 0 or more. The sampler holds a share above 1 at 1.
function ratio(arg: string | undefined): number {
  const value = arg?.trim() ? Number(arg) : Number.NaN;
  return value >= 0 ? value : 1;
}

/**
 * How often the metrics go out, and how long one export may take, in
 * milliseconds: OTEL_METRIC_EXPORT_INTERVAL, a minute by default, and
 * OTEL_METRIC_EXPORT_TIMEOUT, 30 seconds by default and at most the
 * interval. A value that is not a whole number above 0 gives the default.
 */
export function metricExport(env: Environment): { intervalMs: number; timeoutMs: number } {
  const intervalMs = milliseconds(env.OTEL_METRIC_EXPORT_INTERVAL, 60_000);
  return {
    intervalMs,
    timeoutMs: Math.min(milliseconds(env.OTEL_METRIC_EXPORT_TIMEOUT, 30_000), intervalMs),
  };
}

function milliseconds(value: string | undefined, fallback: number): number {
  const number = Number(value);
  return Number.isInteger(number) && number > 0 ? number : fallback;
}
