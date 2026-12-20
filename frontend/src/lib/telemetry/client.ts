// The calls of the web server to the APIs, traced (TPL-0035). Each call has a
// span of the client, a child of the span of the request that makes it, and
// carries its trace to the API in the header traceparent of W3C Trace
// Context, so that the spans and the lines of the API belong to the trace of
// the request, and a problem of the API carries its id. The metric
// http.client.request.duration records each call, by its method, the server,
// and the status, without its path. The names follow the semantic
// conventions of OpenTelemetry for HTTP, as the clients of the backend do
// (telemetry.Client).
//
// Next.js would start a span of its own for each fetch, with the names of an
// older version of the conventions; the image turns it off
// (NEXT_OTEL_FETCH_DISABLED in frontend/Dockerfile).

import {
  context,
  propagation,
  SpanKind,
  SpanStatusCode,
  type Attributes,
  type TextMapSetter,
} from "@opentelemetry/api";
import {
  ATTR_ERROR_TYPE,
  ATTR_HTTP_REQUEST_METHOD,
  ATTR_HTTP_RESPONSE_STATUS_CODE,
  ATTR_SERVER_ADDRESS,
  ATTR_SERVER_PORT,
  ATTR_URL_FULL,
  METRIC_HTTP_CLIENT_REQUEST_DURATION,
} from "@opentelemetry/semantic-conventions";

import { meter, tracer } from "./context.ts";

/**
 * The bounds of the buckets of the histograms of durations, in seconds, as
 * the semantic conventions advise them for HTTP.
 */
export const durationBuckets = [
  0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10,
];

const headers: TextMapSetter<Headers> = {
  set(carrier, key, value) {
    carrier.set(key, value);
  },
};

/** The port of the server that a URL names: its own, or the default of its scheme. */
export function serverPort(url: URL): number {
  if (url.port !== "") {
    return Number(url.port);
  }
  return url.protocol === "https:" ? 443 : 80;
}

/**
 * fetch, with a span of the client around the call and traceparent in the
 * headers of the request. The span ends when the answer starts, or when the
 * call fails; an answer of 400 or more, or a failure, marks it as an error,
 * with the status or the name of the error in error.type.
 */
export async function tracedFetch(request: Request, init?: RequestInit): Promise<Response> {
  const url = new URL(request.url);
  const server: Attributes = {
    [ATTR_HTTP_REQUEST_METHOD]: request.method,
    [ATTR_SERVER_ADDRESS]: url.hostname,
    [ATTR_SERVER_PORT]: serverPort(url),
  };
  const duration = meter().createHistogram(METRIC_HTTP_CLIENT_REQUEST_DURATION, {
    unit: "s",
    description: "The duration of the calls of the web server to the APIs.",
    advice: { explicitBucketBoundaries: durationBuckets },
  });
  const started = performance.now();
  return tracer().startActiveSpan(
    request.method,
    // The URL without its query, which may hold what a person typed
    // (queryless.ts).
    {
      kind: SpanKind.CLIENT,
      attributes: { ...server, [ATTR_URL_FULL]: `${url.origin}${url.pathname}` },
    },
    async (span) => {
      const outcome: Attributes = {};
      try {
        propagation.inject(context.active(), request.headers, headers);
        const response = await fetch(request, init);
        outcome[ATTR_HTTP_RESPONSE_STATUS_CODE] = response.status;
        if (response.status >= 400) {
          outcome[ATTR_ERROR_TYPE] = String(response.status);
          span.setStatus({ code: SpanStatusCode.ERROR });
        }
        return response;
      } catch (cause) {
        const error = cause instanceof Error ? cause : undefined;
        outcome[ATTR_ERROR_TYPE] = error?.name ?? "_OTHER";
        span.setStatus({ code: SpanStatusCode.ERROR, message: error?.message });
        throw cause;
      } finally {
        span.setAttributes(outcome);
        span.end();
        duration.record((performance.now() - started) / 1000, { ...server, ...outcome });
      }
    },
  );
}
