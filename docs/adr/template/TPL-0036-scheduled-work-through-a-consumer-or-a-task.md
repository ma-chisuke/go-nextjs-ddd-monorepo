---
status: accepted
date: 2026-12-22
---

# TPL-0036: Scheduled work goes through the consumer of its context, or runs as a task of its own

## Context and Problem Statement

A context has two kinds of process: an API, and workers that run all the time, such as the relay of an outbox and the consumer of a queue (TPL-0014).
The template has no answer for work that runs at a time, such as expiring holds every five minutes, or a report once a day.

One kind of timed work exists already.
A worker deletes what its context may no longer keep, once an hour, with a timer in its process (`platform/retention`, TPL-0031), and the relay deletes the old rows of its outbox in the same way (TPL-0013).
Every task of the worker does so, at times that depend on when the task started, and that is harmless, because a deletion of old rows may run at any time and any number of times.
Most work of a business is not like that: it must run at a time that a person can read, once, and someone must learn of a run that failed.

How does a context run work on a schedule?

## Decision Drivers

- Work of a few seconds every few minutes, and work of an hour once a night, are both common, and one way does not fit both.
- A schedule is visible outside the code: a person sees what runs when, and changes it without a change to a process.
- A run that fails is tried again, and when it keeps failing, a person learns of it.
- No new kind of infrastructure where an existing part does the work, and nothing to pay for while no work runs, if that can be had.
- The local system and the rehearsal show as much of the path as they can (TPL-0017).

## Considered Options

- Two ways: a message to the queue of the context for short and frequent work, a task of its own for long or rare work
- A task of its own for every job
- A message to the queue of the context for every job
- A timer in a worker that runs all the time
- A function of AWS Lambda for each job

## Decision Outcome

Chosen option: "Two ways: a message to the queue of the context for short and frequent work, a task of its own for long or rare work", because each way is poor at what the other does well, and both use parts that a context has already.

A job is a piece of work of one context that a schedule starts.
The rules for every job are as follows.

- Amazon EventBridge Scheduler holds the schedule of each job: an expression of `rate` or `cron`, with a time zone for `cron`.
- The unit of a context names its jobs, in `jobs` next to `workers`: for each its name, its schedule, and its way. It reads them from a file next to it, `<context>.jobs.json`, which the local system and the check of the jobs read too. The module `context-service` creates the schedule, so a job is a change to that file and to the code of its context, and to nothing else (TPL-0015).
- A job takes no data from its schedule beyond its name and the time for which it was scheduled. A job of the second way gets its name alone, and works with the time at which its run started. What it works on, it reads from the database of its context. So a job has no schema in `contracts/`.
- Every job is safe to run twice: Scheduler delivers at least once. The test of a job runs it twice and expects the effect of one run.
- Every job holds a lock in the database of its context while it runs, by its name. A run that finds the lock taken ends at once, without an error, and says so in its log. Its invocation counts as handled, and the next invocation does the work. So two runs of one job never work at the same time, also when a run takes longer than the time between two invocations.
- Every schedule sets its retry policy itself, the largest age of an invocation and the number of attempts, because the documentation does not state the defaults. It also names a dead-letter queue, and an alarm watches that queue (TPL-0035): it holds the invocations that Scheduler could not hand over.
- The timers of `platform/retention` and of the relay stay as they are. A timer in a process is for the deletion of what is too old, and for nothing else.

The first way is a message to the queue of the context.

- It is for work that ends in seconds and runs often, from every few minutes to every hour. One run ends well inside the visibility timeout of the queue.
- Scheduler sends the message straight to the queue from which the context consumes its events, not through the event bus. "The time has come" is an instruction to one context. It is no fact that other contexts may consume, so it has no place on the bus or in an AsyncAPI document (TPL-0013).
- The message has the envelope of an event, so that the consumer reads one form. Its type names the job. Scheduler computes no id, so the schedule writes the fixed members and the time for which the invocation was scheduled, and nothing more. The consumer makes the id of the fact from the type and that time. The inbox of the consumer therefore drops a second delivery of one invocation (TPL-0031).
- A run that fails goes the way of an event that fails: SQS delivers the message again, and after the fixed number of attempts moves it to the dead-letter queue of the context, which has its alarm already.
- A context without a consumer gets one, in a mode `consumer` of its command, or uses the second way.
- The role with which Scheduler sends may call `sqs:SendMessage` and nothing else, on the queue of the context and on the dead-letter queue of its schedules.

The second way is a task of its own.

