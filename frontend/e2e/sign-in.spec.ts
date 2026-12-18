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

test("a request in the background of another page does not end a sign-in that is under way", async ({
  page,
  context,
}) => {
  // A person starts a sign-in, and is at the provider.
  await page.goto("/auth/failed");
  await page.getByRole("link", { name: "Try again" }).click();
  await expect(page.getByPlaceholder(loginPage)).toBeVisible();

  // Meanwhile another page of the same browser, without a session, asks in
  // the background for a page and for the start of a sign-in, as the router
  // does when it prefetches a link. The frontend refuses both: a second
  // sign-in would replace the state of the first.
  const other = await context.newPage();
  await other.goto("/auth/failed");
  const answers = await other.evaluate(() =>
    Promise.all(
      ["/", "/auth/sign-in"].map(async (path) => {
        const response = await fetch(path);
        return { status: response.status, redirected: response.redirected };
      }),
    ),
  );
  expect(answers).toEqual([
    { status: 403, redirected: false },
    { status: 403, redirected: false },
  ]);
  await other.close();

  // The first sign-in still ends well.
  await signInAs(page, `${unique("e2e")}@example.com`);
});
