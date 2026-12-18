import assert from "node:assert/strict";
import { test } from "node:test";

import { returnPath } from "./return-path.ts";

test("returnPath keeps a path of this site, with its query", () => {
  assert.equal(returnPath("/"), "/");
  assert.equal(returnPath("/rooms/new"), "/rooms/new");
  assert.equal(returnPath("/rooms/1?date=2026-12-18"), "/rooms/1?date=2026-12-18");
  assert.equal(returnPath("/rooms/1?date=2026-12-18#booking"), "/rooms/1?date=2026-12-18#booking");
  // A scheme inside the path is a part of the path.
  assert.equal(returnPath("/http://example.com"), "/http://example.com");
  // As a browser reads it.
  assert.equal(returnPath("/rooms/../reservations"), "/reservations");
});

test("returnPath leads to the home page without a path", () => {
  assert.equal(returnPath(null), "/");
  assert.equal(returnPath(undefined), "/");
  assert.equal(returnPath(""), "/");
});

test("returnPath refuses what does not start with one slash", () => {
  for (const asked of [
    "rooms/new",
    "https://example.com/rooms",
    "javascript:alert(1)",
    " /rooms",
    "?date=2026-12-18",
  ]) {
    assert.equal(returnPath(asked), "/", asked);
  }
});

test("returnPath refuses a path that leads to another host", () => {
  for (const asked of [
    "//example.com",
    "//example.com/rooms",
    "/\\example.com",
    "/\t/example.com",
    "/\n\\example.com",
    "//",
    "/\\",
    "/\t/",
  ]) {
    assert.equal(returnPath(asked), "/", JSON.stringify(asked));
  }
});