- It is for work that takes long, or that is rare, such as once a day. Such a run does not hold up the events of the context, has its own CPU and memory, and has no limit on its time.
- The work is a mode of the command of the context that runs once and ends: with the status 0 when the work is done or the lock was taken, and with another status when it failed. `platform` has the function that runs such a mode. That function holds the lock for the whole run, so the use case of such a job takes no lock of its own. The mode serves no health check.
- Scheduler starts the task with `RunTask` of Amazon ECS, from the image of the context. Each job has a task definition of its own, whose command is the mode. One task definition for a context, with the command set by the schedule, was not chosen: the target of Scheduler for ECS has no member for the command, and whether the general target passes one on is not stated in the documentation.
- The schedule gives the task no input. So the task does not learn the time for which it was scheduled, and its run leaves no fact in the inbox. A second start of the task for one invocation runs the job again: the lock keeps the two runs apart, and the job is safe to run twice.
- The role of Scheduler may start a task of the task definition of each such job, on the cluster of the environment alone. It may tag the task as it starts, and pass the execution role and the role of the tasks of the context to ECS. The documentation of Scheduler gives no statements for `RunTask`, so these follow the role of a rule of EventBridge that starts a task (More Information).
- Scheduler tries again only the call that starts a task. It knows nothing of a task that started and then failed. So one rule of EventBridge for each environment sends every task of a job that stopped with a status other than 0, or that could not start its container, to the topic of the alarms (TPL-0035). The rule cannot tell which container of a task ended with which status, so a collector that fails after a job that worked notifies too.
- A job of this way runs outside the working hours of an environment as well (TPL-0034), and wakes the database for the time of its run. A job of the first way does not: its messages wait in the queue until the consumer runs again.
- A job of this way calls no API of another context. The contexts call each other by the names of ECS Service Connect, which serves only the tasks that services create, and a task that Scheduler starts belongs to no service. A job that calls an API takes the first way.

The samples are one job of each way, both of Reservation.
The job of the first way reminds, every five minutes, the organizer of each reservation that starts within 30 minutes. It builds on the sample of a context that has an API and consumes events, which gave Reservation its consumer.
The job of the second way writes, every night, for each room and each day how many reservations started and for how long they held the room. A day is a day of UTC, because the time zone of a room is known to Facility alone, and the job calls no API.

### Consequences

- Good, because frequent work costs nothing more than the consumer that runs already, and starts within seconds of its time.
- Good, because long work does not stand in the way of events, and costs nothing between its runs.
- Good, because the first way needs no new part in a process: the queue, the consumer, the inbox, the dead-letter queue, and its alarm exist.
- Good, because a person reads the schedules of an environment in one place, and a change to a schedule changes no process.
- Bad, because a team must choose between two ways for each job, and a job that grows from seconds to minutes must move from the first way to the second.
- Bad, because a job of the first way shares the queue with the events of its context: many slow runs delay the events, and a full queue of events delays a job.
- Bad, because a task of its own starts about a minute after its time, and Fargate charges for a minute at the least, so the second way is poor for frequent work.
- Bad, because each job of the second way has a task definition and a schedule, and its environment a rule for the failures of such jobs, which is more to create than a line in a list.
- Bad, because the lock and the safety of a second run are code of each job. A check finds a job without the lock only where it can see the call.
- Bad, because nothing notices a job that is never invoked, for example after someone disabled its schedule: the alarms watch the runs that fail, not the runs that are missing.
- Bad, because in an environment with working hours the invocations of a night wait in the queue, and all of them run in the morning, one after the other. A frequent job of the second way would wake the database of such an environment at each run, so that it never pauses.
- Bad, because the schedules of the local system run whether its processes do or not: AWS Emulator invokes each target at its time, and the invocations wait in the queue until the consumer runs again. A target of `make` runs a job at once, without waiting for its time.
- Bad, because the inbox of a context gets a row for every invocation of a job of the first way, about 288 a day for a job every five minutes. A timer of the consumer deletes a row after 29 days, when no delivery of its invocation can come any more, so the inbox holds about 8,400 rows for such a job.
- Bad, because in an environment with working hours the queue of a context with a job of the first way has no alarm on the age of its oldest message: the invocations of a night would set it off every evening. So that alarm does not notice a consumer that stopped receiving there.
- Bad, because a job of the second way cannot call the API of another context, so long work that needs such a call has no way of its own.
- Bad, because a job of the second way does not learn the time for which it was scheduled, and nothing records its invocation: a second start of its task does the work again.
- Bad, because the sample job of the second way resumes the database of an environment with working hours every night, for its run and for the minutes until the database pauses again.
- Bad, because nothing reads what the sample job of the second way writes: it shows the way, and a team builds a report on its table or removes both.

