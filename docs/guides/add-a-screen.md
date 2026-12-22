# Add a screen

A screen of the frontend shows what the API of one bounded context gives, or composes several contexts on one page, and a form on it changes what the API holds.
The steps name the files of a context `<context>` under `frontend/src/`; [ARCHITECTURE.md](../../ARCHITECTURE.md#the-frontend) shows what each place holds.
The facility feature (`features/facility/`) is the small example: a list, a page, a form that registers a room, and the retirement of a room, which staff alone get and which asks once more before it goes. The reservation feature is the large one: a form with an idempotency key, and forms that send a version.
The models named here belong to the sample contexts of the template, Facility, Reservation, and Notification; in a repository where `make init` removed them, the `README.md` at the root says where to read them.

Next.js 16 differs from what you may know. Before you write a part, read its guide under `frontend/node_modules/next/dist/docs/app/`.

## Steps

1. Start from the API. If the screen needs an operation that the API of the context lacks, add it first ([Add an endpoint](add-an-endpoint.md)).
   The frontend lists the operations that it calls of each API, by `operationId`, in `src/lib/api/<context>.operations.yaml`, under `include-operation-ids`, in the form of `facility.operations.yaml` (TPL-0033). Add each operation that the screen calls to the list before you call it, and run `make gen`: it writes the types of the listed operations alone to `src/lib/api/<context>.gen.ts`, from the API document cut down to them. A call of an operation that the list does not name fails the type check, and a change to an operation that the frontend does not list changes nothing of the frontend.
   For the first screen of a context, add its client to `src/lib/api/server/clients.ts`, in the form of `facilityApi`, with a variable for its base URL. Give the variable to the service `web` in `compose.yaml`, and to the target `frontend-dev` in `make/frontend.mk`. The API document names `web` in `x-callers` (TPL-0033); add it in the same commit if it does not, or the API refuses the tokens of the frontend with 401.

   Check: `make check` runs `gen-check-api-ts`, which fails while the types are stale (`gen/stale`), missing (`gen/missing`), or have no list or no document (`gen/no-document`), and `lint-callers`, which fails on a module that imports the types of an API whose document does not name `web` (`callers/not-named`), on a module that imports the types of an API without a list (`callers/no-list`), and on an `operationId` of a list that the document does not have (`callers/unknown-operation`).

2. Read the data on the server, in `src/features/<context>/server/<name>.ts`. The module imports `server-only`, calls the client of the context through `outcome` from `lib/api/server/outcome.ts`, and returns a `Result`: the value of the answer, or its problem. `outcome` turns an API that does not answer into a problem too, and waits for the request, so no data of the build reaches a static page. A function that a page and its `generateMetadata` both call is wrapped in `cache` of React, as `getRoom` is, so the API is asked once.

   Check: `make check` fails on a module under `server/` that does not import `server-only` (`lint-frontend`, `no-restricted-syntax`), on a call that the API document does not allow, such as a parameter that it does not declare (`lint-frontend-types`, `TS2353`), and on a call of an operation that the list of step 1 does not name, whose path or method the types then lack (`lint-frontend-types`, `TS2345`).

3. Write the pure logic in `src/features/<context>/<name>.ts`: what a form holds and how a Server Function reads it, the request in the type that the API document gives (`components["schemas"]`), and what the screen says about each kind of problem.
   - Narrow each value of the form with `lib/input.ts`, and convert a date and a time of day in a time zone with `lib/zoned-time.ts`.
   - Tell problems apart by `problemKind`, the name of the page of the problem in `docs/problems/`. Give the kinds that a person can act on words of their own, at the field that they are about, and map the invalid parts of any other problem to fields with `problemFieldErrors`. Never parse a title or a detail (TPL-0008). Put the words of a notice through `problemNotice(problem, words)` from `lib/input.ts`, which keeps the id of the trace of the problem (TPL-0035).
   - Import nothing of Next.js, and import other modules by relative paths with the extension `.ts`, because the test runner of Node runs the file as it is.

   Test it in `<name>.test.ts` next to it, with `node:test` and `node:assert/strict`, as `registration.test.ts` does.

   Check: `make check` runs the tests (`test-frontend`), and fails on an export that nothing uses (`lint-frontend-unused`).

4. Write the Server Function in `src/features/<context>/actions.ts`, under `"use server"`. It takes the state that the form shows and the `FormData` of the submit, and returns the next state:
   - it reads the session before anything else, with `await currentPerson()` from `lib/session/server/session.ts`, which sends a person who is not signed in to sign in;
   - it reads the form with the logic of step 3, and returns the state with a message at each field that does not fit;
   - it calls the server module of step 2, and returns the state of the problem when the API refuses;
   - after a success, it goes to the next page with `redirect`, or reads the page again with `refresh` from `next/cache`;
   - after a failure that shows that the page is out of date, such as a change sent from a page read before another change, it reads the page again with `refresh` too, and returns the state with the notice. The form keeps that state while the page renders it in the same place, so a form that the change made useless shows its notice in place of its fields, as the form that books a retired room does (`features/reservation/components/booking-form.tsx`).

   Anyone can post to a Server Function, so it trusts no value of the form, and it returns a state for an expected failure instead of throwing. The proxy (`src/proxy.ts`) sends a request for a page without a session to sign in early, but it lets every post through, so the session check of the Server Function is the one that holds. It lives outside `server/`, because the form, a client component, imports it.

5. Write the components in `src/features/<context>/components/`.
   - A server component reads its data through step 2, after `await currentPerson()`, and shows a problem with `ProblemNotice` from `lib/components/`, which shows the id of the trace of the problem that a person quotes to ask for help (TPL-0035).
   - A form is a client component (`"use client"`). It calls the Server Function through `useActionState`, renders each field with `Field`, shows a message about the whole form with `ProblemNotice`, and moves the focus after a failed submit with `useFocusOnProblem`. It sets `noValidate`, because the Server Function checks every field.
   - A part that needs a role is shown to a person with the role alone. A pure function of step 3 decides it from the roles of `currentPerson()`, such as `mayRetireRooms` of `features/facility/retirement.ts`. The API decides all the same, and its refusal, forbidden, shows in the words with which the screen explains the missing part (TPL-0030).
   - An action that cannot be undone asks once more before it goes, and needs no script for it. A link opens the page again with a parameter, such as `?retire=1`, and the page renders the form that sends the action at that address alone (`features/facility/components/room-retirement.tsx`). So the second step works without JavaScript too.
   - Hidden fields carry what the Server Function needs and the person does not enter, such as the id of the room, the version of a reservation, or an Idempotency-Key. A value that must differ for each request, such as a new Idempotency-Key, is made by a server component behind `connection()`, never at build time.

   Check: `make check` fails when a client component imports a module under `server/` (`lint-frontend`, `no-restricted-syntax`).

6. Compose the page in `src/app/<route>/page.tsx`. The page renders its static parts at once, and wraps each part that reads live data in `<Suspense>` with a fallback.
   A page that shows two contexts reads each through its own feature, and hands what one gives to the other through a function in `src/app/_compose/`, as `reservationRoom` turns a room of Facility into the `Room` of Reservation.
   For an id that does not exist, call `notFound()`, and write a `not-found.tsx` next to the page. Link to a page with `Link`.
   Code of the page that calls an API itself, such as `generateMetadata` or the part in `<Suspense>`, calls `await currentPerson()` first, as the components of step 5 do. The session is request data, so it is read inside `<Suspense>` too.

   Check: `make check` fails when a feature imports another feature (`lint-frontend`, `boundaries/dependencies`), and on a link to a route that does not exist (`lint-frontend-types`). The build of the image fails when a page reads request data or uncached data outside `<Suspense>`; `make check` does not build it, and `make up` and `make e2e` do.

7. For a new page or a new form, add a scenario to `frontend/e2e/`: what a person does, from the first screen to what the change causes, with the helpers of `e2e/support.ts`. Each scenario signs in first with `signIn`, as a person of its own, and makes its own data with `unique`, such as a room and an organizer, so the scenarios run side by side. Find a field with `field`, which takes the visible one: Next.js keeps the page that a person came from in the document, hidden.
   A change to what a page that exists shows needs no scenario of its own: the unit test of its logic covers it (step 3). Change the expectation of a scenario when the scenario reads what the change touches.
   Tag a scenario `@deployed` when a deployment should prove it too: the smoke test then runs it through the site of stg after each deployment, before prd ([Deploy](deploy.md#the-smoke-test)). Such a scenario signs in with `signIn`, which signs in at the managed login there as a user of every role; waits for its mails with `expectMail`, with the context that sends them and the id of the aggregate that their lines of the log name; makes everything that it changes, such as a room of its own; and needs nothing of the local system, such as a service that it stops. Name its parts with `test.step`, so that a failure in stg names the part. What it makes stays in stg, unless the scenario removes it through the site.

   Check: `make check` fails when a change adds a `page.tsx` and adds or changes no scenario (`lint-new-pages`, `e2e/new-page`). `make e2e` runs the scenarios against the local system (Docker). A failed scenario leaves a trace and a screenshot in `.cache/playwright/results/`, and a report in `.cache/playwright/report/`.

8. Update the part on screens in the README of the context, `docs/contexts/<context>/README.md`, and its translation. Then run `make i18n-stamp`.

9. Finish:

   ```sh
   make fmt
   make check
   make e2e   # the scenarios in a browser (Docker)
   ```

## What no check reports

- A screen that reads the title or the detail of a problem to decide what to do.
- A Server Function that uses a value of the form before it narrows it.
- A Server Function, or a page or a component that calls an API, that does not call `currentPerson()` first. The proxy sends a request for a page to sign in, but not a post. `signOut` in `lib/session/actions.ts` is the one Server Function that needs no session.
- A form whose operation takes an Idempotency-Key without the key of the form, or a form whose operation takes `If-Match` without the version that the page showed. The comments at the top of `features/reservation/booking.ts` and `changes.ts` describe both.
- A screen that the README of its context does not name.
- A new form on a page that exists, without a scenario: `lint-new-pages` sees new pages alone.

## Known limits

<!-- init:remove:begin -->
Two limits belong to the screens of the samples:

- The list of time zones of the form that registers a room comes from `Intl` of the server, which may differ from the time zone data of Go that Facility checks against. A room whose time zone the server of Next.js does not know shows no reservations.
- Rescheduling a reservation that has started answers `period-in-past`, the kind of a period in the past, so the screen names both causes in one message.

The others hold for every screen:

<!-- init:remove:end -->
- In a production build, a submit without JavaScript that fails, on a page with live data, answers with the streamed part of the page alone. With JavaScript, and for a submit that succeeds, the page is whole. This was found on Next.js 16.4.6, and is not reported to Next.js yet.
- A page that looks up something that does not exist answers with status 200 and the screen of `not-found.tsx`. The lookup runs inside `<Suspense>`, after the status has gone out.
- `outcome` keeps the body of an answer and drops its headers, such as `Retry-After`, so a screen cannot say how long to wait.
- The unit tests cover the modules of pure logic. The components and the Server Functions are tested in the browser only, by `make e2e`.
- The template has no design system. The CSS is plain (`app/globals.css`), with no component library, and the team that copies the template chooses one.
