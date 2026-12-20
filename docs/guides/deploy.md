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
| `network` | `network` | The VPC, its subnets, and the endpoints of the AWS services |
| `registry` | `registry` | The image repositories |
| `database` | `database` | The Aurora cluster, the secrets of the roles of each context, and the task that prepares the database |
| `platform` | `platform` | The ECS cluster, the Service Connect namespace, the event bus, and the security group of the services |
| `keys` | `keys` | The secrets of the sessions of the web server, and the key pair with which each caller of an API signs its tokens |
| `contexts/<context>` | `context-service` | The services, the roles, the logs, the security group, and the event subscription of one context, and the rules of the calls that it may make |
| `web` | `web` | The server of Next.js, the public load balancer, and the rules of the calls that the server may make |

- What differs between the environments is in `infra/live/<environment>/env.hcl`, and nowhere else. Every `terragrunt.hcl` is the same file, and `make check` fails when the two trees differ (`lint-infra-live`).
- What all environments share is in `infra/live/system.hcl`: the name of the system, the repository on GitHub, and the list of contexts.
- The versions of the providers are in `infra/live/providers.hcl`, with their checksums in `providers.lock.hcl`. After a change to the versions, run `make infra-lock`.
- Who may call an API is `x-callers` of its document (TPL-0033). `make gen` writes the APIs that `web` and each context may call into `infra/callers/<caller>.gen.json`, and the unit of the caller creates the rules of the security groups from it: the API of a context accepts port 8080 from the groups of its callers alone. The group of the services, which every task joins, reaches the endpoints of the VPC and calls no API.
- The keys are secrets of the unit `keys`, one for each generation in `key_generations` of `env.hcl` (TPL-0030). The units of web and of the contexts give each task the keys that it reads, and its execution role reads those alone: a caller its private key, an API the public keys of the callers that its document names, and web the secrets of the sessions too. [Replace a key](replace-a-key.md) changes a key.

## Prepare an account

Do this once for stg, and once for prd, with the name of the environment in place of `stg`.

1. **Fill in the environment.** In `infra/live/stg/env.hcl`, replace the placeholders: the account ID, the Region and its Availability Zones, the domain name of the site and the ID of its public hosted zone in Amazon Route 53, and each value that a context reads, such as the address that its mail comes from. In `infra/live/system.hcl`, set the name of the system, which starts the name of the state bucket, and the repository.
2. **Verify the mail identity, if a context sends mail.** In Amazon SES, in the Region of the environment, verify the domain that the mail comes from, and ask for production access. In the sandbox, SES sends only to verified addresses.
3. **Create the state bucket and the roles.** With credentials that have administrator access to the account:

   ```sh
   make infra-bootstrap ENV=stg
   ```

   It creates the S3 bucket of the Terraform state, then applies the unit `ci` and prints the ARNs of the two roles, `github-plan` and `github-deploy`. Terraform asks before it applies.
4. **Tell GitHub.** In the settings of the repository:
   - Create the Environment `stg`, and allow deployments from `main` only. For `prd`, also require a reviewer: the job of prd then waits for that person.
   - Set the repository variables `AWS_REGION`, `AWS_PLAN_ROLE_ARN_STG`, and `AWS_DEPLOY_ROLE_ARN_STG` (for prd, the two variables that end in `_PRD`). They are not secrets. Until the variable of a role is set, the job that needs it is skipped.

<!-- init:remove:begin -->
With the samples, `env.hcl` holds the address that the mail of Notification comes from, `mail_from`, and the identity that covers it, `mail_identity`. Step 2 verifies the domain of `mail_identity`.

<!-- init:remove:end -->
## Deploy

After the preparation, a merge into `main` deploys: the workflow `Deploy` runs `make deploy ENV=stg`, and then, after the approval, `make deploy ENV=prd`.
You can run the first deployment of stg from your machine instead, with Docker and with credentials of the account. `make deploy ENV=prd` refuses to run outside the workflow.

