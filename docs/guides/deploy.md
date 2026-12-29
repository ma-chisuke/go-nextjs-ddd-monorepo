# Deploy to AWS

This guide prepares an AWS account for an environment, deploys to it, and explains what the workflows do afterwards.
The decisions behind it are in TPL-0014 to TPL-0018; the map is in [ARCHITECTURE.md](../../ARCHITECTURE.md).

The template was built without an AWS account.
Everything here passes the checks of [Without an AWS account](#without-an-aws-account), and nothing was applied to AWS yet.
[What the first apply must confirm](#what-the-first-apply-must-confirm) lists what those checks cannot prove.

## What an environment is

stg and prd are two AWS accounts with the same units, in `infra/live/<environment>/`.
A unit is a directory with a `terragrunt.hcl`; it has one Terraform state, and Terragrunt applies it with the module that `infra/live/_units/` names for it.

| Unit | Module | What it creates |
|---|---|---|
| `ci` | `github-oidc` | The roles that GitHub Actions assumes |
| `network` | `network` | The VPC, its subnets, the endpoints of the AWS services, and the NAT gateway of the web tasks |
| `registry` | `registry` | The image repositories |
| `database` | `database` | The Aurora cluster, the secrets of the roles of each context, and the task that prepares the database |
| `platform` | `platform` | The ECS cluster, the Service Connect namespace, the event bus with its archive, and the security group of the services |
| `keys` | `keys` | The secrets of the sessions of the web server, and the key pair with which each caller of an API signs its tokens |
| `contexts/<context>` | `context-service` | The services, the roles, the logs, the security group, and the event subscription of one context with its dead-letter queues, and the rules of the calls that it may make |
| `identity` | `identity` | The user pool of Amazon Cognito with managed login at its domain, the client of the web server, and a group for each role |
| `web` | `web` | The server of Next.js, the public load balancer with the bucket of its access log, and the rules of the calls that the server may make |
| `monitoring` | `monitoring` | The alarms, the dashboard, and the topic that the alarms notify ([Alarms](alarms.md)) |

- What differs between the environments is in `infra/live/<environment>/env.hcl`, and nowhere else. Every `terragrunt.hcl` is the same file, and `make check` fails when the two trees differ (`lint-infra-live`).
- What all environments share is in `infra/live/system.hcl`: the name of the system, the repository on GitHub, and the list of contexts.
- The versions of the providers are in `infra/live/providers.hcl`, with their checksums in `providers.lock.hcl`. After a change to the versions, run `make infra-lock`.
- Who may call an API is `x-callers` of its document (TPL-0033). `make gen` writes the APIs that `web` and each context may call into `infra/callers/<caller>.gen.json`, and the unit of the caller creates the rules of the security groups from it: the API of a context accepts port 8080 from the groups of its callers alone. The group of the services, which every task joins, reaches the endpoints of the VPC and calls no API.
- The keys are secrets of the unit `keys`, one for each generation in `key_generations` of `env.hcl` (TPL-0030). The units of web and of the contexts give each task the keys that it reads, and its execution role reads those alone: a caller its private key, an API the public keys of the callers that its document names, and web the secrets of the sessions too. [Replace a key](replace-a-key.md) changes a key.
- The web server signs a person in at the user pool of the unit `identity`, as a public client with PKCE and without a secret (TPL-0030). The unit of web gives its tasks the variables that name the provider, from the outputs of `identity` ([README of the module](../../infra/modules/identity/README.md)). The web tasks reach Amazon Cognito over the internet, through the NAT gateway of `nat_gateways` in `env.hcl`; the tasks of the contexts reach nothing outside the VPC.
- The tasks are charged by the hour of their vCPU and memory, and the database by the hour of its capacity, while they run. stg stops its tasks outside its working hours, and its database pauses then; the NAT gateway, the load balancer, and the endpoints are charged all the same ([Working hours](#working-hours) gives the arithmetic).
- The NAT gateway is charged by the hour, also while no task runs, and by the gigabyte that passes through it. In Asia Pacific (Tokyo), with its public IPv4 address, that is about 49 USD a month for each environment before the data, at the prices of December 2026 ([Amazon VPC pricing](https://aws.amazon.com/vpc/pricing/)).
- Each interface endpoint is charged by the hour for each zone in which it has a network interface, also while no task runs, and by the gigabyte that passes through it: in Asia Pacific (Tokyo), 0.014 USD an hour and 0.01 USD a gigabyte in December 2026 ([AWS PrivateLink pricing](https://aws.amazon.com/privatelink/pricing/)), about 10 USD a month for each endpoint in each zone. The endpoints `xray` and `monitoring`, through which the collector in every task sends the spans and the metrics (TPL-0035), add about 20 USD a month in stg, with one interface each, and about 61 USD in prd, with one in each of three zones.
- The spans are charged as logs, by the gigabyte that X-Ray writes to the log group of each service (0.76 USD), and the metrics by the gigabyte that CloudWatch takes over OTLP (0.50 USD), in Asia Pacific (Tokyo) in December 2026 ([Amazon CloudWatch pricing](https://aws.amazon.com/cloudwatch/pricing/)). An idle environment still sends the metrics of every process once a minute, and the web server makes a span for each health check of the load balancer and of ECS. `trace_sampling_ratio` of `env.hcl` keeps all the traces in stg and a tenth in prd ([Observe the backend and the web server](observe.md#in-aws)).
- The archive of the bus is charged by the gigabyte of the events that enter it (0.13 USD) and by the gigabyte that it stores each month (0.025 USD), and a replayed event as a new event of the bus (1 USD for each million). The access log is charged for its delivery to the bucket, 0.38 USD a gigabyte by the price list of Amazon CloudWatch and nothing by the announcement of the feature ([Observe](observe.md#the-access-log-of-the-load-balancer) says which to count on); its bucket is charged for what it stores (0.025 USD a gigabyte a month) and its requests (0.0047 USD for each thousand writes), and its key 1 USD a month. These are the prices of Asia Pacific (Tokyo) in December 2026 ([Amazon EventBridge pricing](https://aws.amazon.com/eventbridge/pricing/), [Amazon S3 pricing](https://aws.amazon.com/s3/pricing/), [AWS KMS pricing](https://aws.amazon.com/kms/pricing/)). An event of the samples is about 1 KB, so a million events cost about 0.14 USD in the archive; a line of the access log is about 1 KB before gzip, so the lines of a million requests cost a cent or less to store for 30 days, and up to 0.38 USD to deliver. The dead-letter queues of the targets cost nothing while they are empty: SQS charges for requests, and the alarms read their metrics for free.
- The alarms cost 0.10 USD a month for each metric that a classic alarm reads, four for the share of 5xx, two for the tasks of each service and for the lost events of each rule of the bus, and one for each other alarm, and 0.10 USD for each PromQL alarm and 0.01 USD for each million samples that it scans. The first ten metrics of alarms of an account cost nothing. The dashboard costs 3 USD a month beyond the first three of an account, and the key of the topic 1 USD a month. These are the prices of Asia Pacific (Tokyo) in December 2026 ([Amazon CloudWatch pricing](https://aws.amazon.com/cloudwatch/pricing/), [AWS KMS pricing](https://aws.amazon.com/kms/pricing/)). The alarm on the tasks reads Container Insights, which the module `platform` turns on and which is charged for its own metrics ([Alarms](alarms.md#fewer-tasks-than-wanted)).

<!-- init:remove:begin -->
With the samples, the alarms of stg read 28 metrics and those of prd 29, beside one PromQL alarm in stg and two in prd: with the key, about 3.90 USD a month in stg and 4.10 USD in prd, less 1 USD for the free metrics, and with a dashboard that is one of the first three.

<!-- init:remove:end -->
## Prepare an account

Do this once for stg, and once for prd, with the name of the environment in place of `stg`.

1. **Fill in the environment.** In `infra/live/stg/env.hcl`, replace the placeholders: the account ID, the Region and its Availability Zones, the domain name of the site and the ID of its public hosted zone in Amazon Route 53, and each value that a context reads, such as the address that its mail comes from. In `infra/live/system.hcl`, set the name of the system, which starts the name of the state bucket, and the repository.
2. **Verify the mail identity, if a context sends mail.** In Amazon SES, in the Region of the environment, verify the domain that the mail comes from, and ask for production access. In the sandbox, SES sends only to verified addresses.
3. **Create the state bucket and the roles.** With credentials that have administrator access to the account:

   ```sh
   make infra-bootstrap ENV=stg
   ```

   It creates the S3 bucket of the Terraform state, then applies the unit `ci` and prints the ARNs of the roles: `github-plan`, `github-deploy`, and, where `env.hcl` says `smoke_test = true`, as in stg, `github-smoke`. Terraform asks before it applies.
4. **Tell GitHub.** In the settings of the repository:
   - Create the Environment `stg`, and allow deployments from `main` only. For `prd`, also require a reviewer: the job of prd then waits for that person.
   - Create the Environment `stg-smoke`, and allow deployments from `main` only. The job of [the smoke test](#the-smoke-test) runs in it, and the role `github-smoke` trusts a job of it alone.
   - Set the repository variables `AWS_REGION`, `AWS_PLAN_ROLE_ARN_STG`, `AWS_DEPLOY_ROLE_ARN_STG`, and `AWS_SMOKE_ROLE_ARN_STG` (for prd, the two variables that end in `_PRD`: prd has no role of a smoke test). They are not secrets. Until the variable of a role is set, the job that needs it is skipped. The job of prd needs the smoke test of stg, so prd is not deployed until `AWS_SMOKE_ROLE_ARN_STG` is set.
   - A private repository on the GitHub Free plan cannot do this step: an Environment takes no rule there. "Users with GitHub Free plans can only configure environments for public repositories" ([Managing environments for deployment](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments), read on 2026-12-29). A job of any branch could then name the Environment and assume `github-deploy` (an inference: GitHub creates an Environment that a workflow names, without a rule). In such a repository, leave the variables of the roles unset, so that their jobs stay skipped, and deploy stg from your machine ([Deploy](#deploy)). What a workflow alone shows then stays open in [What the first apply must confirm](#what-the-first-apply-must-confirm): the subjects of the tokens, the plan with the read-only role, and the job of the smoke test. prd deploys through the workflow alone, so it needs a public repository or a paid plan.

<!-- init:remove:begin -->
With the samples, `env.hcl` holds the address that the mail of Notification comes from, `mail_from`, and the identity that covers it, `mail_identity`. Step 2 verifies the domain of `mail_identity`.

<!-- init:remove:end -->
## Deploy

After the preparation, a merge into `main` deploys: the workflow `Deploy` runs `make deploy ENV=stg`, then the smoke test of stg in a job of its own, `make smoke-deployed ENV=stg` ([below](#the-smoke-test)), and then, after the approval, `make deploy ENV=prd`.
You can run the first deployment of stg from your machine instead, with Docker and with credentials of the account. `make deploy ENV=prd` refuses to run outside the workflow.

A deployment does five things, in this order (`tools/scripts/infra.sh`):

1. It applies the unit `registry`, then builds and pushes each image whose tag the registry does not hold (`tools/scripts/images.sh`).
2. It applies the units `network`, `database`, and `platform`.
3. It runs the task that prepares the database, and waits for it: `db/bootstrap.sql`, the passwords of the roles, and the `schema.sql` of every context with pgschema, as `make db-up` does locally.
4. It applies every unit.
5. It waits until every service is steady on the deployment that step 4 started, and fails otherwise ([below](#the-wait-for-steady-services)).

The tag of an image is a hash of the files that the image is built from.
A change to one context therefore changes the task definition of that context alone, and step 4 restarts only its services; the other contexts keep running.
A service whose new tasks do not become healthy is rolled back by ECS (the deployment circuit breaker).

Step 3 changes the schema before step 4 starts the new code, while the old code still runs.
A schema change must therefore work with both: add first, and remove in a later deployment ([change a schema](change-a-schema.md)).

### The wait for steady services

The apply of a unit ends when ECS has taken the new task definition of its service, before a new task runs; step 5 waits for the rest (TPL-0035, `tools/scripts/infra-steady.sh`).
Every 15 seconds, it reads every service that ECS lists in the cluster of the environment, so a service of a new unit needs no edit.
A service is steady when it has one deployment, completed, with as many tasks running as it wants, none for a service that wants none, and no service deployment since the apply began has been rolled back or stopped.
A service that ECS rolled back runs its old task definition with one completed deployment, as a steady service does; only its service deployment tells that the new one failed, and the step fails the service on it.
A service whose task definition did not change gets no deployment, and is steady at once when it runs the tasks that it wants. One that lacks a task for another reason holds the step until it has them, and fails it at the limit: a deployment that changes nothing fails too while a service is not steady.

The step waits 15 minutes at most: longer than the slowest deployment of the modules that can still succeed, with the circuit breaker allowing two failed tasks before a healthy one.
The comment above `steady_seconds` in `tools/scripts/infra.sh` gives the arithmetic, and the values that call for a longer wait.
A service that is still in progress at the limit fails the step too, while ECS goes on with it.

When a service is not steady, the step checks every other one, and then fails, and so does the job of the workflow `Deploy`.
For each service that is not steady, the log of the job holds lines that start with `infra: <service>:`: why, its deployments, its last five events, and why its last stopped task stopped, with the exit code or the reason of each of its containers.
The last line names the services, and points to [A deployment failed](alarms.md#a-deployment-failed), which says what to look at.
A failed step leaves every unit applied: the state of Terraform holds the new task definition, and a service that ECS rolled back runs the old one.
The AWS provider reads the task definition of a service back from ECS, so the next plan of its unit shows the service to be updated to the new task definition once more, and the next deployment starts it again (inference from the source of the provider, version 6.74.0, and from AWS Emulator; the first apply confirms it).
So nothing is undone by hand: fix the cause in a pull request, or revert the change that broke the service, and the merge deploys again.

The wait is a step of the script, not the attribute `wait_for_steady_state` of each service: the attribute would hold the apply of a unit, and of the units after it, until its service is steady, and would end a failed deployment with an error of the apply that gives the reason of the service deployment alone, where the step checks every service and prints its events and stopped tasks.

### The smoke test

A steady service has started; it may still fail a person.
So after the job of stg, the job `smoke stg` runs `make smoke-deployed ENV=stg`, which does what a person does through the public entry of stg (TPL-0035, `tools/scripts/smoke-deployed.sh`).
The job of prd needs both jobs: prd waits until the smoke test passed, and then for the approval of a person. prd runs no smoke test, and `make smoke-deployed` refuses it, because the test makes a user, and its scenarios make what a person makes.

The smoke test does not run in the job that deploys.
It installs the dependencies of the frontend and runs a browser: code that nobody of this repository wrote.
So its job has a GitHub Environment of its own, `stg-smoke`, and signs in as the role `github-smoke`. That role may create and delete users in the user pool and read the log groups of stg, and nothing else (`infra/modules/github-oidc`).
A token of that job cannot become the role that deploys, which trusts a job of the Environment `stg` alone.
In the job, the script gives the credentials to the AWS CLI alone: pnpm, Playwright, and the browser start without them.

The role `github-smoke` cannot read the state of Terraform.
So the job of stg ends with `make smoke-inputs ENV=stg`, which reads what the test must know from the outputs of the units, and GitHub hands it to the job of the smoke test as outputs of the job: the address of the site, the id of the user pool, and the log group of each context. None of them is a secret.

The test does this, in this order:

1. It takes the address of the site, output `url` of the unit `web`, and the user pool, `user_pool_id` of `identity`: in the workflow from the job of stg, and by hand from the state.
2. It asks the site for `/healthz`. When the site does not answer 200, the test fails before it makes anything: outside the working hours, stg runs no task ([below](#run-the-smoke-test-by-hand)).
3. It deletes each user of the smoke test that is more than an hour old, which a run that died left. Then it creates the user of the run, `success+smoke-<time>-<hex>@simulator.amazonses.com`: confirmed, with a verified address, a permanent password made for the run, and of every group of the user pool, so that a scenario may do what any role may. Amazon Cognito sends it no mail.
4. It runs the scenarios of `frontend/e2e/` tagged `@deployed` in Chromium against the site, as that user. They sign in at the managed login of Amazon Cognito, and then do what they do against the local system, through the same pages.
5. It deletes the user, also when a scenario failed.
6. It waits until the log of each context that sends a mail that a scenario expects names the sending of that mail, for 3 minutes at most. The log group is the output `log_group_name` of the unit `contexts/<context>`.

When no scenario is tagged `@deployed`, the test passes before step 2 and makes nothing; when a file of scenarios does not load, it fails there with the error of Playwright.

<!-- init:remove:begin -->
With the samples, one scenario is tagged: a person registers a room, books it, reschedules, and cancels, gets three mails from Notification, and retires the room. The reservation is cancelled by then, so the retirement sends no mail.

<!-- init:remove:end -->
The mails go to the mailbox simulator of Amazon SES, which accepts them, and which no one reads; Amazon SES takes them also while the account is in the sandbox ([Using the mailbox simulator manually](https://docs.aws.amazon.com/ses/latest/dg/send-an-email-from-console.html): "You can use the mailbox simulator even if your account is in the Amazon SES sandbox", read on 2026-12-22).
So the test waits for the record of the sending instead: the line `use case` that the context writes for each change (TPL-0035), with the id of the aggregate that the mail is about in `aggregate_id`, the fact whose mail it is in `fact_id`, and `outcome` `succeeded`.
The test counts the different facts of the aggregate whose line succeeded, and needs as many as the scenario expects mails: a line about another aggregate never counts, and an event that came twice counts once.
The comment above `mail_seconds` in `tools/scripts/infra.sh` gives the arithmetic of the 3 minutes: one failed handling of an event and its second try fit in them.

#### When the smoke test fails

The job `smoke stg` fails at the step `make smoke-deployed`, and prd is not deployed.
stg runs the new version all the same: the test reads what the deployment did, and changes nothing back.

- **Look first** at the log of the step. Playwright names the scenario and the step of it that failed, such as `sign in` or `the mails`, with its error; then the line `smoke: what the page showed when the scenario failed` gives the text and the fields of the page at that moment. A wait that ended without a mail names the id of the aggregate, how many of its mails the log names, and the lines that did not succeed; find them with the query on `aggregate_id` of [Find the lines](observe.md#find-the-lines).
- **Nothing else is kept.** Against AWS, Playwright records no trace and writes no report in HTML: a trace holds the value of every field of each page, the password at the sign-in included. The workflow uploads nothing from the runner (TPL-0018).
- **Then** fix the cause in a pull request, or revert the change that broke the site, as after [A deployment failed](alarms.md#a-deployment-failed). A failure at the sign-in that the change did not cause, such as a page of managed login that differs from what `frontend/e2e/support.ts` reads, is fixed there.

The password is in no log and no file of the repository: the script makes it on the runner, writes it to a file that only the user of the runner can read, gives the AWS CLI and Playwright the name of that file, and deletes it at the end. GitHub Actions masks it in the log of the job. Playwright types it with an action that writes nothing to its log, and empties the field before it reports a failure at the sign-in, because the snapshot of a failed page holds the value of each field. The script deletes any file of Playwright that holds the password all the same, and fails the run when there was one.

#### Run the smoke test by hand

With credentials of the account of stg that may read the state of Terraform, and with the tools of `make setup`:

```sh
make smoke-deployed ENV=stg
```

Outside the working hours, the tasks of stg are stopped, and the test fails at `/healthz` without making anything. Start stg first with `make infra-start ENV=stg` ([Start or stop stg by hand](#start-or-stop-stg-by-hand)). A run after a deployment of the workflow finds stg running at any hour, because a deployment outside the hours starts the tasks ([A deployment outside the hours](#a-deployment-outside-the-hours)).
A run by hand reads the site, the user pool, and the log groups from the state itself; the role `github-smoke` cannot, so a person runs the test with the credentials that they use for `make infra-plan`, and with the actions on the user pool that [the README of the module](../../infra/modules/github-oidc/README.md) lists.
A run by hand while the workflow deploys stg is safe: a run deletes its own user and the users that are more than an hour old, never the user of a run under way.

#### What the smoke test leaves in stg

- **After a run that passed:** what the scenarios made and did not remove. The user is gone.
- **After a run that failed:** what the scenarios made before the step that failed. The user is gone.
- **After a run that died,** when the runner stopped before the end: the user too, until a run more than an hour later deletes it. Its password was in a file of that runner alone.

<!-- init:remove:begin -->
With the samples, each run retires its room as its last step, so the room leaves the list of rooms of stg. The room, retired, and its cancelled reservation stay, because no API removes a room or a reservation, and no new room can take the name `E2E room-<uuid>`. A run that failed before the retirement leaves its room in the list, and a run that failed after the booking leaves the reservation confirmed, for the next day. Notification keeps the record of each mail, with the address of the simulator, as it keeps every record.

<!-- init:remove:end -->
A run costs little: one monthly active user of Amazon Cognito, free within the 10,000 of an account a month and 0.015 USD each beyond them ([Amazon Cognito pricing](https://aws.amazon.com/cognito/pricing/), Essentials, read on 2026-12-22); the mails to the simulator, charged as other mails, 0.10 USD for each 1,000 ([Amazon SES pricing](https://aws.amazon.com/ses/pricing/), read on 2026-12-22); and the minutes of the job, about five more than the deployment (an inference; the first apply shows them).

## Working hours

`working_hours` of `env.hcl` names when the services of an environment run (TPL-0034).
stg runs them from 08:00 to 20:00 in Tokyo, Monday to Friday; prd has `null`, and its services run all the time.

The modules `web` and `context-service` give every service that they create a scalable target of Application Auto Scaling and two scheduled actions ([README of context-service](../../infra/modules/context-service/README.md#working-hours)):
`<service>-stop` sets the minimum and the maximum capacity of the service to 0 at the end, every day, and `<service>-start` sets both to its desired count at the start, on the days of `days`.
A new context gets them with no edit, and an environment without working hours gets none.

Outside the hours:

- Every service runs no task. The site answers every request with 503, because the load balancer has no target.
- The database pauses. With `min_acu = 0`, Aurora pauses an instance five minutes after its last connection closed, and resumes it at the next connection, in about 15 seconds, or in 30 seconds or more after a pause of more than a day ([Pausing for Aurora Serverless v2](https://docs.aws.amazon.com/AmazonRDS/latest/AuroraUserGuide/aurora-serverless-v2-auto-pause.html), read on 2026-12-21). While tasks run, their pools keep connections open, so the database pauses only while no task runs.
- An event waits: in the outbox, when the relay stopped before it published the event, or in the queue of its consumer, which keeps it for `retention_days` of the subscription. The relay and the worker take it at the start.
- A job of the way `queue` waits too: its schedule puts an invocation on the queue of its context all night, and the consumer runs them at the start. A job of the way `task` runs at its time: its task connects to the database, which resumes for the run and pauses again five minutes after the task ended. Its task belongs to no service, so neither the actions of the hours nor `make infra-stop` stop it ([Add a scheduled job](add-a-job.md#choose-the-way)).
- The alarms that a service without a task would set off count nothing, or are left out; [Alarms](alarms.md#outside-the-working-hours) says what each alarm does.

### Start or stop stg by hand

To use stg outside its hours, start it from your machine, with credentials of its account:

```sh
make infra-start ENV=stg
```

It does what the start of the hours does, at another time (`tools/scripts/infra-hours.sh`): for every service of the cluster, it sets the scalable target to the capacity of `<service>-start`, and the service to that count.
It then waits until every service is steady, as step 5 of a deployment does.
The tasks run until the next end of the hours, which recurs every day, Saturday and Sunday included.

`make infra-stop ENV=stg` does what the end does: it stops every service until the next start, such as when you are done on a Saturday morning, so that the tasks do not run until the evening and the database pauses.
Both refuse an environment without working hours, such as prd, whose services have no schedule to go back to, and both stop before they change anything when a service lacks its scheduled action: deploy first.

### A deployment outside the hours

Terraform still owns the desired count: the scalable target has the desired count of the service as its minimum and its maximum, and no `ignore_changes` hides a change of either.
Outside the hours, the action at the end has set both, and the count of the service, to 0.
So a plan of stg then shows every service and every scalable target to be updated back to the count of `env.hcl`, even when nothing else changed, and an apply sets them back.
A deployment outside the hours therefore starts every service, step 5 waits for its new tasks as it does by day, and the tasks run until the next end of the hours: a merge at 22:00 runs stg until 20:00 of the next day, unless `make infra-stop ENV=stg` stops it sooner.
This is an inference from the source of the AWS provider, version 6.74.0: it reads the desired count of a service and the capacity of a scalable target back from AWS, and sends a change of either; the first apply confirms it ([What the first apply must confirm](#what-the-first-apply-must-confirm)).
During the hours, the schedule and `env.hcl` agree, and the plan shows no change for them.

A change of `desired_count` is deployed as before: during the hours the services run the new count at once, and outside them the deployment starts them with it. The next start uses it too, because the apply updates the action.
prd has no scalable target, and a change of its `desired_count` takes effect as before.

### The times and the time zone

`time_zone` is the name of a zone of the IANA database, such as `Asia/Tokyo`: Application Auto Scaling takes "the canonical names of the IANA time zones supported by Joda-Time" ([Schedule recurring scaling actions using cron expressions](https://docs.aws.amazon.com/autoscaling/application/userguide/scheduled-scaling-using-cron-expressions.html), read on 2026-12-21).
In a zone with daylight saving time, AWS moves the actions with the clock; the documentation does not say what an action does at a time that the change skips or repeats, so keep `start` and `end` out of those hours.
An action runs within seconds of its time, at a precision of a minute ([How scheduled scaling works](https://docs.aws.amazon.com/autoscaling/application/userguide/scheduled-scaling-policy-overview.html), read on 2026-12-21), and the services do not start or stop at the same second.
To change the hours, change `working_hours` in `env.hcl` and deploy: the apply updates the actions in place.

### The cost of stg with and without working hours

The working hours stop the charges of the tasks, by the hour of their vCPU and memory, and of the capacity of the database, by the hour of its ACU.
The NAT gateway, the load balancer with its public IPv4 addresses, the interface endpoints, and the alarms are charged by the hour or by the month whether a task runs or not.
The storage of the database (0.12 USD a GB-month), its backups beyond the size of the database (0.023 USD a GB-month), its I/O (0.24 USD for each million requests), the data through the NAT gateway and the endpoints, the LCU of the load balancer, the logs, the spans, and the metrics are charged by use; the logs, the spans, and the metrics of idle tasks stop outside the hours too.
Without working hours, the database never pauses, because the tasks keep their connections open.
The capacity of a running instance whose minimum is 0 ACU is not documented; the arithmetic counts 0.5 ACU, the smallest step of Aurora Serverless v2, and the first apply shows it ([What the first apply must confirm](#what-the-first-apply-must-confirm)).

The prices are those of the price list of AWS for Asia Pacific (Tokyo), read on 2026-12-21 (`https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/<service>/current/ap-northeast-1/index.json`).
A month is 730 hours, and the working hours of stg are 60 of the 168 hours of a week: 730 × 60 / 168 = 260.7 hours a month.

<!-- init:remove:begin -->
With the samples, stg runs five tasks, each of 0.25 vCPU and 0.5 GB: 5 × (0.25 × 0.05056 + 0.5 × 0.00553) = 0.077025 USD an hour.

| Charged | Price | Without working hours, USD a month | With them |
|---|---|---|---|
| The five tasks on Fargate | 0.05056 USD a vCPU-hour, 0.00553 USD a GB-hour | 0.077025 × 730 = 56.23 | 0.077025 × 260.7 = 20.08 |
| The database at 0.5 ACU while it runs (an inference) | 0.15 USD an ACU-hour | 0.075 × 730 = 54.75 | 0.075 × 260.7 = 19.55 |
| The NAT gateway and its public IPv4 address | 0.062 USD and 0.005 USD an hour | 0.067 × 730 = 48.91 | 48.91 |
| The load balancer, before its LCU | 0.0243 USD an hour | 0.0243 × 730 = 17.74 | 17.74 |
| The public IPv4 addresses of the load balancer, one in each of the two zones (an inference) | 0.005 USD an hour each | 2 × 0.005 × 730 = 7.30 | 7.30 |
| Ten interface endpoints, with one network interface each | 0.014 USD an hour each | 10 × 0.014 × 730 = 102.20 | 102.20 |
| The alarms and the key of their topic | See [What an environment is](#what-an-environment-is) | 3.90 | 3.90 |
| Total | | 291.03 | 219.68 |

So the working hours save about 71 USD a month, a quarter of the bill, and 180.05 USD of the 219.68 are charged whether a task runs or not.
The job `summarize-usage` of Reservation, a task of its own every night at 03:00 in Tokyo, wakes the database outside the hours, which pauses again five minutes after the run: about 3 hours a month at 0.5 ACU, 0.23 USD, and a task of a minute or less each night, less than a cent: the table leaves both out.

<!-- init:remove:end -->
## After the first apply

The first deployment of an environment creates the user pool `<environment>-identity`, the domain of its managed login, `<system>-<environment>-<account ID>.auth.<Region>.amazoncognito.com`, the client of the web server, and a group for each role in `groups` of `infra/live/_units/identity.hcl`.
It creates no person, so at first nobody has a role. Give the first person a role by hand:

1. **Sign up.** Open the site, choose to sign in, and sign up on the screen of managed login with an email address and a password. Confirm the address with the code that Amazon Cognito sends there.
2. **Add the person to a group.** With credentials of the account of the environment:

   ```sh
   pool=$(aws cognito-idp list-user-pools --max-results 60 \
     --query "UserPools[?Name=='stg-identity'].Id" --output text)
   aws cognito-idp admin-add-user-to-group --user-pool-id "$pool" \
     --username person@example.com --group-name staff
   ```

   The email address names the person, because it is the name with which the person signs in. The output `user_pool_id` of the unit `identity` also holds the ID of the user pool.
3. **Sign in again.** Amazon Cognito lists the groups of a person in the ID token of each sign-in, and the web server keeps the roles of a sign-in in its session until the session ends. A group counts from the next sign-in; so does its removal, with `admin-remove-user-from-group`.

A person with a role adds no other person to a group: an operator does, in the same way.
Some changes to the user pool, such as the attribute with which a person signs in, replace it, and a new user pool holds no person; the plan shows the user pool as `must be replaced`.
Where `deletion_protection` of `env.hcl` is true, as in prd, Amazon Cognito refuses to delete the user pool, so such an apply fails before it loses a person.

### The mail of the user pool

Amazon Cognito sends the mail of the user pool itself, the codes of a sign-up and of a forgotten password, from `no-reply@verificationemail.com`.
It sends at most 50 of them a day for each AWS account, a limit that AWS does not raise and that resets daily at 09:00 UTC ([Quotas in Amazon Cognito](https://docs.aws.amazon.com/cognito/latest/developerguide/quotas.html)).
That serves stg and a first trial, not a product: "For typical production environments, the default email limit is below the required delivery volume" ([Email settings for Amazon Cognito user pools](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-email.html)).
A product sends the mail through Amazon SES instead, and its limits are then those of Amazon SES in the account:

1. Verify the domain or the address of the mail in Amazon SES, and move the account out of the sandbox, as step 2 of [Prepare an account](#prepare-an-account) does for a context. The identity must be in a Region that Amazon Cognito allows for the Region of the user pool; for Asia Pacific (Tokyo), that is Tokyo, US East (N. Virginia), US West (Oregon), or Europe (Ireland).
2. Give `aws_cognito_user_pool` in `infra/modules/identity/main.tf` an `email_configuration` with `email_sending_account = "DEVELOPER"`, the ARN of the identity in `source_arn`, and the address in `from_email_address`, from a new value of `env.hcl`.
3. Apply. Amazon Cognito then creates a service-linked role with the credentials of the apply, which the role `github-deploy` may do.

## Read the plan of a pull request

The workflow `Plan` runs `make infra-plan` for stg and for prd on a pull request that changes the infrastructure, a context, the frontend, or the database.
The log of each job shows what a merge would change in that environment, unit by unit.
A job signs in as `github-plan`, which can read and cannot change.
A pull request from a fork gets no plan: GitHub gives it no token.
Outside the working hours of stg, its plan also shows every service and every scalable target to be set back to its count: the schedule changed them, not the pull request ([A deployment outside the hours](#a-deployment-outside-the-hours)).

## Change an environment

| To change | Edit | Then |
|---|---|---|
| A value of one environment, such as the capacity of the database | `infra/live/<environment>/env.hcl` | Every `env.hcl` sets the same keys |
| What a unit creates, in every environment | `infra/live/_units/<unit>.hcl`, or its module in `infra/modules/` | `make gen` after a change to a module |
| The units of a new context | `infra/live/_units/contexts/<context>.hcl`, the same `terragrunt.hcl` in each environment, and `contexts` in `system.hcl` | [Add a context](add-a-context.md) |
| The version of a provider | `infra/live/providers.hcl` | `make infra-lock` |
| What the tasks may reach outside AWS | `nat_gateways` of `infra/live/<environment>/env.hcl`, and a rule in the security group of the task | See the README of `infra/modules/network`. A rule that names an address outside the VPC in another group than that of web fails `rehearse-infra` (`rehearse/egress`) |
| The roles | `groups` of `infra/live/_units/identity.hcl`, and the code that names them | An operator adds people to a new group ([After the first apply](#after-the-first-apply)) |
| The domain of the sign-in, or the mail of the user pool | `infra/modules/identity` | The [README of the module](../../infra/modules/identity/README.md), and [The mail of the user pool](#the-mail-of-the-user-pool) |
| Who may call an API | `x-callers` of the API document, with the client of the caller | `make gen`, which writes `infra/callers/`; [Depend on another context](depend-on-a-context.md). A caller that called no API before needs its entry in `key_generations.api_token` of every `env.hcl` |
| A key | `key_generations` of `infra/live/<environment>/env.hcl` | [Replace a key](replace-a-key.md), in three pull requests |
| When the services run | `working_hours` of `infra/live/<environment>/env.hcl`, or `null` for all the time | [Working hours](#working-hours) |
| Who receives the alarms | `alarm_subscribers` of `infra/live/<environment>/env.hcl` | A subscriber by mail confirms the subscription from the mail of SNS ([Alarms](alarms.md#receive-the-notifications)) |
| An alarm or a threshold | `infra/modules/monitoring`, or `thresholds` in `infra/live/_units/monitoring.hcl` | [Alarms](alarms.md#tune-a-threshold) |
| For how long the archive keeps the events, or the bucket the access log | `event_archive_retention_days` or `access_log_retention_days` of `infra/live/<environment>/env.hcl` | Keep the archive at or below the shortest retention of the consumers ([Change an event](event-changes.md#keep-personal-data-for-a-limited-time)), and the access log no longer than a look into a fault needs it ([Observe](observe.md#the-access-log-of-the-load-balancer)) |

## Without an AWS account

Three checks run the environments without an account, and CI runs them on every pull request that touches the infrastructure.

- `make validate-terraform` validates each module and runs its tests (`tests/*.tftest.hcl`), which plan against a mock of the AWS provider.
- `make validate-live` runs `terraform validate` in every unit, as Terragrunt builds it, with the outputs of the other units mocked (`infra/live/mocks.hcl`). One environment stands for all, because they have the same units. It needs no Docker.
- `make rehearse-infra` applies the units of stg to AWS Emulator, in the order of a deployment, and plans the units of prd against it. A module that does not apply, a unit that reads an output that another unit does not have, or a value of an `env.hcl` that a module rejects fails here. It then compares every rule on port 8080 of the security groups of the tasks of stg with `infra/callers/`, and fails on a call that a list names and no rule lets through, and on a rule that no list names (`rehearse/callers`). It also fails on a rule of those groups that names an address outside the VPC, other than HTTPS from the web tasks to the provider (`rehearse/egress`), and on a task definition of a service of stg, or of a job that a schedule of stg starts, without the collector of OpenTelemetry, with a collector that is not essential, or with a process that does not wait for the collector or does not send to it at `http://127.0.0.1:4318` (`rehearse/collector`). Last, it fails on a service, a dead-letter queue, or a rule of stg without an alarm, on the target of a rule without a dead-letter queue or a retry policy, on the dead-letter queue of a target without its alarm or with a policy that does not let EventBridge send to it, on an alarm that does not notify the topic of the alarms on `ALARM` and on `OK`, on a topic that is not encrypted, on policies of the topic or of its key that do not let CloudWatch and EventBridge in, on a schedule of a job without a dead-letter queue or a retry policy of its own, without a rule that sends a failed deployment to the topic, and on a schedule that starts a task when no rule sends a failed task to the topic (`rehearse/alarms`). It also fails on a service of stg without its two scheduled actions of the working hours, and on a service of an environment without working hours with one (`rehearse/hours`).

The rehearsal is not a deployment. The emulator keeps what Terraform creates and runs no container, so the rehearsal pushes no image and prepares no database, and three inputs differ from AWS: the emulator knows Aurora PostgreSQL up to version 17, it lacks the endpoint of the API of Amazon SES, and it never issues a certificate, so the rehearsal requests one itself and hands it to the unit `web`.
The emulator keeps the rules of the security groups and enforces none, so the rehearsal proves which rules the units create, not that a task reaches an API or is refused.
In the same way, it keeps the policy of each VPC endpoint, with the account of the emulator in its conditions, and no request passes through an endpoint: the rehearsal proves that the policies apply, not what they let through.
It keeps the user pool and its client, and does not serve the screens and the endpoints of the domain of a user pool: the rehearsal proves that the unit `identity` applies, and no check signs a person in at Amazon Cognito. The scenarios in a browser sign a person in at the provider of the local system ([Run the services locally](run-locally.md)).
Without an image in its own registry, the emulator stops every task of the rehearsal (`CannotPullContainerError`), and the circuit breaker fails every deployment; so the rehearsal does not do step 5 of a deployment, which would fail on every service, and `make test-infra-steady` tries the verdict of the step on answers of ECS in the form of its API Reference instead.
It keeps the scalable targets and the scheduled actions of the working hours, and runs no action at its time: the rehearsal proves that every service has both actions, not that they stop and start it. `make test-infra-hours` tries `make infra-start` and `make infra-stop` on answers in the form of the API Reference of Application Auto Scaling.
It keeps the schedules of the jobs, which a rehearsal does not wait for. For a job of the way `task`, it keeps the task definition `stg-<context>-job-<job>`, which no service runs, the schedule `<job>` of the group `stg-<context>`, which targets the cluster `stg` with that task definition, the subnets, and the security groups, and the rule `stg-job-failed`, which matches the family of the task definition and sends to the topic: the rehearsal proves that they apply and name each other, not that Scheduler starts the task at its time, that its role may start it, or that ECS sends the events that the rule matches. A test of `platform/job` tries the pattern of that rule on AWS Emulator.
It keeps the alarms and evaluates none, and keeps the topic and sends no mail: the rehearsal proves that each alarm exists and names the topic, and that the policies apply, not that an alarm fires or that a notification arrives.
It keeps the retry policy and the dead-letter queue of each target, the archive of the bus with the rule that EventBridge adds for it, and the bucket of the access log with its key, its policy, its lifecycle, and the delivery of CloudWatch Logs. No request reaches its load balancer, so it delivers no access log, and the rehearsal sends no event that a rule cannot deliver and replays none. It stores the dashboard with its widgets of type `chart`, and answers that it does not know that type, a message that the AWS provider does not take for an error.
`make test-db-image` covers the task that prepares the database: it builds the image and runs it against the local PostgreSQL.
The emulator does not serve the OTLP endpoints of X-Ray and CloudWatch. `make test-collector-image` builds the image of the collector, runs it as a task runs it, and sends it a span and a metric; a stand-in of the two endpoints checks that the collector sends each to its path, in protobuf compressed with gzip, with a valid signature for its service and Region, and the span with the headers that name its log group and stream. It proves what the collector sends, not that AWS takes it.
The scenarios tagged `@deployed` run in `make e2e` against the local system, every step but two: they sign in at the stand-in provider, not at the managed login, and Mailpit catches their mails, where AWS has a line of the log to wait for. `make test-smoke-deployed` tries the rest of [the smoke test](#the-smoke-test) with stand-ins for the AWS CLI, pnpm, and curl, on answers in the form of the API References of Amazon Cognito and CloudWatch Logs: the refusal of prd, the user deleted also after a failed scenario, the users that runs which died left, a file of Playwright that holds the password, and the count of the mails, in which a line about another aggregate does not count.

<!-- init:remove:begin -->
With the samples, the job of the way `task` is `summarize-usage` of Reservation: the rehearsal applies the task definition `stg-reservation-job-summarize-usage`, the schedule `summarize-usage` of the group `stg-reservation`, and the rule `stg-job-failed`, and checks that the task definition runs a collector and a process that sends to it.

<!-- init:remove:end -->
## What the first apply must confirm

- **The endpoints take their policies.** Before the first apply, ask AWS whether the service of each endpoint of the unit `network` accepts an endpoint policy. The documentation does not say so for `ecs-agent` and `events` ([README of the module](../../infra/modules/network/README.md)). Every line must end in `True`. A service that answers `False` takes no policy, so TPL-0033 cannot hold for its endpoint: [report it to the template](template-feedback.md) before you apply.

  ```sh
  region=ap-northeast-1 # the Region of env.hcl
  aws ec2 describe-vpc-endpoint-services --region "$region" \
    --service-names $(printf "com.amazonaws.$region.%s " s3 ecr.api ecr.dkr logs secretsmanager ecs-agent events sqs email xray monitoring) \
    --query 'ServiceDetails[].[ServiceName,VpcEndpointPolicySupported]' --output text
  ```

- **The start of a task, through the policies of the endpoints (TPL-0033).** That each service starts and stays running: it pulled its image (`ecr.api`, `ecr.dkr`, and the bucket of the layers through `s3`), read its secrets, that of the database and its keys (`secretsmanager`), and its log group shows lines of its process and of the proxy of Service Connect (`logs`). That the proxy got its configuration (`ecs-agent`), so that a task resolves the name of another context, such as `http://<context>:8080`. That a relay publishes an event, and that its consumer receives it and, in the samples, sends its mail (`events`, `sqs`, `email`).
- **The sign-in at Amazon Cognito.** That the web server reads the discovery document under `OIDC_ISSUER_URL`, through the NAT gateway. That a person signs up on the screens of managed login, gets the mail with the code, signs in, and comes back to the site, at the callback that the client allows. That the sign-out at `OIDC_SIGN_OUT_URL` ends the session at Amazon Cognito too, so that the next sign-in asks for the password again, and comes back to the site. That a person whom an operator added to `staff` has the role after the next sign-in, through the claim `cognito:groups`.
- **The one way out.** That the web tasks reach Amazon Cognito, and that a task of a context gets no connection to an address outside the VPC, although the private subnets have a route to the NAT gateway. The emulator enforces no rule.
- **The keys.** That a person signs in to the web server, and that each API accepts the calls of its callers: the unit `keys` writes the keys in the forms that the code reads, a secret of 64 letters and digits for the sessions, and P-256 in PEM, the private key in PKCS #8, for the tokens. The emulator starts no task, so no check has read a key that Terraform wrote.
- **The security groups between the tasks.** That a caller reaches the API that its list names on port 8080, through the proxies of Service Connect, and that a task of a context that the document does not name, such as the worker of Notification calling Facility, gets no connection. The emulator enforces no rule.
- **What a refused call looks like.** A call that the policy of an endpoint refuses fails with an access denied error that names the endpoint policy: `<principal> is not authorized to perform: <action> … because no VPC endpoint policy allows the <action> action` ([Troubleshoot access denied error messages](https://docs.aws.amazon.com/IAM/latest/UserGuide/troubleshoot_access-denied.html) in the IAM User Guide; some services leave the type of the policy out). A task that could not pull its image or read its secret stops, and `aws ecs describe-tasks` gives the reason in `stoppedReason`; a process writes the error to its log group. The principal and the action in the message show which call the policies do not foresee, such as one by a principal of AWS outside the account. A policy that lets every principal through gives up TPL-0033: [report the call to the template](template-feedback.md) with the message instead.
- **The endpoint of the API of Amazon SES.** Its service name, `email`, is the one that the guide of Amazon SES names where it describes endpoint policies; no environment has created it yet ([README of the module](../../infra/modules/network/README.md)).
- **The spans and the metrics (TPL-0035).** No environment has sent any yet, and the checks prove what the collector sends to a stand-in, not what AWS takes ([Observe the backend and the web server](observe.md#in-aws)).
  - That every task starts with its collector, and that the streams `<process>-collector/` of the log groups stay empty. A line there names a request that X-Ray or CloudWatch refused, with the status and the message of AWS.
  - That the spans arrive in the streams `spans/<process>`, through the endpoint `xray`: open a page, and find its trace with the query of [Find the trace of an id](observe.md#find-the-trace-of-an-id). The task role may write those streams alone, with `logs:PutLogEvents` on the ARN of each stream, and no `logs:CreateLogStream`: if X-Ray refuses the spans because the role may not write to the log group, report it to the template with the message before you widen the statement `WriteSpans` to the log group.
  - In which form X-Ray writes `traceId`, and whether the X-Ray console opens the timeline of a trace by its id without Transaction Search and without a resource policy of X-Ray.
  - That the metrics arrive, through the endpoint `monitoring`: in the Query Studio of the CloudWatch console, `{"outbox.oldest_event.age", "@resource.service.name"="reservation-relay"}` gives a series once a minute. The statement `SendMetrics` lets `cloudwatch:PutMetricData` through only when the request names no namespace, as a request over OTLP does not; an access denied error for `cloudwatch:PutMetricData` in the log of a collector means that AWS sets the key `cloudwatch:namespace` for OTLP, and is to be reported.
  - That no collector stops for its memory: `aws ecs describe-tasks` gives `OutOfMemoryError` in the reason of a container that went over `collector.memory`.
  - How the bill names the spans: as logs ingested (`DataProcessing-Bytes`), or also as traces stored of X-Ray (`XRay-TracesStored`, 5 USD a million in Asia Pacific (Tokyo)), which the guide of X-Ray does not say for spans sent to a log group of your own.
- **The subjects of the tokens.** Whether AWS accepts the subject of a pull request and of an Environment in the form that the roles expect ([README of the module](../../infra/modules/github-oidc/README.md)).
- **The plan with the read-only role.** Whether `ReadOnlyAccess` is enough to refresh every resource, the versions of the secrets in particular.
- **Aurora.** The engine version, and the time that the task that prepares the database waits while the cluster resumes; the pause is under the working hours, below.
- **The reader and a failover.** That the services of prd start with `DATABASE_READ_URL`, and that the services get over a failover without a restart. No test fails over a cluster (TPL-0032), so do the first failover by hand in stg. Set `database_instance_count = 2` in `infra/live/stg/env.hcl` and deploy, and run `aws rds failover-db-cluster --db-cluster-identifier stg` while requests reach the APIs. Check that the services answer again without a restart, and that writes reach the new writer. Then set it back to 1 and deploy again.
- **The certificate.** The validation through the hosted zone, which no check runs.
- **An event that a rule cannot deliver (TPL-0035).** No environment has kept one yet. AWS Emulator sends such an event to the queue of the undelivered events at once, with the envelope as the body, and AWS does not document the body ([Send events again](redeliver-events.md#read-why-a-message-is-there)).
  1. Let the queue of Notification refuse its rule for a moment: `aws sqs set-queue-attributes --queue-url <url of notification-events> --attributes Policy=''`.
  2. Book a room on the site of stg. The relay publishes `ReservationConfirmed`, and the rule cannot deliver it: `NO_PERMISSIONS` is not retried.
  3. Within minutes, `stg-queue-notification-events-undelivered-messages` goes to `ALARM`, and `notification-events-undelivered` holds one message. Read it as [Send events again](redeliver-events.md#read-why-a-message-is-there) shows, and note whether its body is the envelope or the whole event of EventBridge; if it is the event, report it to the template, so that the guide and the module say so.
  4. Deploy stg again, which puts the policy back, and send the event again, from the archive to the rule `notification-events`. The organizer gets one mail.
- **The first object of the access log.** Open a page of the site of stg; within some minutes, `aws s3 ls --recursive s3://stg-web-access-logs-<account>/AWSLogs/` lists an object. Read it as [Observe](observe.md#the-access-log-of-the-load-balancer) shows: the fields and their types, the object key, and gzip. `aws s3api get-bucket-policy` must show the policy of the module alone, and the next plan of the unit `web` no change: CloudWatch Logs adds its statement to the policy of a bucket that lacks it, which Terraform would then remove again.
- **A replay of one event.** Replay a window of one minute around an event that Notification has handled, to the rule `notification-events` ([Send events again](redeliver-events.md#replay-from-the-archive)). `describe-replay` says `COMPLETED`, the worker writes `an event was handled` for the `fact_id` of the event once more, and the organizer gets no second mail.
- **The wait for steady services (TPL-0035).** No deployment has done step 5 on AWS yet, and the rehearsal does not do it ([The wait for steady services](#the-wait-for-steady-services)).
  - That a deployment that succeeds passes the step: the log of `make deploy` ends with `infra: every service of <cluster> is steady`. Note how long the step waited, from its first line, and how long the job took: the job has 60 minutes (`timeout-minutes` in `.github/workflows/deploy.yml`), and the step may take 15 of them.
  - That a deployment that ECS rolls back fails the step. In a branch, break the container health check of the web server: set its `command` in `infra/modules/web/main.tf` to `["CMD-SHELL", "exit 1"]`. Run `make deploy ENV=stg` from your machine while no run of the workflow is in progress. The new tasks become unhealthy, and the circuit breaker rolls `web` back after 3 failed tasks. Within 15 minutes, the step must fail with the lines of `web`: its service deployment `ROLLBACK_SUCCESSFUL`, and a stopped task of the new deployment with its reason. This is also the first rollback of stg, which shows the mail of `stg-deployment-failed` (below).
  - That the state of Terraform behaves as [The wait for steady services](#the-wait-for-steady-services) infers: after the rollback, `aws ecs describe-services --cluster stg --services web --query 'services[0].taskDefinition'` names the old task definition, and `make infra-plan ENV=stg` from the branch shows the service `web` to be updated to the broken one again. Then deploy `main` from your machine: the step must pass.
- **The smoke test (TPL-0035).** No run has reached AWS yet ([The smoke test](#the-smoke-test)).
  - That a scripted browser signs in at the managed login, on the page that `signInAtManagedLogin` of `frontend/e2e/support.ts` reads: a field labeled `Email…`, a field labeled `Password`, and the button `Sign in`, on one page, with no other page after it for a user with a permanent password, a verified address, and no MFA. The labels are an inference from [The login endpoint](https://docs.aws.amazon.com/cognito/latest/developerguide/login-endpoint.html) ("they can enter a user name and password and choose **Sign in**", read on 2026-12-22): the classes of the page are generated, and no check has read the page. When the step `sign in at the managed login of Amazon Cognito` fails, the snapshot of the page in the log shows what the page asks; change the labels in `frontend/e2e/support.ts` to those. A page that asks a robot to prove itself, such as one of AWS WAF, which can protect managed login and which the module `identity` does not add, stops the test: [report it to the template](template-feedback.md).
  - That a context that sends mail, such as Notification of the samples, sends to the mailbox simulator while the account is in the sandbox of Amazon SES, with the role of its worker, which may send from `mail_identity` alone: the line `use case` of each mail must say `succeeded`. After a line that says `failed`, the line `an event was not handled and comes again` of the same `event_id` gives the error of Amazon SES; an access denied error for `ses:SendEmail` on the identity of the simulator means that the sandbox checks the recipient too ([Controlling access to Amazon SES](https://docs.aws.amazon.com/ses/latest/dg/control-user-access.html) says only that the sandbox may prevent some policies): report it to the template.
  - That the job `smoke stg` signs in as `github-smoke` from the Environment `stg-smoke`, and that the role may make every call of the test: an error of access names the action that its policy lacks (`infra/modules/github-oidc`). The statements of the policy name the user pools of the account and the log groups whose names start with `/stg/`, by the form of their ARNs; no check has compared them with what AWS asks.
  - That the three outputs of the job of stg reach the job `smoke stg`: its step fails at once with the line `come together` when one is empty. GitHub drops an output in which it finds a secret; the three hold none.
  - How long the wait for the mails took, from the line `smoke: waiting for the mails`, against its limit of 3 minutes, and how long the job `smoke stg` took in all: it has 20 minutes (`timeout-minutes` in `.github/workflows/deploy.yml`).
  - That a run by hand outside the working hours fails at `/healthz` with the line that names `make infra-start ENV=stg`, and creates no user.
- **The alarms and their topic (TPL-0035).** No alarm has notified anyone yet ([Alarms](alarms.md)).
  - That a subscriber of `alarm_subscribers` gets the mail of SNS and confirms the subscription by hand, from its link: `aws sns list-subscriptions-by-topic --topic-arn <arn of stg-alarms>` then gives the ARN of the subscription in place of `PendingConfirmation`.
  - That an alarm reaches the subscriber through the encrypted topic. Set one alarm to `ALARM` by hand: CloudWatch notifies the topic, and sets the alarm back at its next evaluation, which notifies `OK`. Both mails must arrive.

    ```sh
    aws cloudwatch set-alarm-state --alarm-name stg-web-unhealthy-targets \
      --state-value ALARM --state-reason "A test of the topic of the alarms"
    aws cloudwatch describe-alarm-history --alarm-name stg-web-unhealthy-targets \
      --history-item-type Action --max-records 5
    ```

    A failed action in the history, and no mail, means that the policy of the topic or of its key does not let CloudWatch publish: report it to the template with the message.
  - That the alarms on the tasks stay quiet when a service wants none, which the working hours show every evening (below). stg has no alarm on a silent relay (TPL-0034), so for how long PromQL in CloudWatch still sees the last sample, which its documentation does not give, stays unknown until a relay of prd stops.
  - That a deployment that ECS rolls back reaches the topic: `aws events test-event-pattern` checks the pattern of `stg-deployment-failed` against an event, and the first rollback of stg shows the mail.
  - That the widgets of type `chart` of the dashboard `stg`, the age of each outbox and the durations of the requests, show their PromQL series.
- **The jobs (TPL-0036).** No schedule has run on AWS yet ([Add a scheduled job](add-a-job.md)).
  - That the schedules of the way `queue` put their invocations on the queue of their context: with the samples, the log group `/stg/reservation` has the line `the job ran` of `remind-organizers` every five minutes during the hours, and the invocations of the night at the start, and `reservation-jobs-undelivered` stays empty. At the start of the consumer, and then once an hour, the line of the use case `DeleteInvocations` says `succeeded`.
  - For the first job of the way `task`: that its schedule starts a task of `stg-<context>-job-<job>` at its time, which wakes the paused database outside the working hours, ends with the status 0, and writes `the job ran` in a stream of `/stg/<context>` that starts with `job-<job>/`. With the samples, that is `summarize-usage` of Reservation, every night at 03:00 in Tokyo: the schedule `summarize-usage` of the group `stg-reservation`, and the task definition `stg-reservation-job-summarize-usage`. Then what the documentation leaves open ([README of job-schedules](../../infra/modules/job-schedules/README.md)): that Scheduler takes the ARN of the cluster as the ARN of the target, which the documentation of the AWS provider gives as an example and that of Scheduler does not; that the role `stg-<context>-scheduler` may start the task with the statements of the module, which follow the role of EventBridge for scheduled tasks of ECS, since the documentation gives no statements for `RunTask` from Scheduler: an invocation in `<context>-jobs-undelivered` with an access denied error in its attributes names the action that the role lacks; and whether ECS asks for `ecs:TagResource` for the tags that the schedule asks ECS to add and to propagate, which the statement `TagTheTasksAsTheyStart` allows.
  - That a task of the job that fails reaches the topic: start one by hand with the command `job no-such-job`, as [Add a scheduled job](add-a-job.md#the-way-task) shows, and the rule `stg-job-failed` notifies the topic within minutes. Also that a task that ended with 0 sends nothing, with the collector in it: a collector that ends with another status after a job that worked sends the task too, and is to be reported to the template.
- **The working hours (TPL-0034).** No scheduled action has run on AWS yet, and the emulator runs none ([Working hours](#working-hours)).
  - That the first apply created the service-linked role of Application Auto Scaling for ECS, which the role `github-deploy` may do: `aws iam get-role --role-name AWSServiceRoleForApplicationAutoScaling_ECSService`.
  - That the end stops every service. After 20:00 of a working day, the activity of `<service>-stop` is `Successful`, and every service wants and runs no task:

    ```sh
    aws application-autoscaling describe-scaling-activities --service-namespace ecs \
      --resource-id service/stg/web --max-items 2 \
      --query 'ScalingActivities[].[StartTime,StatusCode,Description]' --output text
    aws ecs describe-services --cluster stg \
      --services $(aws ecs list-services --cluster stg --query serviceArns --output text) \
      --query 'services[].[serviceName,desiredCount,runningCount]' --output text
    ```

    After 08:00 of the next working day, the same commands show `<service>-start` and the counts of `env.hcl`. On a Saturday, the end at 20:00 runs too.
  - That the database pauses. A few minutes after the end, the events of the instance say "Initiated pause for the DB instance." (RDS-EVENT-0370) and "Successfully paused the DB instance." (RDS-EVENT-0372), and at the start "Initiated resume for the DB instance." (RDS-EVENT-0373) and "Successfully resumed the DB instance." (RDS-EVENT-0374) ([Amazon RDS event categories and event messages for Aurora](https://docs.aws.amazon.com/AmazonRDS/latest/AuroraUserGuide/USER_Events.Messages.html), read on 2026-12-21). "Pause was canceled for the DB instance." (RDS-EVENT-0371) means that a connection stayed open: find who holds it.

    ```sh
    aws rds describe-events --source-type db-instance --source-identifier stg-1 --duration 1440 \
      --query 'Events[].[Date,Message]' --output text
    ```

    While it is paused, `ACUUtilization` and `ServerlessDatabaseCapacity` are 0. Over a night, from 20:00 to 08:00 in Tokyo, such as that of January 5, 2027, the maximum of each period of `ACUUtilization` must be 0 after the first few:

    ```sh
    aws cloudwatch get-metric-statistics --namespace AWS/RDS --metric-name ACUUtilization \
      --dimensions Name=DBInstanceIdentifier,Value=stg-1 --statistics Maximum --period 900 \
      --start-time 2027-01-05T11:00:00Z --end-time 2027-01-05T23:00:00Z --output text
    ```

    The minimum of `ServerlessDatabaseCapacity` over a working day, with the same command, gives the capacity of a running instance, which the cost of [Working hours](#the-cost-of-stg-with-and-without-working-hours) takes as 0.5 ACU.
  - That Container Insights reports a service without a task: every `stg-service-<service>-tasks` stays in `OK` over a night. If they go to `ALARM` every evening, Container Insights reports no counts for a service that wants no task, and the alarms count that as breaching: [report it to the template](template-feedback.md).
  - That CloudWatch takes the expression of `stg-web-server-errors`, with `IF` and `FILL`, and that the alarm stays in `OK` while the site answers 503 outside the hours: open the site after 20:00 and reload it for more than five minutes, then read `aws cloudwatch describe-alarm-history --alarm-name stg-web-server-errors --max-records 5`.
  - That a plan after 20:00 shows each service and each scalable target to be updated from 0 to its count, and nothing else for them: `make infra-plan ENV=stg`. Then that a deployment after 20:00 starts every service, and that step 5 waits for the tasks and passes, as [A deployment outside the hours](#a-deployment-outside-the-hours) infers.
  - What the end does to a deployment in progress: Application Auto Scaling "turns off scale-in processes while Amazon ECS deployments are in progress" ([Automatically scale your Amazon ECS service](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-auto-scaling.html), read on 2026-12-21), and the documentation does not say whether the action at the end then waits for the deployment or is lost until the next end. After a deployment that ran over 20:00, read the counts with the commands of the end; a service that still runs its tasks does so until the next end, unless `make infra-stop ENV=stg` stops it.
