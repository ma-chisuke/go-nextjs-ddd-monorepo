# Add a scheduled job

A job is a piece of work of one bounded context that a schedule of Amazon EventBridge Scheduler starts (TPL-0036), such as the reminders of the reservations that start soon.
A job takes nothing from its schedule beyond its name and a time: what it works on, it reads from the database of its context, so it has no contract in `contracts/`.
Every job is safe to run twice, because Scheduler delivers at least once, and holds a lock in the database of its context while it runs, so that two runs of one job never work at the same time.

The model of the first way is the job `remind-organizers` of Reservation: its line in `infra/live/_units/contexts/reservation.jobs.json`, its entry in the list `jobs` of `backend/cmd/reservation/main.go`, `NewReminder` in `backend/internal/reservation/module.go`, its handler in `internal/adapter/jobs/`, its use case `RemindOrganizers` in `internal/app/remind_organizers.go`, and their tests.
The model of the second way is the job `summarize-usage` of Reservation: its line in the same file, its entry in the list `jobs` and the mode `job` (`runJob`) of `backend/cmd/reservation/main.go`, `NewUsageSummary` in `module.go`, its handler `NewSummarizeUsage` in `internal/adapter/jobs/`, its use case `SummarizeUsage` in `internal/app/summarize_usage.go`, the store of its table `room_usage`, and their tests.
The models named here belong to the sample contexts of the template; in a repository where `make init` removed them, the `README.md` at the root says where to read them.

## Choose the way

| | The way `queue` | The way `task` |
|---|---|---|
| How it runs | The schedule puts a message on the queue of the context, and the consumer of the context runs the job between its events | The schedule starts a task of ECS of its own, which runs the mode `job <job>` of the command of the context and ends |
| How long a run takes | Seconds: well inside the 25 seconds that the consumer gives one message, and the visibility timeout of the queue, 60 seconds | Minutes or hours: the task has its own CPU and memory, and no limit on its time |
| How often | Every few minutes to every hour | Every hour or more rarely, such as once a night |
| What a late or lost run costs | Little: the job decides by the clock, so the next invocation, minutes later, does the work of one that came late or not at all | More: the next run comes at the next time of the job, such as the next night. Scheduler tries to start the task for an hour, and then keeps the invocation in a dead-letter queue; the job decides by its data, so the next run does what a lost one did not |
| Working hours (TPL-0034) | Outside them, the consumer runs no task: the invocations of the night wait in the queue, the first run of the morning does the work, and the others find nothing left | It runs at its time, also outside the hours, and wakes the database for its run |
| A call of the API of another context | Possible: the consumer is a task of a service, so it resolves `http://<context>:8080` through ECS Service Connect, as every process of a service does | Not possible: a task of a job belongs to no service, and ECS Service Connect serves only the tasks that services create ("Service Connect doesn't support the following: … Standalone tasks", [Amazon ECS Service Connect components](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-connect-concepts-deploy.html), read on 2026-12-23) |
| What it adds | A line in a list, for a context that has a consumer; a context without one needs a consumer first | A task definition, a schedule that starts it, its share of the rule of the failed jobs, and a task of Fargate for each run |

Take the way `queue` when a run ends in seconds and a late run does no harm, and for every job that calls the API of another context.
Take the way `task` when a run is long or needs memory of its own, when it must run at its time also outside the working hours, or when the context has no consumer and needs none, if the job calls no API: what it works on is in the database of its context.

## Steps for both ways

1. Name the job: lowercase letters, digits, and single hyphens, such as `close-the-day`. The name is also that of its schedule, in the schedule group `<environment>-<context>`, and for the way `task` part of its task definition, `<environment>-<context>-job-<job>`.
2. Add its line to `infra/live/_units/contexts/<context>.jobs.json`: its `schedule`, `rate(...)` or `cron(...)`, its `time_zone` for a cron expression, a name of the IANA database, UTC without it, and its `way`. A job of the way `task` may also take `cpu` and `memory`, as a worker does: 256 CPU units and 512 MiB by default.

   ```json
   "close-the-day": {
     "schedule": "cron(0 3 * * ? *)",
     "time_zone": "Asia/Tokyo",
     "way": "task"
   }
   ```

   A context without jobs has no such file. Write one in the form of `reservation.jobs.json`, with its `$comment`, and let the unit of the context read it as its input `jobs`, as `infra/live/_units/contexts/reservation.hcl` does.

   Check: `make check` fails in `lint-arch` (`arch/job-list`) until the list of jobs of the command names the job with the same way, which a later step adds, and when the unit does not read the file. So commit the line together with that step.

