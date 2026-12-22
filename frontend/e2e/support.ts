// What the scenarios share: names that no other run uses, the sign-in, the
// fields of the page in front, and the mails.
//
// The scenarios run against the local system (make e2e), and those tagged
// @deployed against an environment in AWS too (make smoke-deployed ENV=stg,
// TPL-0035). The two differ in three things, which this file alone knows:
// the address of the site, which playwright.config.ts takes from WEB_URL; the
// sign-in, at the stand-in provider of the local system or at the managed
// login of Amazon Cognito; and the mails, which Mailpit catches on the local
// system, and whose sending tools/scripts/smoke-deployed.sh finds in the log
// of the context that sent them in AWS. A scenario tagged @deployed signs in
// with signIn and waits for its mails with expectMail, and leaves what it
// makes in the environment: it makes new things of its own, as it does on the
// local system, and changes nothing that it did not make.
// init:remove:begin
// The scenarios of the sample also share a room and a booking made through
// the screens, as a person makes them.
// init:remove:end
import { randomUUID } from "node:crypto";
import { appendFileSync, readFileSync } from "node:fs";

import { expect, test, type APIRequestContext, type Locator, type Page } from "@playwright/test";

// A run against an environment in AWS (make smoke-deployed) names its user,
// which smoke-deployed.sh created for the run, of every group of the user
// pool: SMOKE_USER, its email address; SMOKE_PASSWORD_FILE, the file that
// holds its password; and SMOKE_RECORDS, the file to which expectMail adds
// the mails that the script waits for. On the local system none is set.
const deployedUser = process.env.SMOKE_USER;

/** The value of a variable that a run against AWS sets, or a failure that names it. */
function setting(name: string): string {
  const value = process.env[name];
  if (value === undefined || value === "") {
    throw new Error(`${name} is not set: run the scenarios against AWS with make smoke-deployed`);
  }
  return value;
}

/** A name or an address that no other run uses, so that scenarios never meet. */
export function unique(prefix: string): string {
  return `${prefix}-${randomUUID()}`;
}

/**
 * Signs in with the email address on the login page of the stand-in provider
 * of the local system (the service oidc of compose.yaml), which signs in
 * under any name with no password, and waits until the frontend shows the
 * person as signed in.
 */
export async function signInAs(page: Page, email: string): Promise<void> {
  await page.getByPlaceholder("Enter any user/subject").fill(email);
  await page.getByRole("button", { name: "Sign-in" }).click();
  await expect(page.getByRole("banner").getByText(email)).toBeVisible();
}

/**
 * Opens the path as a person of this scenario alone, with the email address
 * if one is given: the frontend asks the person to sign in, and shows the
 * path after the sign-in. Returns the email address of the person. Against
 * AWS the person is the user of the run, whatever address is given, and has
 * every role of the user pool.
 */
export async function signIn(
  page: Page,
  path = "/",
  email = `${unique("e2e")}@example.com`,
): Promise<string> {
  return test.step("sign in", async () => {
    await page.goto(path);
    if (deployedUser === undefined) {
      await signInAs(page, email);
      return email;
    }
    await signInAtManagedLogin(page, deployedUser);
    return deployedUser;
  });
}

/**
 * Signs in at the managed login of Amazon Cognito as the user of the run.
 * The page asks for the email address and the password, and has the button
 * "Sign in" (https://docs.aws.amazon.com/cognito/latest/developerguide/login-endpoint.html):
 * the fields are found by their labels, because the classes of the page are
 * generated and change. The user has a permanent password, a verified
 * address, and no MFA, so no other page follows; the first apply shows
 * whether the labels are these (docs/guides/deploy.md).
 *
 * The password never reaches a title, a parameter, or a log of Playwright:
 * `fill` writes what it types to the log of its call, which an error
 * prints, so the password goes in with `keyboard.insertText`, which writes
 * nothing. What Playwright writes when a test fails holds the value of every
 * field of the page (error-context.md), so a failure first takes the
 * password out of the page. playwright.config.ts records no trace against
 * AWS, and smoke-deployed.sh deletes any file of the run that holds the
 * password all the same.
 */
async function signInAtManagedLogin(page: Page, user: string): Promise<void> {
  const password = page.getByLabel(/^password$/i);
  // The step ends before the test does, so that the password leaves the page
  // while the page is still there.
  await test.step(
    "sign in at the managed login of Amazon Cognito",
    async () => {
      try {
        await page.getByLabel(/^email/i).fill(user);
        await password.click();
        await page.keyboard.insertText(readFileSync(setting("SMOKE_PASSWORD_FILE"), "utf8").trim());
        await page.getByRole("button", { name: /^sign in$/i }).click();
        await expect(page.getByRole("banner").getByText(user)).toBeVisible();
      } catch (error) {
        await forget(page, password);
        throw error;
      }
    },
    { timeout: 60_000 },
  );
}

/**
 * Empties the field of the password, or leaves the page when that fails. A
 * page that is gone holds nothing, so a failure to leave it is not an error
 * of its own: the error of the sign-in is the one to report.
 */
