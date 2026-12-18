import assert from "node:assert/strict";
import { test } from "node:test";

import { callbackPath, cookieOptions, sessionCookie, signInCookie } from "./cookies.ts";

const ends = new Date("2026-12-18T10:00:00Z");

test("cookieOptions keeps a cookie from JavaScript and from requests of other sites", () => {
  assert.deepEqual(cookieOptions(new URL("http://127.0.0.1:13000"), "/", ends), {
    httpOnly: true,
    secure: false,
    sameSite: "lax",
    path: "/",
    expires: ends,
  });
});

test("cookieOptions sends a cookie over https alone when the site is on https", () => {
  assert.equal(cookieOptions(new URL("https://www.example.com"), "/", ends).secure, true);
  assert.equal(cookieOptions(new URL("http://www.example.com"), "/", ends).secure, false);
});

test("the cookies have names and paths of their own", () => {
  assert.equal(sessionCookie, "session");
  assert.equal(signInCookie, "sign-in");
  assert.equal(callbackPath, "/auth/callback");
  assert.equal(
    cookieOptions(new URL("http://127.0.0.1"), callbackPath, ends).path,
    "/auth/callback",
  );
});