A deployment does four things, in this order (`tools/scripts/infra.sh`):

1. It applies the unit `registry`, then builds and pushes each image whose tag the registry does not hold (`tools/scripts/images.sh`).
2. It applies the units `network`, `database`, and `platform`.
3. It runs the task that prepares the database, and waits for it: `db/bootstrap.sql`, the passwords of the roles, and the `schema.sql` of every context with pgschema, as `make db-up` does locally.
4. It applies every unit.

The tag of an image is a hash of the files that the image is built from.
A change to one context therefore changes the task definition of that context alone, and step 4 restarts only its services; the other contexts keep running.
A service whose new tasks do not become healthy is rolled back by ECS (the deployment circuit breaker).

Step 3 changes the schema before step 4 starts the new code, while the old code still runs.
A schema change must therefore work with both: add first, and remove in a later deployment ([change a schema](change-a-schema.md)).

## Read the plan of a pull request

The workflow `Plan` runs `make infra-plan` for stg and for prd on a pull request that changes the infrastructure, a context, the frontend, or the database.
The log of each job shows what a merge would change in that environment, unit by unit.
A job signs in as `github-plan`, which can read and cannot change.
A pull request from a fork gets no plan: GitHub gives it no token.

## Change an environment

| To change | Edit | Then |
|---|---|---|
| A value of one environment, such as the capacity of the database | `infra/live/<environment>/env.hcl` | Every `env.hcl` sets the same keys |
| What a unit creates, in every environment | `infra/live/_units/<unit>.hcl`, or its module in `infra/modules/` | `make gen` after a change to a module |
| The units of a new context | `infra/live/_units/contexts/<context>.hcl`, the same `terragrunt.hcl` in each environment, and `contexts` in `system.hcl` | [Add a context](add-a-context.md) |
| The version of a provider | `infra/live/providers.hcl` | `make infra-lock` |
| What the tasks may reach outside AWS | `nat_gateways` of the unit `network`, and a rule in the security group of the context | See the README of `infra/modules/network` |
| Who may call an API | `x-callers` of the API document, with the client of the caller | `make gen`, which writes `infra/callers/`; [Depend on another context](depend-on-a-context.md). A caller that called no API before needs its entry in `key_generations.api_token` of every `env.hcl` |
| A key | `key_generations` of `infra/live/<environment>/env.hcl` | [Replace a key](replace-a-key.md), in three pull requests |

## Without an AWS account

Three checks run the environments without an account, and CI runs them on every pull request that touches the infrastructure.

- `make validate-terraform` validates each module and runs its tests (`tests/*.tftest.hcl`), which plan against a mock of the AWS provider.
- `make validate-live` runs `terraform validate` in every unit, as Terragrunt builds it, with the outputs of the other units mocked (`infra/live/mocks.hcl`). One environment stands for all, because they have the same units. It needs no Docker.
- `make rehearse-infra` applies the units of stg to AWS Emulator, in the order of a deployment, and plans the units of prd against it. A module that does not apply, a unit that reads an output that another unit does not have, or a value of an `env.hcl` that a module rejects fails here. It then compares every rule on port 8080 of the security groups of the tasks of stg with `infra/callers/`, and fails on a call that a list names and no rule lets through, and on a rule that no list names (`rehearse/callers`).

The rehearsal is not a deployment. The emulator keeps what Terraform creates and starts no task, so it pushes no image and prepares no database, and three inputs differ from AWS: the emulator knows Aurora PostgreSQL up to version 17, it lacks the endpoint of the API of Amazon SES, and it never issues a certificate, so the rehearsal requests one itself and hands it to the unit `web`.
The emulator keeps the rules of the security groups and enforces none, so the rehearsal proves which rules the units create, not that a task reaches an API or is refused.
In the same way, it keeps the policy of each VPC endpoint, with the account of the emulator in its conditions, and no request passes through an endpoint: the rehearsal proves that the policies apply, not what they let through.
`make test-db-image` covers the task that prepares the database: it builds the image and runs it against the local PostgreSQL.