Then follow the steps of the way that you chose.

## The way queue

1. Write the use case in `internal/app/`, in the form of `RemindOrganizers`. Its input holds `Actor`, the process of the context, and `Invocation job.Invocation`. It does all of its work in the function that it hands to `RunJob` of its port of transactions, which records the fact of the invocation in the inbox of the context and takes the lock of the job in one transaction (`platform/postgres.RunJob`): a second delivery of the invocation, and a run while another holds the lock, change nothing. Its result carries the `job.Outcome` that `RunJob` reports.
   Decide by the clock, not by `ScheduledTime` of the invocation: an invocation that waited in the queue does what is due now. Bound the work of one run, as `RemindersPerRun` does, so that a run ends well inside the visibility timeout of the queue; the next run does the rest.
   A context whose port of transactions has no `RunJob` yet takes it from Reservation: the method in `internal/app/ports.go`, its adapter in `internal/adapter/postgres/store.go` over `platform/postgres.RunJob`, and its fake in `internal/app/apptest/`.

   Check: `make check` fails in `lint-arch` (`arch/job-lock`) on a use case whose input has a field of the type `job.Invocation` and that calls no `RunJob` in its own body.

2. Write the handler in `internal/adapter/jobs/`, in the form of `NewRemindOrganizers`: it calls the use case as the process of the context, with the invocation, and returns the outcome of the use case. It logs what a person wants to know of the run; the line that says how the run ended comes from `platform/job`.
3. Add the function that builds the handler to `module.go`, in the form of `NewReminder`: it takes the `ConsumerDeps` of the context, and hands the use case to `usecase.Change` under its name, with the fact of the invocation as what it changed (`usecase.Changed{Fact: in.Invocation.Fact}`), so that its line names the invocation (TPL-0035).

   Check: `make check` fails in `lint-arch` (`arch/use-case-line`) on a use case that reaches its adapter around `usecase.Change`.

