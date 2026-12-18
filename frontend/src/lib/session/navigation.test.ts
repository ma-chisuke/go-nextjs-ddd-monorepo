import assert from "node:assert/strict";
import { test } from "node:test";

import { isNavigation, notANavigation } from "./navigation.ts";

test("isNavigation takes a request with which a person goes to a page", () => {
  assert.equal(isNavigation(new Headers({ "sec-fetch-mode": "navigate" })), true);
  assert.equal(
    isNavigation(new Headers({ "sec-fetch-mode": "navigate", "sec-fetch-dest": "document" })),
    true,
  );
});

test("isNavigation takes a request that does not say what it is", () => {
  // A browser older than the headers, or a client that is no browser.
  assert.equal(isNavigation(new Headers()), true);
  assert.equal(isNavigation(new Headers({ accept: "text/html" })), true);
});

test("isNavigation refuses a request of a script or of the router", () => {
  for (const mode of ["cors", "same-origin", "no-cors", "websocket", "", "Navigate"]) {
    assert.equal(isNavigation(new Headers({ "sec-fetch-mode": mode })), false, mode);
  }
});

test("isNavigation refuses a navigation that the browser prefetches", () => {
  for (const purpose of ["prefetch", "prefetch;prerender", "prefetch;anonymous-client-ip"]) {
    assert.equal(
      isNavigation(new Headers({ "sec-fetch-mode": "navigate", "sec-purpose": purpose })),
      false,
      purpose,
    );
    // Without Sec-Fetch-Mode as well.
    assert.equal(isNavigation(new Headers({ "sec-purpose": purpose })), false, purpose);
  }
});

test("isNavigation takes a navigation with another purpose", () => {
  for (const purpose of ["", "other", "not-a-prefetch"]) {
    assert.equal(
      isNavigation(new Headers({ "sec-fetch-mode": "navigate", "sec-purpose": purpose })),
      true,
      purpose,
    );
  }
});

test("isNavigation refuses a request of a script, whatever its purpose is", () => {
  assert.equal(
    isNavigation(new Headers({ "sec-fetch-mode": "cors", "sec-purpose": "other" })),
    false,
  );
});

test("notANavigation refuses, says why, and is not kept", async () => {
  const response = notANavigation();
  assert.equal(response.status, 403);
  assert.equal(response.headers.get("cache-control"), "no-store");
  assert.equal(await response.text(), "Signing in starts with a request for a page.\n");
});