## What the first apply must confirm

- **The endpoints take their policies.** Before the first apply, ask AWS whether the service of each endpoint of the unit `network` accepts an endpoint policy. The documentation does not say so for `ecs-agent` and `events` ([README of the module](../../infra/modules/network/README.md)). Every line must end in `True`. A service that answers `False` takes no policy, so TPL-0033 cannot hold for its endpoint: [report it to the template](template-feedback.md) before you apply.

  ```sh
  region=ap-northeast-1 # the Region of env.hcl
  aws ec2 describe-vpc-endpoint-services --region "$region" \
    --service-names $(printf "com.amazonaws.$region.%s " s3 ecr.api ecr.dkr logs secretsmanager ecs-agent events sqs email) \
    --query 'ServiceDetails[].[ServiceName,VpcEndpointPolicySupported]' --output text
  ```

- **The start of a task, through the policies of the endpoints (TPL-0033).** That each service starts and stays running: it pulled its image (`ecr.api`, `ecr.dkr`, and the bucket of the layers through `s3`), read its secrets, that of the database and its keys (`secretsmanager`), and its log group shows lines of its process and of the proxy of Service Connect (`logs`). That the proxy got its configuration (`ecs-agent`), so that a task resolves the name of another context, such as `http://<context>:8080`. That a relay publishes an event, and that its consumer receives it and, in the samples, sends its mail (`events`, `sqs`, `email`).
- **The keys.** That a person signs in to the web server, and that each API accepts the calls of its callers: the unit `keys` writes the keys in the forms that the code reads, a secret of 64 letters and digits for the sessions, and P-256 in PEM, the private key in PKCS #8, for the tokens. The emulator starts no task, so no check has read a key that Terraform wrote.
- **The security groups between the tasks.** That a caller reaches the API that its list names on port 8080, through the proxies of Service Connect, and that a task of a context that the document does not name, such as the worker of Notification calling Facility, gets no connection. The emulator enforces no rule.
- **What a refused call looks like.** A call that the policy of an endpoint refuses fails with an access denied error that names the endpoint policy: `<principal> is not authorized to perform: <action> … because no VPC endpoint policy allows the <action> action` ([Troubleshoot access denied error messages](https://docs.aws.amazon.com/IAM/latest/UserGuide/troubleshoot_access-denied.html) in the IAM User Guide; some services leave the type of the policy out). A task that could not pull its image or read its secret stops, and `aws ecs describe-tasks` gives the reason in `stoppedReason`; a process writes the error to its log group. The principal and the action in the message show which call the policies do not foresee, such as one by a principal of AWS outside the account. A policy that lets every principal through gives up TPL-0033: [report the call to the template](template-feedback.md) with the message instead.
- **The endpoint of the API of Amazon SES.** Its service name, `email`, is the one that the guide of Amazon SES names where it describes endpoint policies; no environment has created it yet ([README of the module](../../infra/modules/network/README.md)).
- **The subjects of the tokens.** Whether AWS accepts the subject of a pull request and of an Environment in the form that the roles expect ([README of the module](../../infra/modules/github-oidc/README.md)).
- **The plan with the read-only role.** Whether `ReadOnlyAccess` is enough to refresh every resource, the versions of the secrets in particular.
- **Aurora.** The engine version, the pause at 0 ACU, and the time that the task that prepares the database waits while the cluster resumes.
- **The reader and a failover.** That the services of prd start with `DATABASE_READ_URL`, and that the services get over a failover without a restart. No test fails over a cluster (TPL-0032), so do the first failover by hand in stg. Set `database_instance_count = 2` in `infra/live/stg/env.hcl` and deploy, and run `aws rds failover-db-cluster --db-cluster-identifier stg` while requests reach the APIs. Check that the services answer again without a restart, and that writes reach the new writer. Then set it back to 1 and deploy again.
- **The certificate.** The validation through the hosted zone, which no check runs.