async function forget(page: Page, password: Locator): Promise<void> {
  try {
    if ((await password.count()) > 0) {
      await password.fill("", { timeout: 5_000 });
    }
  } catch {
    await page.goto("about:blank", { timeout: 5_000 }).catch(() => undefined);
  }
}

// init:remove:begin
/**
 * The email address of a person of the staff of this scenario alone: the
 * stand-in provider gives the role staff to a name that begins with staff
 * (compose.yaml). Only staff registers a room.
 */
export function staff(): string {
  return `staff-${unique("e2e")}@example.com`;
}

/**
 * Registers a room through the screens, open from 08:00 to 20:00 in Tokyo for
 * six people, and ends on the page of the room. The person who signed in is
 * of the staff (staff()).
 */
export async function registerRoom(page: Page, name: string): Promise<void> {
  await page.goto("/");
  await page.getByRole("link", { name: "Register a room" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Register a room" })).toBeVisible();
  await field(page, "Name").fill(name);
  await field(page, "Capacity").fill("6");
  await field(page, "Opens at").fill("08:00");
  await field(page, "Closes at").fill("20:00");
  await field(page, "Time zone").selectOption("Asia/Tokyo");
  await page.getByRole("button", { name: "Register the room" }).click();
  await expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
}

/**
 * On the page of a room, retires it in the two steps of the screen, and ends
 * on the page of the room, which says that the room is retired. The person
 * who signed in is of the staff (staff()).
 */
export async function retireRoom(page: Page): Promise<void> {
  await page.getByRole("link", { name: "Retire this room" }).click();
  await expect(page.getByText("A retirement cannot be undone", { exact: false })).toBeVisible();
  await page.getByRole("button", { name: "Retire the room" }).click();
  await expect(page.getByRole("main").getByText(/^This room was retired on /)).toBeVisible();
}

// init:remove:end
/**
 * The field with the label, on the page that a person sees. Next.js keeps the
 * page that a person came from in the document, hidden, so that going back
 * restores it as it was. A label of that page, such as "Start" when both
 * pages have a field of that name, would otherwise match next to the same
 * label of the page in front.
 */
export function field(page: Page, label: string): Locator {
  return page.getByLabel(label, { exact: true }).filter({ visible: true });
}

// init:remove:begin
/** What a person types into the booking form. The person who signed in organizes the booking. */
export interface Booking {
  start: string;
  end: string;
  attendees: number;
}

/**
 * On the page of a room, goes to the next day, so that the period lies in the
 * future whatever the time is, and submits the booking form.
 */
export async function bookTomorrow(page: Page, booking: Booking): Promise<void> {
  await page.getByRole("link", { name: "Next day" }).click();
  await expect(page).toHaveURL(/[?&]date=\d{4}-\d{2}-\d{2}/);
  await field(page, "Start").fill(booking.start);
  await field(page, "End").fill(booking.end);
  await field(page, "Attendees").fill(String(booking.attendees));
  await page.getByRole("button", { name: "Book the room" }).click();
}

// init:remove:end
// Mailpit, which catches the mail of the local system. `make e2e` passes its
// address; the default is its port in compose.yaml.
const mailpit = process.env.MAILPIT_URL ?? "http://127.0.0.1:18025";

/**
 * Where the mails come from: the bounded context that sends them, and the id
 * of the aggregate that they are about, which each line of its log about a
 * mail names (TPL-0035).
 */
export interface MailOrigin {
  context: string;
  about: string;
}

/**
 * Waits until Mailpit holds exactly these mails to the address, by what their
 * subjects say before the colon, in any order. The events travel through the
 * outbox, the event bus, and the queue, so the mail arrives a little later
 * than the screen changes.
 *
 * Against AWS the mails go to the mailbox simulator of Amazon SES, which no
 * one reads, so this adds them to the file SMOKE_RECORDS, and
 * smoke-deployed.sh waits after the scenario until the log of the context
 * names the sending of as many mails about the aggregate.
 */
export async function expectMail(
  request: APIRequestContext,
  address: string,
  subjects: string[],
  origin: MailOrigin,
): Promise<void> {
  await test.step("the mails", async () => {
    if (deployedUser !== undefined) {
      appendFileSync(
        setting("SMOKE_RECORDS"),
        `${JSON.stringify({ context: origin.context, about: origin.about, mails: subjects })}\n`,
      );
      return;
    }
    const search = `${mailpit}/api/v1/search?query=${encodeURIComponent(`to:"${address}"`)}`;
    await expect
      .poll(
        async () => {
          const response = await request.get(search);
          expect(response.ok(), `Mailpit at ${mailpit} answers`).toBe(true);
          const found = (await response.json()) as { messages: { Subject: string }[] };
          return found.messages.map((message) => message.Subject.split(":")[0]).sort();
        },
        { timeout: 60_000, message: `the mails to ${address}` },
      )
      .toEqual([...subjects].sort());
  });
}
