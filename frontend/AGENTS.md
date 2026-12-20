# AGENTS.md (frontend)

Instructions for coding agents in `frontend/`, in addition to the root [AGENTS.md](../AGENTS.md). [ARCHITECTURE.md](../ARCHITECTURE.md) is the map.

## Read the documentation of the installed Next.js first

This app runs Next.js 16 with the App Router, React 19, and TypeScript 6 (`package.json`). Next.js 16 differs from what you may know, and the app uses Cache Components, partial prefetching, and typed routes (`next.config.ts`).
Before you write code, read the guide for it under `node_modules/next/dist/docs/app/` in this directory: the documentation of the installed version. `next dev` would write a block that says so into this file; `next.config.ts` turns that off (`agentRules: false`).

## Commands

| Command | Use |
|---|---|
| `make gen` | Regenerate `src/lib/api/<context>.gen.ts`, the types of the operations that `src/lib/api/<context>.operations.yaml` lists, from `contracts/http/<context>.openapi.yaml` (Redocly CLI and openapi-typescript). |
| `make test-frontend` | Run the unit tests, `src/**/*.test.ts`, on the test runner of Node. |
| `make frontend-dev` | Run `next dev` at <http://127.0.0.1:3000> against the APIs and the stand-in provider of OpenID Connect of the local system that `make up` started. |
| `make up` | Start the local system; the frontend is at <http://127.0.0.1:13000>. |
| `make e2e` | Start the local system and run the scenarios of `e2e/` with Playwright in Chromium. Needs Docker. |

- `make check` does not run `next build`. The image builds it (`Dockerfile`), in `make up`, `make e2e`, and `make check-all`. The build fails when a page reads request data or uncached data outside `<Suspense>`.
- Procedures: [add a screen](../docs/guides/add-a-screen.md), [change an API](../docs/guides/api-changes.md), [run locally](../docs/guides/run-locally.md); skill `add-screen`.

## Where code goes in `src/`

| Code | Place |
|---|---|
| A page that composes features, and its `not-found.tsx` | `app/<route>/` |
| What one context gives, turned into what another needs | `app/_compose/` |
| The calls to the API of a context, through `outcome` | `features/<context>/server/*.ts`, which imports `server-only` |
| The Server Functions of the forms of a context | `features/<context>/actions.ts` (`"use server"`) |
| Pure logic: reading a form, the words for each kind of problem | `features/<context>/*.ts`, with `*.test.ts` next to it |
| The components of a context | `features/<context>/components/` |
| The API clients and `outcome`, the operations that the frontend calls of the API of each context, by `operationId`, problems, form input, times in a time zone, shared components; OpenTelemetry and the log, one JSON line on standard output (TPL-0035), and the check of the settings when the server starts | `lib/api/server/`, `lib/api/<context>.operations.yaml`, `lib/problem.ts`, `lib/input.ts`, `lib/zoned-time.ts`, `lib/components/`; `lib/telemetry/`, `instrumentation.ts`, `lib/settings.ts`, `lib/start.ts` |
| The token of the person that a client signs for each call of an API, with the key in `API_TOKEN_SIGNING_KEY` | `lib/api/token.ts`; `lib/api/server/clients.ts` signs with it |
| The sign-in with OpenID Connect and the session: pure logic in `lib/session/`, and `currentPerson` and the calls to the provider in `lib/session/server/` | `lib/session/`, `app/auth/`, `proxy.ts` |

A module with unit tests imports nothing of Next.js, and imports other modules by relative paths with the extension `.ts`, because Node runs it as it is.

## Rules that the checks enforce

- `boundaries/dependencies`: a feature never imports another feature, and `lib` never imports a feature; a page composes them. (TPL-0003)
- `no-restricted-syntax`: a module under `server/` imports `server-only`, and a client component imports no module under `server/`. Only the server of Next.js calls the APIs. (TPL-0014) `no-restricted-imports`: only `lib/telemetry/` and `instrumentation.ts` import a package of OpenTelemetry or a kit of a vendor of monitoring; `no-console` and `no-restricted-properties`: only `lib/telemetry/log.ts` writes to the console or to standard output. (TPL-0035)
- `gen-check-api-ts`: `src/lib/api/*.gen.ts` is what `make gen` writes. Do not edit it. (TPL-0006, TPL-0007)
- `lint-frontend-types`: a call that the API document does not allow, or a link to a route that does not exist, fails `tsc`. (TPL-0007) The frontend lists each operation that it calls of an API, by an `operationId` of the document, in `src/lib/api/<context>.operations.yaml`, and the types of the API hold those alone, so a call of an operation that the list does not name fails `tsc` too: add the operation to the list before a screen calls it, and run `make gen`. `lint-callers` checks the lists (`callers/no-list`, `callers/unknown-operation`, `callers/duplicate`). (TPL-0033)
- `lint-frontend-unused`: no file, export, or dependency that nothing uses.
- `test-frontend`, and `e2e` and `test-mutation-frontend` in `make check-all`: pure logic has unit tests that notice each change to it; what a screen does is tested in a browser. (TPL-0023)
- `lint-new-pages`: a change that adds a `page.tsx` adds or changes a scenario of `e2e/`. (TPL-0023)

## Rules that review enforces

- Every Server Function, and every page or component that calls an API, calls `await currentPerson()` from `lib/session/server/session.ts` before anything else. The proxy sends a request for a page without a session to sign in, but it lets posts through. `signOut` in `lib/session/actions.ts` is the one Server Function that needs no session: it ends one. (TPL-0030)
- A screen offers what needs a role, such as the form that registers a room, only to a person who has the role. It decides with a pure function of the feature over the roles of the person who signed in, with its unit test, and names the role in one constant of the feature, as `registration.ts` of the sample feature `features/facility/` of the template does. The Server Function calls the API all the same, and the API decides: its refusal, forbidden, shows in the words with which the screen explains what the person may not do. A screen offers what only some people may do with one object, such as the forms that reschedule and cancel a reservation, in the same way, with a pure function over the object and the person, as `organizer.ts` of `features/reservation/` does; the refusal of the API is the problem of the context. (TPL-0030)
- Every call of an API goes through a client of `lib/api/server/clients.ts`, which signs a new token of the person for the API that it calls. No code sends a token of the provider, or a header that names a person, to an API. (TPL-0030)
- A screen tells problems apart by `problemKind` and maps invalid parts to fields with `problemFieldErrors`; it never parses a title or a detail. (TPL-0008) It shows a problem with `ProblemNotice`, which shows the id to quote, and puts its own words for a problem through `problemNotice(problem, words)`, which keeps the id. (TPL-0035)
- A Server Function narrows each value of its `FormData` with `lib/input.ts`, and returns a state for an expected failure instead of throwing.
- A form whose operation takes an Idempotency-Key sends the key of the form, and a form whose operation takes `If-Match` sends the version that the page showed. The sample feature `features/reservation/` of the template does both: read the comments at the top of its `booking.ts` and `changes.ts`.
- A new form on a page that exists has a scenario in `e2e/`. A change to what a page shows has the unit test of its logic, and needs no scenario of its own.
- Plain CSS in `app/globals.css`, no component library, no date library. Known limits are in the guide [add a screen](../docs/guides/add-a-screen.md#known-limits).
