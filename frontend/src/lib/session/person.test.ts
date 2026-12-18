import assert from "node:assert/strict";
import { test } from "node:test";

import { isText, personOf } from "./person.ts";

const claims = { sub: "a1b2", email: "staff-1@example.com", groups: ["staff"], aud: "web" };

test("personOf takes the id, the email address, and the roles of the claim that names them", () => {
  assert.deepEqual(personOf(claims, "groups"), {
    id: "a1b2",
    email: "staff-1@example.com",
    roles: ["staff"],
  });
  assert.deepEqual(
    personOf({ ...claims, "cognito:groups": ["staff", "admin"] }, "cognito:groups"),
    {
      id: "a1b2",
      email: "staff-1@example.com",
      roles: ["staff", "admin"],
    },
  );
  assert.deepEqual(personOf({ ...claims, groups: [] }, "groups")?.roles, []);
});

test("personOf gives no roles without the claim of the roles", () => {
  assert.deepEqual(personOf(claims, "roles"), {
    id: "a1b2",
    email: "staff-1@example.com",
    roles: [],
  });
  // A claim that only the prototype of an object has is not a claim.
  assert.deepEqual(personOf(claims, "constructor")?.roles, []);
});

test("personOf names no one without sub or email", () => {
  assert.equal(personOf({ ...claims, sub: undefined }, "groups"), undefined);
  assert.equal(personOf({ ...claims, sub: "" }, "groups"), undefined);
  assert.equal(personOf({ ...claims, sub: 42 }, "groups"), undefined);
  assert.equal(personOf({ ...claims, email: undefined }, "groups"), undefined);
  assert.equal(personOf({ ...claims, email: "" }, "groups"), undefined);
  assert.equal(personOf({ ...claims, email: ["staff-1@example.com"] }, "groups"), undefined);
});

test("personOf names no one whose address the provider has not verified", () => {
  assert.equal(personOf({ ...claims, email_verified: false }, "groups"), undefined);
  assert.equal(personOf({ ...claims, email_verified: true }, "groups")?.id, "a1b2");
});

test("personOf names no one when the roles are not a list of strings", () => {
  assert.equal(personOf({ ...claims, groups: "staff" }, "groups"), undefined);
  assert.equal(personOf({ ...claims, groups: ["staff", 1] }, "groups"), undefined);
  assert.equal(personOf({ ...claims, groups: null }, "groups"), undefined);
});

test("isText accepts a string with a character at least", () => {
  assert.equal(isText("a"), true);
  assert.equal(isText(""), false);
  assert.equal(isText(undefined), false);
  assert.equal(isText(1), false);
});
