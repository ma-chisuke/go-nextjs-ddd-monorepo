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

import { SamplingDecision, type Sampler } from "@opentelemetry/sdk-trace";

import { withoutQuery } from "./queryless.ts";

// The path of src/app/healthz/route.ts.
const healthPath = "/healthz";

/** The sampler, but for a request of the health check, which it does not record. */
export function withoutHealthCheck(sampler: Sampler): Sampler {
  return {
    shouldSample(context, traceId, spanName, spanKind, attributes, links) {
      const target = attributes["http.target"];
      if (typeof target === "string" && withoutQuery(target) === healthPath) {
        return { decision: SamplingDecision.NOT_RECORD };
      }
      return sampler.shouldSample(context, traceId, spanName, spanKind, attributes, links);
    },
    toString() {
      return `WithoutHealthCheck{${sampler.toString()}}`;
    },
  };
}
