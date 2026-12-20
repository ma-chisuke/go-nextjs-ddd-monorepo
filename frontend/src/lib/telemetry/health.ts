// The health check makes no telemetry (TPL-0035), as in the backend: the
// load balancer and ECS ask every task every few seconds, and a span and a
// data point for each would cost money and bury the requests of people.
// Next.js gives the span of a request its path at the start, in http.target,
// so the sampler sees it: a request for the path of the health check is not
// recorded, and neither its span nor its duration exists.
//
// The spans that Next.js starts inside such a request follow the sampler of
// the environment. One that follows its parent, as the default and the
// sampler of an environment in AWS do, drops them too.
//
// Next.js also starts a span when it loads the module of a route, and for a
// route that it rendered at build time, as the health check is, it does so
// outside the span of the request: a trace of one span, without a path, for
// each request. Such a span without a parent belongs to no request, and is
// not recorded either. Inside a request it stays, as a child of its span.

import { trace } from "@opentelemetry/api";
import { SamplingDecision, type Sampler } from "@opentelemetry/sdk-trace";

import { withoutQuery } from "./queryless.ts";

// The path of src/app/healthz/route.ts.
const healthPath = "/healthz";

// The type that Next.js gives the span of loading the module of a route.
const loadRouteModule = "LoadComponents.loadRouteModule";

/** The sampler, but for a request of the health check, which it does not record. */
export function withoutHealthCheck(sampler: Sampler): Sampler {
  return {
    shouldSample(context, traceId, spanName, spanKind, attributes, links) {
      const target = attributes["http.target"];
      if (typeof target === "string" && withoutQuery(target) === healthPath) {
        return { decision: SamplingDecision.NOT_RECORD };
      }
      const parent = trace.getSpanContext(context);
      if (parent === undefined && attributes["next.span_type"] === loadRouteModule) {
        return { decision: SamplingDecision.NOT_RECORD };
      }
      return sampler.shouldSample(context, traceId, spanName, spanKind, attributes, links);
    },
    toString() {
      return `WithoutHealthCheck{${sampler.toString()}}`;
    },
  };
}
