// Which requests may start a sign-in (TPL-0030): those with which a person
// goes to a page. The state of a sign-in is one cookie, so a second start
// replaces the state of the first, and the answer of the provider to the
// first is then refused.
//
// A browser also asks for pages in the background. The router of Next.js
// prefetches the links of a page, and fetches the page of a link that a
// person follows; a script calls `fetch`; a browser prefetches a page that a
// person may go to next. None of these requests shows the login page of the
// provider to anyone, so none of them starts a sign-in. The router goes to
// the page as a browser does when its request is refused, and that request
// starts the sign-in.
//
// A browser says what a request is in the Fetch Metadata Request Headers,
// which a script cannot set. https://www.w3.org/TR/fetch-metadata/

/**
 * Whether a person goes to a page with the request: its Sec-Fetch-Mode is
 * "navigate", and its Sec-Purpose does not say that the browser prefetches
 * the page. A request without Sec-Fetch-Mode, from a browser older than the
 * header or from a client that is no browser, counts as one, since nothing
 * tells what it is.
 */
export function isNavigation(headers: Pick<Headers, "get">): boolean {
  const mode = headers.get("sec-fetch-mode");
  if (mode !== null && mode !== "navigate") {
    return false;
  }
  return headers.get("sec-purpose")?.startsWith("prefetch") !== true;
}

/**
 * The answer to a request without a session that is not a navigation: it
 * starts no sign-in, and no cache keeps it. It is 403 and not 401, which
 * would have to name a way to authenticate that a request can carry
 * (WWW-Authenticate), and the sign-in has none.
 */
export function notANavigation(): Response {
  return new Response("Signing in starts with a request for a page.\n", {
    status: 403,
    headers: { "cache-control": "no-store" },
  });
}
