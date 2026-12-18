import { expect, test } from "@playwright/test";

import { field, organizer, registerRoom, signIn, signInAs, unique } from "./support";

test("the health check answers without the APIs, and without a session", async ({ request }) => {
  const response = await request.get("/healthz", { maxRedirects: 0 });
  expect(response.status()).toBe(200);
});

test("the first screen lists the rooms of Facility", async ({ page }) => {
  await signIn(page);
  const main = page.getByRole("main");
  await expect(main.getByRole("heading", { level: 1, name: "Rooms" })).toBeVisible();
  // The list streams in from the Facility API after the static shell: either
  // rooms, or the sentence of an empty system, but never a problem.
  await expect(main.getByText("Loading the rooms…")).toHaveCount(0);
  await expect(main.getByRole("alert")).toHaveCount(0);
});

test("a form sent after the session ended changes nothing, and asks the person to sign in", async ({
  page,
  context,
}) => {
  await signIn(page, "/rooms/new");
  const room = unique("E2E room");
  await field(page, "Name").fill(room);
  await field(page, "Capacity").fill("6");
  await field(page, "Opens at").fill("08:00");
  await field(page, "Closes at").fill("20:00");
  await field(page, "Time zone").selectOption("Asia/Tokyo");

  // The session ends while the form is open, as it does an hour after the
  // sign-in. The Server Function reads the session before anything else.
  await context.clearCookies();
  await page.getByRole("button", { name: "Register the room" }).click();
  await expect(page.getByPlaceholder("Enter any user/subject")).toBeVisible();

  // No room was registered: its name, which no two rooms share, is free.
  await signInAs(page, organizer());
  await registerRoom(page, room);
});
