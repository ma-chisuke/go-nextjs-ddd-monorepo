// The retirement of a room in a browser. A person of the staff retires a
// room from its page, and Facility takes it out of use at once: the first
// screen leaves it out, and Reservation refuses to book it. Reservation then
// cancels its reservations once its consumer has handled the event
// RoomRetired of Facility, and Notification mails each organizer.
import { expect, test } from "@playwright/test";

import {
  bookTomorrow,
  expectMail,
  field,
  registerRoom,
  signIn,
  signInAs,
  staff,
  unique,
} from "./support";

test("a person of the staff retires a room: it leaves the first screen, takes no booking, and its reservation is cancelled", async ({
  page,
  browser,
  request,
}) => {
  // The first screen lists 100 rooms in the order of their names, and the
  // runs before this one left many rooms in the local system. The name of
  // this room comes before theirs, "E2E room-…", so that it is on that list.
  await signIn(page, "/", staff());
  const room = unique("A retired room");
  await registerRoom(page, room);
  const roomPath = new URL(page.url()).pathname;
  const main = page.getByRole("main");

  // Another person, without a role, books the room for tomorrow in a browser
  // of their own. The page of the room offers that person no action to
  // retire it, and the address of the second step, typed in, says why.
  const organizerContext = await browser.newContext();
  const organizerPage = await organizerContext.newPage();
  const organizer = await signIn(organizerPage, roomPath);
  const organizerMain = organizerPage.getByRole("main");
  await expect(organizerMain.getByRole("heading", { level: 1, name: room })).toBeVisible();
  await expect(organizerMain.getByRole("button", { name: "Book the room" })).toBeVisible();
  await expect(organizerMain.getByRole("heading", { name: "Retire the room" })).toHaveCount(0);
  await expect(organizerMain.getByRole("link", { name: "Retire this room" })).toHaveCount(0);
  await organizerPage.goto(`${roomPath}?retire=1`);
  await expect(organizerMain.getByRole("alert")).toContainText("Only staff retires rooms.");
  await expect(organizerMain.getByRole("button", { name: "Retire the room" })).toHaveCount(0);
  await organizerPage.goto(roomPath);
  await bookTomorrow(organizerPage, { start: "10:00", end: "11:00", attendees: 2 });
  await expect(organizerPage.getByText("The room is booked.")).toBeVisible();
  const reservationPath = new URL(organizerPage.url()).pathname;

  // The organizer opens the room again before the retirement, and fills in
  // a second booking, which goes out after it.
  const earlier = await organizerContext.newPage();
  await earlier.goto(roomPath);
  await earlier.getByRole("link", { name: "Next day" }).click();
  await expect(earlier).toHaveURL(/[?&]date=\d{4}-\d{2}-\d{2}/);
  await field(earlier, "Start").fill("13:00");
  await field(earlier, "End").fill("14:00");
  await field(earlier, "Attendees").fill("2");

  // A second page of the staff waits at the second step, and another
  // retirement comes first.
  const second = await page.context().newPage();
  await second.goto(`${roomPath}?retire=1`);
  await expect(second.getByRole("button", { name: "Retire the room" })).toBeVisible();

  // Before the retirement, the first screen lists the room.
  await page.goto("/");
  await expect(main.getByRole("link", { name: room })).toBeVisible();

  // The person of the staff retires the room from its page. The page asks
  // once more, and says what a retirement does.
  await main.getByRole("link", { name: room }).click();
  await main.getByRole("link", { name: "Retire this room" }).click();
  await expect(page).toHaveURL(/[?&]retire=1/);
  await expect(main.getByText(/A retirement cannot be undone/)).toBeVisible();
  await expect(main.getByRole("link", { name: "Keep the room" })).toBeVisible();
  await main.getByRole("button", { name: "Retire the room" }).click();

  // The person lands on the page of the room, which says that the room is
  // retired and since when, on its clocks, and offers no form to book it and
  // no action to retire it again.
  await expect(page).toHaveURL(new RegExp(`${roomPath}$`));
  await expect(
    main.getByText(/^This room was retired on \w+ \d{1,2} \w+ \d{4}, \d{2}:\d{2} \(Asia\/Tokyo\)/),
  ).toBeVisible();
  await expect(main.getByText("This room is retired, so it takes no booking.")).toBeVisible();
  await expect(main.getByRole("button", { name: "Book the room" })).toHaveCount(0);
  await expect(main.getByRole("link", { name: "Retire this room" })).toHaveCount(0);
  await expect(main.getByRole("button", { name: "Retire the room" })).toHaveCount(0);

  // The room leaves the first screen.
  await page.goto("/");
  await expect(main.getByText("Loading the rooms…")).toHaveCount(0);
  await expect(main.getByRole("alert")).toHaveCount(0);
  await expect(main.getByRole("link", { name: room })).toHaveCount(0);

  // The second page of the staff sends its retirement: the room is retired
  // already, and the page says so in its own words, and shows since when.
  const secondMain = second.getByRole("main");
  await secondMain.getByRole("button", { name: "Retire the room" }).click();
  await expect(secondMain.getByRole("alert")).toContainText("This room was retired already.");
  await expect(secondMain.getByText(/^This room was retired on /)).toBeVisible();
  await expect(secondMain.getByRole("button", { name: "Retire the room" })).toHaveCount(0);

  // The page that the organizer opened before the retirement sends its
  // booking: Reservation refuses it, and the page says so in its own words,
  // and then shows the room as it is now.
  const earlierMain = earlier.getByRole("main");
  await earlierMain.getByRole("button", { name: "Book the room" }).click();
  await expect(earlierMain.getByRole("alert")).toContainText("This room is retired.");
  await expect(earlierMain.getByRole("alert")).toContainText("Nothing was booked");
  await expect(earlierMain.getByText(/^This room was retired on /)).toBeVisible();
  await expect(earlierMain.getByRole("button", { name: "Book the room" })).toHaveCount(0);
  await expect(earlier).toHaveURL(/\/rooms\//);

  // Reservation cancels the reservation once its consumer has handled the
  // event, a moment after the retirement: the page of the reservation then
  // shows it cancelled, with its room retired, and offers no form.
  await expect(async () => {
    await organizerPage.goto(reservationPath);
    await expect(organizerMain.getByText("Cancelled", { exact: true })).toBeVisible({
      timeout: 1_000,
    });
  }).toPass({ timeout: 60_000 });
  await expect(organizerMain.getByRole("definition").filter({ hasText: room })).toContainText(
    "(retired)",
  );
  await expect(organizerMain.getByRole("button", { name: "Cancel the reservation" })).toHaveCount(
    0,
  );
  await organizerContext.close();

  // The page of the retired room still shows the reservations of a day,
  // which are its history: the one of tomorrow, cancelled.
  await page.goto(roomPath);
  await main.getByRole("link", { name: "Next day" }).click();
  await expect(main.getByRole("listitem").filter({ hasText: "10:00 to 11:00" })).toContainText(
    "Cancelled",
  );
  await expect(main.getByRole("link", { name: "13:00 to 14:00" })).toHaveCount(0);

  // Notification mails the organizer about the cancellation, as it does for
  // a cancellation that a person asked for.
  await expectMail(request, organizer, ["Reservation confirmed", "Reservation cancelled"], {
    context: "notification",
    about: reservationPath.split("/").at(-1) ?? "",
  });
});

test("a retirement sent by a person who is no longer of the staff, or after the session ended, retires nothing", async ({
  page,
  context,
}) => {
  await signIn(page, "/", staff());
  const room = unique("E2E room");
  await registerRoom(page, room);
  const roomPath = new URL(page.url()).pathname;
  const main = page.getByRole("main");
  await main.getByRole("link", { name: "Retire this room" }).click();
  await expect(main.getByRole("button", { name: "Retire the room" })).toBeVisible();

  // Another person, without the role, signs in in the same browser while the
  // second step is open. The Server Function sends the retirement as that
  // person, and the Facility API refuses it.
  const other = await context.newPage();
  await other.goto("/");
  await other.getByRole("banner").getByRole("button", { name: "Sign out" }).click();
  await signInAs(other, `${unique("e2e")}@example.com`);
  await other.close();
  await main.getByRole("button", { name: "Retire the room" }).click();
  await expect(main.getByRole("alert")).toContainText("Only staff retires rooms.");
  await expect(main.getByRole("alert")).toContainText("needs the role staff");

  // The session ends while the second step is open, as it does an hour after
  // the sign-in. The Server Function reads the session before anything else.
  await context.clearCookies();
  await main.getByRole("button", { name: "Retire the room" }).click();
  await expect(page.getByPlaceholder("Enter any user/subject")).toBeVisible();

  // The room was not retired: its page offers the form that books it, and
  // the action that retires it.
  await signInAs(page, staff());
  await page.goto(roomPath);
  await expect(main.getByRole("heading", { level: 1, name: room })).toBeVisible();
  await expect(main.getByRole("button", { name: "Book the room" })).toBeVisible();
  await expect(main.getByRole("link", { name: "Retire this room" })).toBeVisible();
  await expect(main.getByText(/^This room was retired/)).toHaveCount(0);
});
