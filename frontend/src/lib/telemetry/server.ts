// The metric of the requests that the web server handles (TPL-0035):
// http.server.request.duration of the semantic conventions of OpenTelemetry,
// as each API of the backend records it. Next.js starts and ends the span of
// each request itself, as the root of its trace or as the child of the span
// that the header traceparent names, and records no metric; this processor
// of spans records the metric from that span when it ends, by the method,
// the status, and the route, never the path. start.ts makes every span
// record, sampled or not, so that the metric counts every request.
//
// A request that the proxy lets through has two such spans: the server
// passes the request on, which its span marks with next.bubble, to the
// route, whose span is a child of the first and has the route. The metric
// counts the request once, by the span that answered it.

import type { Attributes, Histogram, Meter } from "@opentelemetry/api";
import type { ReadableSpan, SpanProcessor } from "@opentelemetry/sdk-trace";
import {
  ATTR_ERROR_TYPE,
  ATTR_HTTP_REQUEST_METHOD,
  ATTR_HTTP_RESPONSE_STATUS_CODE,
  ATTR_HTTP_ROUTE,
  ATTR_URL_SCHEME,
  METRIC_HTTP_SERVER_REQUEST_DURATION,
} from "@opentelemetry/semantic-conventions";

import { durationBuckets } from "./client.ts";

/**
 * The type that Next.js gives the span of a request, with the names that it
 * gives the attributes of the span: an older version of the conventions.
 */
const requestSpan = {
  type: "BaseServer.handleRequest",
  typeAttribute: "next.span_type",
  method: "http.method",
  status: "http.status_code",
  route: "http.route",
  errorType: "error.type",
  passedOn: "next.bubble",
};

// The methods of HTTP that the conventions name; any other is _OTHER, so that
// a request with a method of its own makes no series of its own.
const knownMethods = new Set([
  "CONNECT",
  "DELETE",
  "GET",
  "HEAD",
  "OPTIONS",
  "PATCH",
  "POST",
  "PUT",
  "TRACE",
]);

/** The method of a request, as the conventions name it in a metric. */
export function knownMethod(method: unknown): string {
  return typeof method === "string" && knownMethods.has(method) ? method : "_OTHER";
}

/** Records http.server.request.duration for each request that Next.js handles. */
export class ServerDuration implements SpanProcessor {
  readonly #duration: Histogram;

  constructor(meter: Meter) {
    this.#duration = meter.createHistogram(METRIC_HTTP_SERVER_REQUEST_DURATION, {
      unit: "s",
      description: "The duration of the requests that the web server handles.",
      advice: { explicitBucketBoundaries: durationBuckets },
    });
  }

  onStart(): void {
    // The metric needs the span as it ends.
  }

  onEnd(span: ReadableSpan): void {
    const given = span.attributes;
    if (given[requestSpan.typeAttribute] !== requestSpan.type || given[requestSpan.passedOn]) {
      return;
    }
    // The server of Next.js listens with http; a load balancer in front of it
    // ends https.
    const attributes: Attributes = {
      [ATTR_HTTP_REQUEST_METHOD]: knownMethod(given[requestSpan.method]),
      [ATTR_URL_SCHEME]: "http",
    };
    // A request for a file of the build, or for a path that no route has,
    // has no route, and the metric then has none either.
    for (const [name, from] of [
      [ATTR_HTTP_RESPONSE_STATUS_CODE, requestSpan.status],
      [ATTR_HTTP_ROUTE, requestSpan.route],
      [ATTR_ERROR_TYPE, requestSpan.errorType],
    ] as const) {
      const value = given[from];
      if (value !== undefined) {
        attributes[name] = value;
      }
    }
    const [seconds, nanoseconds] = span.duration;
    this.#duration.record(seconds + nanoseconds / 1e9, attributes);
  }

  forceFlush(): Promise<void> {
    return Promise.resolve();
  }

  shutdown(): Promise<void> {
    return Promise.resolve();
  }
}
