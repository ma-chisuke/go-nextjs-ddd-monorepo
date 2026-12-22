// The scenarios of the sample in a browser: from a screen, through the APIs
// of Facility and Reservation, to the mail that Notification sends. They are
// the first place where the screens run with JavaScript, with the Server
// Functions, and with the streamed parts of a page.
import { expect, test } from "@playwright/test";

import {
  bookTomorrow,
  expectMail,
  field,
  registerRoom,
  retireRoom,
  signIn,
  signInAs,
  staff,
  unique,
} from "./support";

// Each scenario is a person who signed in, a person of that scenario alone,
// of the staff, who registers the rooms that the scenario books, and books
// them in their own name: the organizer of a booking is the person who
// signed in.
let person: string;
test.beforeEach(async ({ page }) => {
  person = await signIn(page, "/", staff());
});

// The scenario that a deployment of stg runs too (@deployed, TPL-0035), as
// the user of the run, who has every role of the user pool. It retires its
// room as its last step, so that the list of rooms of stg does not grow with
// each run. The room and its cancelled reservation stay in the environment:
// no API removes either.
test(
  "a person registers a room, books it, reschedules, and cancels, gets the mails, and retires the room",
  { tag: "@deployed" },
  async ({ page, request }) => {
    const room = unique("E2E room");
    await test.step("register a room", async () => {
      await registerRoom(page, room);
    });

    // Book. The form books in the name of the person, and shows the address
    // to which the mails go.
    const main = page.getByRole("main");
    const reservation = await test.step("book the room", async () => {
      await expect(main.getByText(`as ${person}.`)).toBeVisible();
      await bookTomorrow(page, { start: "10:00", end: "11:00", attendees: 4 });
      await expect(page).toHaveURL(/\/reservations\/[0-9a-f-]{36}\?booked=1$/);
      await expect(page.getByText("The room is booked.")).toBeVisible();
      await expect(main.getByText("Confirmed", { exact: true })).toBeVisible();
      await expect(main.getByRole("definition").getByText("You", { exact: true })).toBeVisible();
      await expect(main.getByText(/10:00 to 11:00 \(Asia\/Tokyo\)/)).toBeVisible();
      await expect(main.getByRole("link", { name: room })).toBeVisible();
      return new URL(page.url()).pathname.split("/").at(-1) ?? "";
    });

    // Reschedule: the page sends the version that it showed (If-Match), and
    // then shows the reservation as the API has it now.
    await test.step("reschedule", async () => {
      await field(page, "Start").fill("11:00");
      await field(page, "End").fill("12:00");
      await page.getByRole("button", { name: "Reschedule" }).click();
      await expect(
        page.getByRole("status").filter({ hasText: "The reservation is rescheduled." }),
      ).toBeVisible();
      await expect(main.getByText(/11:00 to 12:00 \(Asia\/Tokyo\)/)).toBeVisible();
    });

    // Cancel, with the version after the rescheduling. The room shows the
    // reservation of that day as cancelled.
    await test.step("cancel", async () => {
      await page.getByRole("button", { name: "Cancel the reservation" }).click();
      await expect(
        page.getByRole("status").filter({ hasText: "The reservation is cancelled." }),
      ).toBeVisible();
      await expect(main.getByText("Cancelled", { exact: true })).toBeVisible();
      await expect(page.getByRole("button", { name: "Reschedule" })).toHaveCount(0);
      await expect(page.getByRole("button", { name: "Cancel the reservation" })).toHaveCount(0);
      await main.getByRole("link", { name: room }).click();
      await expect(page.getByRole("heading", { level: 1, name: room })).toBeVisible();
    });

    // Each change wrote an event of its own to the outbox of Reservation;
    // Notification turned each into a mail to the person who booked, which
    // says what happened.
    await expectMail(
      request,
      person,
      ["Reservation confirmed", "Reservation rescheduled", "Reservation cancelled"],
      { context: "notification", about: reservation },
    );

    // Retire the room, from its page, where the last step ended. Its one
    // reservation is cancelled already, so the retirement cancels nothing, and
    // no other mail follows.
    await test.step("retire the room", async () => {
      await retireRoom(page);
    });
  },
);

