import assert from "node:assert/strict";
import { test } from "node:test";

import { digestOf } from "./digest.ts";

test("the digest of an error that Next.js caught on the server", () => {
  const error = Object.assign(new Error("An error occurred in the Server Components render."), {
    digest: "2876543210",
  });
  assert.equal(digestOf(error), "2876543210");
  assert.equal(digestOf({ digest: "1" }), "1");
});

test("any other value has no digest", () => {
  for (const [index, value] of [
    new Error("thrown in the browser"),
    Object.assign(new Error("x"), { digest: 2876543210 }),
    { digest: undefined },
    "2876543210",
    null,
    undefined,
  ].entries()) {
    assert.equal(digestOf(value), undefined, `value ${String(index)}`);
  }
});