### Confirmation

Nothing of this decision is built on the day of the record.
The build adds these checks.

- The tests of the modules `context-service`, `job-schedules`, and `monitoring` assert, for a context with jobs, the schedule of each job with its retry policy and its dead-letter queue, that the role of Scheduler may act on the queue or the task definition and on the dead-letter queue of the schedules alone, and for a job of the second way its task definition and the rule for the failures of such jobs. For a context without jobs they assert that none of them exists.
- The test of each job runs it twice, and runs it while the lock is taken.
- A check of the repository compares the jobs that the unit of a context names with the jobs that its command knows, and fails when one side lacks a job of the other. It also fails when a command lists a job of the second way and has no mode that runs it under the lock.
- A test tries the pattern of the rule for failures on AWS Emulator, with events of ECS in the form of its documentation.
- The rehearsal applies the schedules of stg to AWS Emulator, which checks that the trust policy of their role lets Scheduler assume it, and nothing more. It does not check the conditions of that policy; the tests of the module assert them. The rehearsal also applies the task definition of the sample job of the second way, its schedule, and the rule for failures, and checks that the container of the job waits for its collector. It starts no task.
- The smoke test of the local system starts the job of each sample through the target of `make`. It waits for the effect of the first. It runs the second twice, and reads its status and its lines.
- No check waits for a schedule to invoke its target. AWS Emulator invokes it in the local system, and the first apply of stg shows it in AWS. It also shows two things that the documentation leaves open (More Information): the statements that the role of Scheduler needs for `RunTask`, and that a task which failed reaches the topic of the alarms.

## Pros and Cons of the Options

### Two ways

- Good, because short work and long work each get the way that fits them.
- Bad, because there are two ways to learn, to build, and to watch.

### A task of its own for every job

- Good, because there is one way, and a job is isolated from everything else.
- Bad, because work of a few seconds every five minutes waits about a minute for its task each time, and pays for a minute of Fargate each time.
- Bad, because every small job needs a task definition and a rule for its failures.

### A message to the queue of the context for every job

- Good, because there is one way, and it needs no new part.
- Bad, because work of an hour holds a message far beyond the visibility timeout, so SQS delivers it again while it runs, and holds up the events behind it.
- Bad, because a job that needs much memory sets the size of the consumer for all its hours.

### A timer in a worker that runs all the time

- Good, because it needs no infrastructure at all, and the template has it for retention.
- Bad, because every task of the worker runs the job, so a job runs as many times as the worker has tasks unless it locks.
- Bad, because the times depend on the start of a process: a deployment runs the job again, and "at 03:00 in Tokyo" cannot be said.
- Bad, because the schedule is in the code alone, and a run that fails has no second attempt and no place to be set aside.

### A function of AWS Lambda for each job

- Good, because a function starts faster than a task, costs nothing between its runs, and Scheduler starts it directly.
- Bad, because it is a second way to build, deploy, and watch the code of a context, beside the image and the task (TPL-0014).
- Bad, because a function runs 15 minutes at the most, so long work needs a task anyway.

## More Information