test("a second booking of the same period is refused in the words of the screen", async ({
  page,
}) => {
  const room = unique("E2E room");
  await registerRoom(page, room);
  const roomUrl = page.url();

  await bookTomorrow(page, { start: "13:00", end: "14:00", attendees: 2 });
  await expect(page.getByText("The room is booked.")).toBeVisible();

  // A second booking asks for a period that overlaps the first one.
  await page.goto(roomUrl);
  await bookTomorrow(page, { start: "13:30", end: "14:30", attendees: 2 });
  await expect(
    page
      .getByRole("main")
      .getByRole("alert")
      .filter({ hasText: "The room is already booked for part of this period." }),
  ).toBeVisible();
  // Nothing was booked: the person is still on the page of the room, with
  // the first reservation in the list of the day, which the person booked.
  await expect(page).toHaveURL(/\/rooms\//);
  await expect(page.getByRole("link", { name: "13:00 to 14:00" })).toBeVisible();
  await expect(page.getByRole("listitem").filter({ hasText: "13:00 to 14:00" })).toContainText(
    "booked by you",
  );
  await expect(page.getByRole("link", { name: "13:30 to 14:30" })).toHaveCount(0);
});

test("a change from a page that is out of date is refused, and the page shows the reservation as it is now", async ({
  page,
  context,
}) => {
  const room = unique("E2E room");
  await registerRoom(page, room);
  await bookTomorrow(page, { start: "15:00", end: "16:00", attendees: 3 });
  await expect(page.getByText("The room is booked.")).toBeVisible();

  // A second page of the same person opens the same reservation, and
  // reschedules it.
  const other = await context.newPage();
  await other.goto(page.url());
  await field(other, "Start").fill("16:00");
  await field(other, "End").fill("17:00");
  await other.getByRole("button", { name: "Reschedule" }).click();
  await expect(
    other.getByRole("status").filter({ hasText: "The reservation is rescheduled." }),
  ).toBeVisible();

  // The first page still shows the old period, and cancels. It sends the
  // version that it showed, the API answers 412, and nothing is cancelled.
  await page.getByRole("button", { name: "Cancel the reservation" }).click();
  const main = page.getByRole("main");
  await expect(
    main
      .getByRole("alert")
      .filter({ hasText: "Somebody changed this reservation after you opened this page." }),
  ).toBeVisible();
  await expect(main.getByText(/16:00 to 17:00 \(Asia\/Tokyo\)/)).toBeVisible();
  await expect(main.getByText("Confirmed", { exact: true })).toBeVisible();
});

test("another person cannot change a booking, and a person of the staff cancels it", async ({
  page,
  browser,
  request,
}) => {
  // The person of the staff of this scenario registers the room.
  const room = unique("E2E room");
  await registerRoom(page, room);
  const roomPath = new URL(page.url()).pathname;

  // A person without a role books it, in a browser of their own.
  const organizerContext = await browser.newContext();
  const organizerPage = await organizerContext.newPage();
  const organizer = await signIn(organizerPage, roomPath);
  await bookTomorrow(organizerPage, { start: "09:00", end: "10:00", attendees: 2 });
  await expect(organizerPage.getByText("The room is booked.")).toBeVisible();
  const reservationPath = new URL(organizerPage.url()).pathname;

  // Another person, without a role, reads the reservation in a third
  // browser. The page names no organizer and offers no form.
  const otherContext = await browser.newContext();
  const otherPage = await otherContext.newPage();
  await signIn(otherPage, reservationPath);
  const otherMain = otherPage.getByRole("main");
  await expect(otherMain.getByText("Confirmed", { exact: true })).toBeVisible();
  await expect(
    otherMain.getByRole("definition").getByText("Another person", { exact: true }),
  ).toBeVisible();
  await expect(otherMain.getByText(organizer)).toHaveCount(0);
  await expect(otherPage.getByRole("button", { name: "Reschedule" })).toHaveCount(0);
  await expect(otherPage.getByRole("button", { name: "Cancel the reservation" })).toHaveCount(0);
  await otherContext.close();

  // The API decides, not the page: the page of the organizer still shows the
  // forms when another person signs in in the same browser. The Server
  // Function sends the cancellation as that person, and the Reservation API
  // refuses it.
  const intruder = await organizerContext.newPage();
  await intruder.goto("/");
  await intruder.getByRole("banner").getByRole("button", { name: "Sign out" }).click();
  await signInAs(intruder, `${unique("e2e")}@example.com`);
  await intruder.close();
  await organizerPage.getByRole("button", { name: "Cancel the reservation" }).click();
  await expect(organizerPage.getByRole("main").getByRole("alert")).toContainText(
    "Only the organizer or staff cancels this reservation.",
  );
  await organizerContext.close();

  // The person of the staff reads the reservation of the other person: no
  // form to reschedule it, and the form to cancel it. Nothing was cancelled
  // so far.
  await page.goto(reservationPath);
  const main = page.getByRole("main");
  await expect(main.getByText("Confirmed", { exact: true })).toBeVisible();
  await expect(
    main.getByRole("definition").getByText("Another person", { exact: true }),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: "Reschedule" })).toHaveCount(0);
  await page.getByRole("button", { name: "Cancel the reservation" }).click();
  await expect(
    page.getByRole("status").filter({ hasText: "The reservation is cancelled." }),
  ).toBeVisible();
  await expect(main.getByText("Cancelled", { exact: true })).toBeVisible();

  // The mails go to the organizer, also the one about the cancellation by
  // the staff.
  await expectMail(request, organizer, ["Reservation confirmed", "Reservation cancelled"], {
    context: "notification",
    about: reservationPath.split("/").at(-1) ?? "",
  });
});

test("a form that is not filled in says so at its fields", async ({ page }) => {
  await page.goto("/rooms/new");
  await field(page, "Capacity").fill("0");
  await page.getByRole("button", { name: "Register the room" }).click();

  const name = field(page, "Name");
  await expect(name).toHaveAttribute("aria-invalid", "true");
  await expect(name).toHaveAccessibleDescription(/Enter the name of the room\./);
  await expect(field(page, "Capacity")).toHaveAccessibleDescription(
    /Enter a whole number from 1 to 1000\./,
  );
  // The focus is on the first field that is not valid, so that a person who
  // uses the keyboard or a screen reader lands on what to fix.
  await expect(name).toBeFocused();
  await expect(page).toHaveURL(/\/rooms\/new$/);
});
