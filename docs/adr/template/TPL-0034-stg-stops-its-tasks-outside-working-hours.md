---
status: accepted
date: 2026-12-10
---

# TPL-0034: stg stops its tasks outside its working hours, so that its database can pause

## Context and Problem Statement

TPL-0016 gave stg a cluster of Aurora Serverless v2 that pauses when no connection is open, and `infra/live/stg/env.hcl` calls stg "almost free while idle".
That does not hold.

The relay of an outbox reads its table every second, also when the table is empty (TPL-0013), and the pool of a service keeps an idle connection for three minutes.
Aurora pauses an instance only after a time without any connection, five minutes at the least.
So an environment with one context that publishes events never pauses, and no document says so.

There is no small repair.
A longer pause between two looks of the relay helps only when it is longer than the time before the pause, and then the first event after a pause waits for both.
`LISTEN` and `NOTIFY` need an open connection, which keeps the cluster awake as well.

What does stg promise about its cost, and what makes the promise true?

## Decision Drivers

- stg should cost little in the hours when nobody uses it: nights and weekends.
- stg shows what prd does. An event flows in stg by the same path and at the same pace as in prd.
- The environments differ in `env.hcl` alone (TPL-0015).
- A promise about cost can be checked after the first apply.

## Considered Options

- A schedule that sets every service of stg to zero tasks outside its working hours
- A relay that sleeps until an API signals a write
- A setting that stops the relay in stg
- No pause: a floor of 0.5 ACU, and an honest sentence

## Decision Outcome

Chosen option: "A schedule that sets every service of stg to zero tasks outside its working hours", because it leaves the path of an event as it is, stops what Fargate charges in those hours as well, and is a setting of the environment.

The rules are as follows.

- `env.hcl` may name working hours: the days of the week, a start, an end, and a time zone. An environment without them runs all the time. stg names them, and prd does not.
- Outside the working hours, a scheduled action of Application Auto Scaling sets every service of the environment to zero tasks: the web server, and the API, the relay, and the workers of each context. At the start of the hours it sets them back.
- With no task, nothing holds a connection, and the cluster pauses after its time to pause.
- A target of `make` starts the tasks of stg outside the hours, for a person who needs stg then (`make infra-start`). They stop again at the next end of the hours, which recurs on every day, also on a day without hours; `make infra-stop` stops them earlier.
- A deployment to stg starts the tasks, so that it can wait for them and test them. Terraform still owns the number of tasks of a service: outside the hours an apply sets it back, and the tasks run until the next end of the hours.
- The relay stays as it is. During the working hours the cluster of stg does not pause.
- The module `web` accepts zero tasks, as `context-service` already does.

### Consequences

- Good, because stg pays for no task and no capacity of the database for more than half of the week, with working hours of twelve hours on five days.
- Good, because the code and the path of an event are the same in both environments.
- Good, because the statement about cost says what is true: stg is cheap outside its hours, not whenever it is idle.
- Bad, because stg answers with an error of the load balancer outside its hours.
- Bad, because the first request of a morning waits for the tasks and for the database, which resumes in about 15 seconds, and in 30 seconds or more after a pause of more than a day.
- Bad, because the NAT gateway (TPL-0030), the load balancer, the VPC endpoints, and the storage of the database are charged in every hour.
- Bad, because messages that arrive outside the hours wait in their queues, and scheduled work that goes through a consumer waits with them (TPL-0036).
- Bad, because an alarm on running tasks must know the hours, or it fires every evening.

### Confirmation

- The tests of the modules assert that an environment with working hours has the two scheduled actions for every service, and that one without them has none.
- After the first apply of stg, a person looks at the events of the cluster in an hour outside the working hours, and finds the event of a pause. The guide for deployment says how, and names the metric that is zero while the instance is paused.
- A rule of the rehearsal (`rehearse/hours`) fails for a service of stg without its two scheduled actions, and for a service with one in an environment without working hours.
- `test-infra-hours` holds the targets that start and stop the tasks, against a stand-in for the AWS CLI.
- No check proves the pause in CI: it needs an account of AWS and an hour of waiting.

## Pros and Cons of the Options

### A schedule that sets every service of stg to zero tasks

- Good, because it needs no change to a process.
- Good, because Fargate charges nothing in those hours either.
- Bad, because stg is not there outside its hours unless someone starts it.

### A relay that sleeps until an API signals a write

- Good, because stg pauses whenever it is idle, also during the day.
- Bad, because it changes the main path of every event, in prd as well, to lower the cost of stg.
- Bad, because the pools of the APIs and of the workers must let go too, and each is one more thing that can keep the cluster awake.

### A setting that stops the relay in stg

- Good, because it is one setting.
- Bad, because no event flows in stg, so stg no longer shows what prd does.

### No pause

- Good, because nothing is built.
- Bad, because stg pays for capacity in every hour of the week.

## More Information

- [Scaling to zero ACUs with automatic pause and resume](https://docs.aws.amazon.com/AmazonRDS/latest/AuroraUserGuide/aurora-serverless-v2-auto-pause.html): an instance pauses after an interval without a connection that a user opened, 300 seconds at the least and by default; a paused instance has no instance charge, and storage is still charged; the events `RDS-EVENT-0370` to `RDS-EVENT-0374` and a value of zero of `ACUUtilization` show a pause. Read on 2026-12-10.
- [Scheduled scaling of Application Auto Scaling](https://docs.aws.amazon.com/autoscaling/application/userguide/application-auto-scaling-scheduled-scaling.html): a recurring action takes a cron expression and a time zone. Read on 2026-12-10. The pages that were read do not show an action that sets a service of Amazon ECS to zero tasks, so the implementation confirms it.
- TPL-0013 (the relay), TPL-0015 (`env.hcl`), TPL-0016 (the cluster).
- The implementation corrected the sentences on cost in TPL-0016 and in `infra/live/stg/env.hcl` on 2026-12-22.
- On 2026-12-22 the text was aligned with what is built. The key of `env.hcl` is `working_hours`, an object with `days`, `start`, `end`, and `time_zone`, and `null` in an environment without hours; stg names Monday to Friday, 08:00 to 20:00, Asia/Tokyo. Each service has a scalable target whose minimum and maximum are its number of tasks, an action at the end that sets both to zero, and one at the start that sets them back. The documentation of Application Auto Scaling says that a scheduled action sets the minimum and the maximum, that the capacity is moved into the new range, and that a service of Amazon ECS may have a minimum of zero (read on 2026-12-21). The alarm on the share of 5xx of the site counts nothing while the service of the web tasks wants no task: outside the hours the load balancer answers every request with 503. By the price list of Asia Pacific (Tokyo) of that day, the hours save about 71 dollars of about 291 a month in stg: the tasks and the capacity of the database. About 180 dollars are charged in every hour, 102 of them for the ten interface endpoints. The first apply of stg must show that the actions run, that the database pauses, that Container Insights reports a service without tasks, that CloudWatch takes the expression of the alarm, and what the action at the end does while a deployment is in progress.
- On 2026-12-22, TPL-0036 decided how scheduled work runs, and the consequence on scheduled work was made exact: work that goes through a consumer waits in the queue outside the hours, and a job that is a task of its own runs then as well.
- Since 2026-12-24 the sample job `summarize-usage` of Reservation runs at 03:00 in Tokyo, as a task of its own (TPL-0036). So stg starts one task each night, also outside its hours, and the database resumes for the run and pauses again five minutes after the task ended. A person who checks that the database pauses sees this resume every night.