4. Name the job in the list `jobs` of `backend/cmd/<context>/main.go`, a `job.List`: `{Name: "<job>", Way: job.Queue, New: <context>.New<Job>}`. The consumer of the context hands `jobs.Handlers(job.Queue, deps)` to `job.Dispatch`, beside the handler of its events, as `runConsumer` of Reservation does.
   For the first job of the way `queue` of a context, the consumer also gets the timer that deletes the facts of old invocations from its inbox, once no delivery of them can come (`job.InvocationRetention`, 29 days): the query `DeleteJobInvocations` in `internal/adapter/postgres/queries/inbox.sql`, `ForgetInvocations` in `store.go`, `NewInvocationPruner` in `module.go`, and `pruner.Run` beside the consumer in `httpserver.RunWorker`, all in the form of Reservation. A context without a consumer gets one first: a subscription and the mode `consumer`, as [Change an event](event-changes.md#subscribe-to-events) describes.

   Check: `make check` passes `arch/job-list`. Run `make gen` after the query, and `make validate-live`: the unit refuses a job of the way `queue` of a context without a subscription or without a worker.

5. Test the job, in the form of the tests of `remind-organizers`. The test of the use case over the fakes of `app/apptest` runs the invocation twice and expects the effect of one run and `job.HandledBefore`, and runs it while another run holds the lock and expects no effect and `job.LockTaken` (`remind_organizers_test.go`). The test of the handler checks what it passes and what it logs (`adapter/jobs/jobs_test.go`). The integration test of the store runs two invocations at the same moment and expects one run, and delivers one invocation twice (`adapter/postgres/remind_integration_test.go`). For a core context, `make test-mutation` kills the mutants of the use case ([Mutation tests](mutation-tests.md)).

   Check: `make test-integration`.

6. The alarms need nothing new. The dead-letter queue of the schedules, `<context>-jobs-undelivered`, holds an invocation that Scheduler could not put on the queue, and a run that keeps failing ends in the dead-letter queue of the context, `<context>-events-dlq`; both have their alarms ([Alarms](alarms.md#an-invocation-that-a-schedule-could-not-hand-over)).
7. Run the job in the local system: `make up`, or `make aws-apply` while it runs, creates its schedule in AWS Emulator, which invokes it at its time. `make job CONTEXT=<context> JOB=<job>` puts its message on the queue at once ([Run the services locally](run-locally.md#run-a-job)). In `docker compose logs <context>-consumer`, the line of the use case names the invocation, and the line `the job ran` gives `job`, `scheduled_time`, and `fact_id`.
8. After the first deployment that holds the job, check in stg that the schedule `<job>` is in the group `stg-<context>`, that the line `the job ran` of the job comes at its time in the log group `/stg/<context>`, and that `<context>-jobs-undelivered` stays empty.

## The way task

1. Write the use case in `internal/app/`, in the form of `SummarizeUsage`. Its input holds `Actor`, the process of the context, and the time at which the run started, such as `StartedAt time.Time`, not a `job.Invocation`: the mode holds the lock of the job for the whole run, so the use case works through `Run` of its port of transactions, in one transaction or in several, and never through `RunJob`, whose lock the run holds already. Make it safe to run twice by its own data: it records what it did, such as the days that it closed, and does what is not done yet, or it works out again what it writes, over enough of the past, so that the next run also does the work of one that was lost. `SummarizeUsage` writes the usage of the seven days before its run each time, and changes only the rows whose numbers differ.
   A job that keeps what it did in a table of its own needs the table in the `schema.sql` of the context and its queries ([Change a schema](change-a-schema.md)), a store of its own in the port `Stores` of `internal/app/ports.go`, its adapter in `internal/adapter/postgres/store.go`, and its fake in `internal/app/apptest/`, as `UsageStore` of Reservation has. A type that the domain exports for the job has its row in both glossaries of the context (`arch/glossary`).

   Check: `arch/job-lock` reads a use case whose input has a field of the type `job.Invocation`, so it does not read this one. A use case that runs through `RunJob` all the same fails at its first run: `RunJob` refuses an invocation without a fact, and `job.RunTask` fails a run whose handler reports anything but `job.Ran`.

2. Write the handler in `internal/adapter/jobs/`, in the form of `NewSummarizeUsage`: it calls the use case as the process of the context, with `inv.ScheduledTime`, which holds the time at which the run started, logs what a person wants to know of the run, and returns `job.Ran` when the use case returned no error.
3. Add the function that builds the handler to `module.go`, in the form of `NewUsageSummary`: it takes the deps of the list of jobs of the command, such as `ConsumerDeps`, and hands the use case to `usecase.Change` under its name, with the id of what it changed, or `usecase.Changed{}` when it changed nothing that has an id.
4. Name the job in the list `jobs` of `backend/cmd/<context>/main.go`: `{Name: "<job>", Way: job.Task, New: <context>.New<Job>}`. Give the command the mode `job`, which takes the name of the job after it, if it has none yet, as `runJob` of Reservation does. Its function hands the handlers of the way `task` to `job.RunTask` with the lock of the database, `postgres.JobLock`, which holds the lock of the job for the whole run; `RunTask` ends the process with the status 0 when the work is done or another run holds the lock, and with another status when it failed. Name the mode in the package comment of the command, with its configuration.

   ```go
   // jobService is the name of the process of the mode job in its log and
   // in its traces.
   const jobService = "<context>-job"

   func main() {
       httpserver.Main("<context>", run,
           // The other modes of the command, such as relay and consumer.
           httpserver.Mode{Name: "job", Arg: "<job>", RunArg: runJob})
   }

   // runJob runs the job name of the way task once, under its lock, and
   // ends: the task definition of the job runs it as `job <name>`
   // (TPL-0036).
   func runJob(ctx context.Context, name string, getenv func(string) string, stdout io.Writer) error {
       env := config.NewReader(getenv)
       databaseURL := env.Required("DATABASE_URL")
       logLevel := env.Default("LOG_LEVEL", "info")
       if err := env.Err(); err != nil {
           return err
       }
       logger, err := logging.New(stdout, logLevel, jobService)
       if err != nil {
           return err
       }
       stopTelemetry, err := telemetry.Start(ctx, getenv, jobService, logger)
       if err != nil {
           return err
       }
       defer stopTelemetry()
       pool, err := postgres.Open(ctx, databaseURL)
       if err != nil {
           return err
       }
       defer pool.Close()

       db := postgres.NewDB(pool)
       handlers, err := jobs.Handlers(job.Task, <context>.ConsumerDeps{DB: db, Logger: logger, Now: time.Now})
       if err != nil {
           return err
       }
       return job.RunTask(ctx, "<context>", name, handlers, postgres.JobLock(db), logger)
   }
   ```

   A context without `ConsumerDeps` takes the type of the deps of its jobs from Reservation; one list of jobs has one type of deps. The mode reads no key of the API tokens, because a job of this way calls no API.

   Check: `make check` passes `arch/job-list`, and fails in `lint-arch` (`arch/job-lock`) on a command that lists a job of the way `task` and calls no `RunTask` of `platform/job`.

5. The unit needs nothing beyond the line of the job in `<context>.jobs.json`: the module `context-service` creates the task definition of the job, from the image of the context with the command `job <job>`, and its schedule, which starts a task of it on the cluster, in the subnets and the security groups of the services of the context ([README of context-service](../../infra/modules/context-service/README.md#jobs)). The task gets the secret of the database, and no other.

   Check: `make validate-live`, and `make validate-terraform` after a change of a module.

6. Test the job, in the form of the tests of `summarize-usage`. The test of the use case over the fakes of `app/apptest` runs it twice and expects the effect of one run, and a run after a lost one (`summarize_usage_test.go`), and so does an integration test of its store against the database (`adapter/postgres/usage_integration_test.go`). The test of the handler checks that it passes the time of the run, logs, and reports `job.Ran` (`adapter/jobs/jobs_test.go`). An integration test runs `job.RunTask` with `postgres.JobLock` and the handler of `module.go` while another run holds the lock of the job, as two runs at the same moment do, and expects one run that works and one that ends with `nil` and does nothing; a run after them works again (`TestTwoRunsOfTheSummaryOfTheUsageWorkOnce` in `module_integration_test.go`). For a core context, `make test-mutation` kills the mutants of the use case ([Mutation tests](mutation-tests.md)).
   A run works on all the data of the context, and the integration tests of every checkout on the machine share the database `app_test`. So the integration tests put their data at a time at which no other test writes, as those of `summarize-usage` do in March 2032, and take the lock under a name of their own: a run of the same job in another checkout takes the same lock.

   Check: `make test-integration`.

7. The alarms need nothing new. The rule `<environment>-job-failed` of the module `monitoring` reads the family of the task definition of the job from the unit of the context, and sends each task of it that stopped with a status other than 0, or that could not start its container, to the topic of the alarms ([Alarms](alarms.md#a-job-failed)). An invocation that Scheduler could not start waits in `<context>-jobs-undelivered`, which has its alarms.
8. Run the job in the local system with `make job CONTEXT=<context> JOB=<job>`, such as `make job CONTEXT=reservation JOB=summarize-usage`, while the system runs (`make up`). AWS Emulator runs no task of ECS, so the local system has no schedule of the job: the target runs the mode `job <job>` in a container of the service `<context>` of `compose.yaml`, with its environment, prints the lines of the run and the status of the job, and fails when the status is not 0 ([Run the services locally](run-locally.md#run-a-job)). A second run at once works again, since the run before has let go of the lock; a run while another holds it writes that another run held its lock, and the status 0.
9. After the first deployment that holds the job, check in stg what no check without AWS shows ([Deploy](deploy.md#what-the-first-apply-must-confirm)). For `summarize-usage`, the schedule is `summarize-usage` in the group `stg-reservation`, the task definition `stg-reservation-job-summarize-usage`, the streams `job-summarize-usage/` of `/stg/reservation`, the queue `reservation-jobs-undelivered`, and the role `stg-reservation-scheduler`:
    - that the schedule `<job>` in the group `stg-<context>` starts a task of `stg-<context>-job-<job>` at its time, which ends with the status 0 and writes `the job ran` in the log group `/stg/<context>`, in a stream that starts with `job-<job>/`;
    - that `<context>-jobs-undelivered` stays empty: an invocation there with an error of access, in its attributes, names a statement that the role `stg-<context>-scheduler` lacks, since the documentation gives none for `RunTask` from Scheduler;
    - that a task that fails reaches the topic of the alarms. The command below starts a task of the job by hand, as its schedule does; with the override, the task runs `job no-such-job`, which ends with the status 1, and the rule `stg-job-failed` notifies the topic. Without the override, the task runs the job.

      ```sh
      aws ecs run-task --cluster stg --launch-type FARGATE --task-definition stg-<context>-job-<job> \
        --network-configuration 'awsvpcConfiguration={subnets=[<a private subnet>],securityGroups=[<the group of the context>,<the group of the services>]}' \
        --overrides '{"containerOverrides":[{"name":"<context>","command":["job","no-such-job"]}]}'
      ```

## Verify

- The line of `<context>.jobs.json` and the entry of the list name the same job with the same way (`make check`).
- The tests run the job twice, and while its lock is taken (`make test-integration`).
- The README of the context in `docs/contexts/<context>/`, and its translation, have a section `Jobs` that names the job, its schedule, its way, and what it does, as that of Reservation does.
- The job runs in the local system with `make job`.
