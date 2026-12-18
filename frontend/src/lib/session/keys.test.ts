import assert from "node:assert/strict";
import { hkdfSync } from "node:crypto";
import { test } from "node:test";

import { deriveKey } from "./keys.ts";

const secret = "a sentence for local development and never a real secret";

test("deriveKey derives a key of 256 bits with HKDF-SHA-256, without a salt, for the purpose", async () => {
  for (const purpose of ["session", "sign-in"] as const) {
    const expected = new Uint8Array(hkdfSync("sha256", secret, new Uint8Array(), purpose, 32));
    assert.deepEqual(await deriveKey(secret, purpose), expected);
  }
});

test("deriveKey gives each purpose and each secret a key of its own", async () => {
  const session = await deriveKey(secret, "session");
  assert.equal(session.length, 32);
  assert.notDeepEqual(await deriveKey(secret, "sign-in"), session);
  assert.notDeepEqual(await deriveKey(`${secret}.`, "session"), session);
  assert.deepEqual(await deriveKey(secret, "session"), session);
});
