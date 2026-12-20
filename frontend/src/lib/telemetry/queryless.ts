// No span leaves the web server with the query or the fragment of a URL
// (TPL-0035). A query holds what a person or a provider put in it, such as
// the code and the state of /auth/callback, and the process cannot count on
// a collector to drop it: a project may send its traces elsewhere. Next.js
// writes the path of a request with its query in http.target, the URL of a
// call of fetch in http.url and in the name of its span (as `fetch GET
// <url>`), and each name again in next.span_name. So every span loses the
// query and the fragment of each URL and path in its name and in each
// attribute that is a string, as it ends and before any processor sends it.
// url.query and url.fragment, which hold nothing else, become empty.
//
// The events of a span, such as an exception that Next.js records, and the
// message of its status are not changed.

import { NoopSpanProcessor, type Span, type SpanProcessor } from "@opentelemetry/sdk-trace";
import { ATTR_URL_FRAGMENT, ATTR_URL_QUERY } from "@opentelemetry/semantic-conventions";

// A path, alone or in a URL, and the query or the fragment after it, up to
// the next white space.
const query = /(\/[^\s?#]*)[?#]\S*/g;

/** The text with each URL and path in it cut before its query or fragment. */
export function withoutQuery(text: string): string {
  return text.replace(query, "$1");
}

// Rewrites a span while it can still be written: the SDK hands each span to
// onEnding of every processor before it hands it to onEnd of any.
class WithoutQuery extends NoopSpanProcessor {
  onEnding(span: Span): void {
    span.updateName(withoutQuery(span.name));
    for (const [key, value] of Object.entries(span.attributes)) {
      if (key === ATTR_URL_QUERY || key === ATTR_URL_FRAGMENT) {
        span.setAttribute(key, "");
      } else if (typeof value === "string") {
        span.setAttribute(key, withoutQuery(value));
      }
    }
  }
}

/** The processors of the provider: the ones given, after the one that drops the queries. */
export function spanProcessors(processors: SpanProcessor[]): SpanProcessor[] {
  return [new WithoutQuery(), ...processors];
}
