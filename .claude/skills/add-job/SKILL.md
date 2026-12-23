---
name: add-job
description: Add a scheduled job to a bounded context, work that a schedule of EventBridge Scheduler starts, from its line in infra/live/_units/contexts/<context>.jobs.json to its use case, its handler, its entry in the list of jobs of the command, and its tests; through the queue of the context, or as a task of its own. Use when the business needs work at a time or at an interval, such as reminders, or when lint-arch reports arch/job-list or arch/job-lock.
---

# Add a scheduled job

Follow `docs/guides/add-a-job.md`. It has the choice between the two ways of TPL-0036, the steps of each, and the check that confirms each step; this skill adds only what to decide and to verify.

## Steps

1. Choose the way first, with the table of the guide: `queue` for a run that ends in seconds and whose delay costs little, in a context that has a consumer; `task` for a long run, one that needs memory of its own, one that must run at its time also outside the working hours, or a context without a consumer, if the job calls no API. A job that calls the API of another context takes `queue`: a task of a job belongs to no service, so it cannot resolve the names of ECS Service Connect. When the length of a run is not known, ask; do not guess. A run of the way `queue` ends well inside the visibility timeout of the queue, 60 seconds.
2. Write the line of the job in `infra/live/_units/contexts/<context>.jobs.json` and its entry in the list `jobs` of `backend/cmd/<context>/main.go` in one change, with the same name and the same way: `make check` fails in `arch/job-list` until both name it. A context without the file gets one in the form of that of Reservation, which its unit reads as its input `jobs`.
3. Make the job safe to run twice. For the way `queue`, the use case takes the `job.Invocation` in its input and does all of its work in the function that it hands to `RunJob` of its port of transactions, and decides by the clock. For the way `task`, the use case takes the time at which the run started, not a `job.Invocation`, works through `Run`, and records what it did, or works out again what it writes over enough of the past, as `SummarizeUsage` of Reservation does, so that a second run changes nothing that the first did; never call `RunJob` from it, whose lock the run already holds.
4. For the way `task`, give the command the mode `job` if it has none, with the code of the guide, as `runJob` of Reservation has it: `job.RunTask` with `postgres.JobLock`. `make check` fails in `arch/job-lock` on a command with a job of the way `task` and no call of `RunTask`. For the first job of the way `queue` of a context, add the timer that deletes the facts of old invocations beside the consumer, as Reservation does.
5. Hand the use case to `usecase.Change` or `usecase.ChangeWithoutResult` in `module.go`, under its name: for the way `queue`, with the fact of the invocation as what it changed.
6. Verify, before you finish:
   - the tests run the job twice, and while another run holds its lock: over the fakes of `app/apptest`, and in an integration test against the database. Every checkout on the machine shares the database of the integration tests, so a test of a job of the way `task`, which works on all the data of the context, puts its data at a time at which no other test writes, and takes the lock under a name of its own;
   - the README of the context in `docs/contexts/<context>/`, and its translation, list the job in their section `Jobs`, with its schedule, its way, and what it does;
   - `make job CONTEXT=<context> JOB=<job>` runs the job in the local system, with the lines that the guide names.
7. Run `make fmt`, then `make check`. Run `make test-integration` too, and `make validate-live` after a change of the unit or of `<context>.jobs.json`. Do not wait for `make check-all`: it takes ten minutes or more, and CI runs it.