- [What is Amazon EventBridge Scheduler?](https://docs.aws.amazon.com/scheduler/latest/UserGuide/what-is-scheduler.html): "EventBridge Scheduler provides at-least-once event delivery to targets". Read on 2026-12-22.
- [RetryPolicy](https://docs.aws.amazon.com/scheduler/latest/APIReference/API_RetryPolicy.html): the largest age of an event is 60 to 86400 seconds, and the attempts are 0 to 185. The pages that were read do not state the defaults. Read on 2026-12-22.
- The dead-letter queue of a schedule is a standard queue of SQS; a FIFO queue is not supported. The retries are for a schedule that "fails to invoke its target". That Scheduler does not follow a task after `RunTask` answered is an inference from those words. Read on 2026-12-22.
- [EcsParameters](https://docs.aws.amazon.com/scheduler/latest/APIReference/API_EcsParameters.html): the target for ECS names the task definition, the launch type, the network configuration, and the count, and has no member that overrides the command of a container. Read on 2026-12-22.
- The target for SQS takes the body of the message from the input of the schedule, in which `<aws.scheduler.scheduled-time>` stands for the time of the invocation. Its role needs `sqs:SendMessage`. The pages that were read do not state the actions that the role needs for `RunTask`. Read on 2026-12-22.
- The expressions are `rate`, `cron`, and `at`, and every schedule invokes its target with a precision of 60 seconds. The pages that were read do not say what happens when a run still goes on at the next invocation: hence the lock. Read on 2026-12-22.
- The price list names 14,000,000 invocations a month free of charge, and then 1.00 dollar for a million in its example. A job every five minutes is about 8,640 invocations a month. Read on 2026-12-22.
- Seen with AWS Emulator: it creates a schedule whose target is a queue, refuses one whose role Scheduler may not assume, and invokes a schedule at its time, with the time filled into the input. With version 1.0.498 on 2026-12-23, a schedule of `rate(1 minute)` put five messages on its queue in five minutes. A first probe on 2026-12-22 saw no message in 150 seconds; the reason is not known.
- The EventBridge Scheduler User Guide, read on 2026-12-23. "Adding context attributes in EventBridge Scheduler": the input of a schedule may hold `<aws.scheduler.schedule-arn>`, `<aws.scheduler.scheduled-time>`, `<aws.scheduler.execution-id>`, and `<aws.scheduler.attempt-number>`, and nothing that computes a value. "Configuring a schedule's dead-letter queue in EventBridge Scheduler": the role of the schedule needs `sqs:SendMessage` on that queue. "Confused deputy prevention in EventBridge Scheduler": the trust policy may name `aws:SourceAccount` and `aws:SourceArn`, and "The ARN you specify must be a schedule group".
- Read on 2026-12-23, for the second way. [Target](https://docs.aws.amazon.com/scheduler/latest/APIReference/API_Target.html): the `Input` of a target is "The text, or well-formed JSON, passed to the target", and "For all other target types, a JSON is not required"; no page that was read says what it does for ECS. Amazon ECS Developer Guide, "Amazon ECS EventBridge IAM Role": the role of a rule that starts a task has `ecs:RunTask`, `iam:PassRole` with `iam:PassedToService`, and `ecs:TagResource` with `ecs:CreateAction`. That the role of Scheduler needs the same is an inference. "Amazon ECS task state change events", on the event of a stopped task: "the stoppedReason and stopCode fields provide additional information about why the task stopped". [Amazon ECS Service Connect components](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-connect-concepts-deploy.html): "Service Connect doesn't support the following", with "Standalone tasks" in its list, and "Only the tasks that services create are supported."
- TPL-0013 (events, the queue of a consumer, the relay), TPL-0014 (processes and modes), TPL-0031 (the inbox, retention), TPL-0034 (working hours), TPL-0035 (alarms).
- On 2026-12-23 the first way was built, with its sample (#150), and the text was aligned with it. The schedules of a context are made by the module `infra/modules/job-schedules`, in a schedule group `<environment>-<context>`. Their retry policy is an hour and 185 attempts, the most, so that the age ends the attempts: an invocation that comes later is of no use to a job that runs every few minutes. The lock and the record of the fact are `RunJob` of `platform/postgres`, and `platform/job` reads the message. `lint-arch` holds the two lists of jobs (`arch/job-list`) and the lock (`arch/job-lock`). The second way was not built with it. The first text said that AWS Emulator never invokes a target, which was wrong.
- Later on 2026-12-23 the second way was built, without a sample job (#150), and the text was aligned with it. `RunTask` of `platform/job` runs the mode `job <name>` of a command under `HoldJobLock` of `platform/postgres`. It tries three times to take the lock, 15 seconds apart, while a paused database resumes. The task definition of a job is `<environment>-<context>-job-<job>`, and the rule for failures is `<environment>-job-failed`, in the module `monitoring`. The first text gave each job a rule of its own; one rule for an environment names the task definitions of all such jobs. The inbox keeps the fact of an invocation for 29 days (`job.InvocationRetention`): a day of retries of Scheduler, 14 days in the queue and its dead-letter queue, and 14 more after a person moves a message back. `lint-arch` fails a command that lists a job of the second way and calls no `RunTask` (`arch/job-lock`). The review of the build found that such a job cannot call an API, which the first text did not say.
- On 2026-12-24 the second way got its sample (#150), and the text was aligned with it: the job `summarize-usage` of Reservation, at 03:00 in Tokyo, outside the working hours of stg on purpose. Each run computes the seven days before its own anew, from the reservations, so a second run writes the same rows, and a run after a lost night does the work of that night. The table is `room_usage`. Until then the text said that the template had no job of the second way, and that the first apply of stg could not show what the documentation leaves open. A run of such a job is now one span, `run <context>.job.<job>`, of a new trace (TPL-0035).
