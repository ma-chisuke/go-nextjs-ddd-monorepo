// Playwright runs the end-to-end tests in frontend/e2e against the local
// system in Docker Compose. `make e2e` starts the system and passes its
// addresses; the defaults are the ports of compose.yaml, for a run against a
// system that `make up` started. https://playwright.dev/docs/test-configuration
//
// `make smoke-deployed ENV=stg` runs the scenarios tagged @deployed against
// an environment in AWS instead, as a user of its user pool that
// tools/scripts/smoke-deployed.sh creates for the run, with a password that
// no file of the repository holds (TPL-0035). It sets SMOKE_USER, and this
// file then takes the settings of that run (e2e/support.ts says what the
// scenarios do there).
import { defineConfig, devices } from "@playwright/test";

const cache = "../.cache/playwright";
const deployed = process.env.SMOKE_USER !== undefined;

// One browser. The scenarios test the path from a screen to the mail, not
// the differences between browsers.
//
// The channel "chromium" is the whole browser in its headless mode, not the
// smaller headless shell that Playwright takes by default. The shell fired
// no animation frame here, and React waits for one before it shows what
// streamed in behind a <Suspense> boundary, so every page stayed at its
// fallback. tools/scripts/stack.sh and smoke-deployed.sh install this browser
// alone.
const browser = { ...devices["Desktop Chrome"], channel: "chromium" };

export default defineConfig({
  testDir: "e2e",
  // What a failed test leaves behind (traces, screenshots) stays out of the
  // sources.
  outputDir: `${cache}/results`,
  // Against AWS the list alone, in the log of the job: the report of HTML
  // holds the title of every action, and the title of a fill holds what it
  // typed.
  reporter: deployed
    ? [["list"]]
    : [["list"], ["html", { outputFolder: `${cache}/report`, open: "never" }]],
  // A test that only passes on a second try has a bug to find.
  retries: 0,
  // `test.only` left in a file must not hide the other tests in CI.
  forbidOnly: process.env.CI !== undefined,
  // The scenarios share one system, and each one makes its own room, so they
  // run side by side.
  fullyParallel: true,
  // Against AWS each page crosses the Internet, the first request to a task
  // may be slow, and the sign-in passes through the managed login of Amazon
  // Cognito: twice the time of the local system (an inference; the first
  // apply shows the real time).
  timeout: deployed ? 120_000 : 60_000,
  expect: { timeout: deployed ? 20_000 : 10_000 },
  use: {
    baseURL: process.env.WEB_URL ?? "http://127.0.0.1:13000",
    // Against AWS an action or a page that does not come fails on its own,
    // within the step of the sign-in, which then takes the password out of
    // the page (e2e/support.ts). Without a limit, an action waits until the
    // test ends.
    ...(deployed ? { actionTimeout: 20_000, navigationTimeout: 30_000 } : {}),
    // The stand-in provider of OpenID Connect, where the scenarios sign in,
    // serves https with a certificate of its own that no browser trusts
    // (compose.yaml). The frontend itself is http on this machine. An
    // environment in AWS has certificates that a browser trusts.
    ignoreHTTPSErrors: !deployed,
    // Against AWS no trace: a trace keeps a snapshot of the page at each
    // action, with the value of every field, the password at the sign-in
    // included, and the parameters of each action. A screenshot shows a
    // password field as dots.
    trace: deployed ? "off" : "retain-on-failure",
    screenshot: "only-on-failure",
  },
  // The scenarios tagged @outage stop a service of the system, so they run
  // in a project of their own, after every other scenario has passed. Against
  // AWS only the scenarios tagged @deployed run.
  projects: deployed
    ? [{ name: "deployed", use: browser, grep: /@deployed/ }]
    : [
        { name: "chromium", use: browser, grepInvert: /@outage/ },
        { name: "outage", use: browser, grep: /@outage/, dependencies: ["chromium"] },
      ],
});
