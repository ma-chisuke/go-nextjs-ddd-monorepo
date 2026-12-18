// Signing in and out (TPL-0030), at the stand-in provider of the local system
// (the service oidc of compose.yaml), whose login page signs in under any
// name with no password.
import { expect, test } from "@playwright/test";

import { signInAs, unique } from "./support";

const loginPage = "Enter any user/subject";

test("a page asks a person to sign in, shows itself after the sign-in, and asks again after the sign-out", async ({
  page,
}) => {
  const email = `${unique("e2e")}@example.com`;
  await page.goto("/?from=e2e");
  await expect(page.getByPlaceholder(loginPage)).toBeVisible();

  await signInAs(page, email);
  await expect(page).toHaveURL(/\/\?from=e2e$/);
  const header = page.getByRole("banner");

  // The sign-out ends the session of the frontend and that of the provider,
  // which sends the person back to the first page: it asks again.
  await header.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByPlaceholder(loginPage)).toBeVisible();
  await page.goto("/?from=e2e");
  await expect(page.getByPlaceholder(loginPage)).toBeVisible();
});

test("an answer of the provider to a sign-in that the person did not start is refused, and the person can try again", async ({
  page,
}) => {
  // Without the cookie that the start of a sign-in sets, the frontend does
  // not take the answer, whatever it holds.
  await page.goto("/auth/callback?code=made-up&state=made-up");
  await expect(page.getByRole("heading", { level: 1, name: "Signing in failed" })).toBeVisible();
  await expect(page.getByRole("banner").getByRole("button", { name: "Sign out" })).toHaveCount(0);

  await page.getByRole("link", { name: "Try again" }).click();
  await signInAs(page, `${unique("e2e")}@example.com`);
});
