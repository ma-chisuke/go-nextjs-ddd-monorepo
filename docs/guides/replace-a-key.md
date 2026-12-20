# Replace a key

This guide replaces a key of an environment in AWS: the secret of the sessions of the web server, or the key pair with which a caller of an API signs its tokens (TPL-0030).
It replaces a key without ending a session or refusing a token, and says what to do when a key leaked.
The unit `keys` makes each key a secret of Secrets Manager ([README of the module](../../infra/modules/keys/README.md)); the local system does not use it, and `compose.yaml` holds keys of its own.

## The generations of a key

Each key has a list of generations in `key_generations` of `infra/live/<environment>/env.hcl`:

```hcl
key_generations = {
  session = ["1"]
  api_token = {
    web         = ["1"]
    reservation = ["1"]
  }
}
```

- `session` is the secret of the sessions. `api_token` has an entry for each caller of an API, web and each context that calls one: the generations of the key pair with which it signs its tokens.
- The order of a list is the place of each generation. The first, in the place 1, seals the sessions or signs the tokens; the web server reads it as `SESSION_KEY_1`, and the caller as `API_TOKEN_SIGNING_KEY`. The second, in the place 2, is there while a key is replaced: it opens a session or verifies a token that the first did not seal or sign, and does nothing else. The web server reads it as `SESSION_KEY_2`, and an API reads the public key of a caller in each place as `API_TOKEN_PUBLIC_KEY_1_<CALLER>` and `API_TOKEN_PUBLIC_KEY_2_<CALLER>`.
- A list holds one generation or two, and never names one twice: the plan fails otherwise.
- A generation is a name, written once, when its secrets are created. Never use a name again for the same key: Secrets Manager keeps a deleted secret for 30 days and makes no secret of the same name meanwhile, so the apply fails. Take the next number.
- The entries of `api_token` are the callers that `infra/callers/` lists with at least one API, and no other name. The plan of the unit `keys` names a caller without an entry, and an entry of a name that calls no API. A context that starts to call an API therefore adds its entry, such as `<context> = ["1"]`, in the `env.hcl` of every environment ([Depend on another context](depend-on-a-context.md#call-the-api-of-another-context)).

stg and prd have lists of their own. Replace a key in stg first, and then in prd.

## The steps of a replacement

A key is replaced in three changes of its list, each in a pull request of its own.
Merge the next one only after ECS has finished the deployment of the one before: the deployment ends before ECS has replaced the tasks.
A service has finished when `aws ecs describe-services --cluster <environment> --services <service>` shows one deployment, with `rolloutState` `COMPLETED`; the service of web is `web`, and that of the API of a context has the name of the context.

The steps below replace the secret of the sessions, `session = ["1"]`. For the key of a caller, change the list of that caller, such as `web = ["1"]`, in the same way.

1. **The new generation joins in the place 2:** `["1"]` becomes `["1", "2"]`.

   The plan creates the secrets of generation 2: the secret of the sessions and its version, or, for a caller, the secret of its private key, that of its public key, and a version of each.
   It changes the task definitions of what reads the place 2: web gets `SESSION_KEY_2`, or each API that the caller calls gets `API_TOKEN_PUBLIC_KEY_2_<CALLER>`. The task definition of the caller does not change: it still signs with generation 1.

   After the deployment, every task opens and verifies with both generations, and seals and signs with the old one.
   Were the new generation to seal or sign at once, a task that had not yet read it would refuse what it sealed or signed.

2. **The two generations change places:** `["1", "2"]` becomes `["2", "1"]`.

   The plan creates and deletes no secret. It changes the task definitions alone: the two variables of each place swap their secrets, and the caller gets the private key of generation 2 in `API_TOKEN_SIGNING_KEY`.

   While ECS replaces the tasks, the old ones seal or sign with generation 1 and the new ones with generation 2, and every task, old or new, opens and verifies both.

3. **The old generation goes:** `["2", "1"]` becomes `["2"]`, once nothing that generation 1 sealed or signed is still alive.

   | Key | Wait after ECS has finished the deployment of step 2 | Why |
   |---|---|---|
   | `session` | An hour | A session lasts an hour after sign-in, and the last session that generation 1 sealed was sealed by a task that the deployment of step 2 stopped. The state of a sign-in lasts ten minutes. |
   | `api_token` | Two minutes | A token lasts a minute, and an API accepts it for 30 seconds more, for the clocks. |

   The plan deletes the secrets of generation 1, and changes the task definitions: web loses `SESSION_KEY_2`, or each API loses `API_TOKEN_PUBLIC_KEY_2_<CALLER>`.

   A deployment applies the unit `keys` before the units that read it, so the secrets of generation 1 are deleted before ECS replaces the tasks that name them.
   A task that keeps running is not affected: ECS read its secrets when it started.
   But a task that ECS starts from the task definition of step 2 meanwhile, to replace one that stopped or to roll back the deployment, cannot read its secrets and does not start.
   Watch the deployment of step 3, and if a service does not become stable, deploy again: the task definitions of step 3 no longer name generation 1.

## When a key leaked

The three steps keep the leaked key in use until step 2 is deployed, and accepted until step 3 is.
The short way replaces it in one change, at a price: the list goes to a new generation alone, such as `["1"]` to `["2"]`, or `["2", "1"]` to `["3"]`.

The plan creates the secrets of the new generation, deletes those of the old ones, and changes every task definition that reads the key.
After the deployment, nothing that the leaked key sealed or signed is accepted, and:

- For `session`, every session ends at once, and every sign-in under way fails: each person signs in again. While ECS replaces the tasks of web, a session that an old task sealed does not open on a new task, nor the reverse, so a person may be signed out on one request and signed in on the next.
- For a caller, every token under way is refused. While ECS replaces the tasks, an API refuses the calls of the caller with 401 whenever one of the two still has the old key, so the calls fail until both services have finished their deployments.

As in step 3, the secrets of the old generation are deleted before ECS replaces the tasks, so a task that starts from an older task definition meanwhile does not start.

A leaked private key also lets its holder sign tokens as that caller, to the APIs that its document lets it call, until the deployment has finished. Look in the logs of those APIs for calls that the caller did not make.

## When the halves of a key do not match

The private key and the public key of a caller are two secrets, so that an API reads the public key alone ([README of the module](../../infra/modules/keys/README.md#why-the-private-key-and-the-public-key-are-apart)).
They are written when their generation is created: at the first apply, in step 1, or by the short way.
An apply that stops between the two writes, such as one that loses its connection, leaves one half without the other.
Terragrunt applies no unit after one that failed, so no task reads the new generation yet.
But the next deployment, which the next merge starts, writes the missing half of a new pair, and the two halves do not match: an API then refuses with 401 every token that the caller signs with that generation.

So when a deployment fails or stops in the unit `keys`, read the plan of that unit before anything else is merged: in the log of the job `Plan` of the next pull request, or with `make infra-plan ENV=<environment>`.
A plan that creates the version of one half alone shows the case: `aws_secretsmanager_secret_version.private_key["<caller>/<generation>"]` without `aws_secretsmanager_secret_version.public_key["<caller>/<generation>"]`, or the reverse.
Do not apply it. In the same pull request, put a new generation in the place of the broken one: `["1", "2"]` with generation 2 broken becomes `["1", "3"]`, and `["1"]` with generation 1 broken becomes `["2"]`.
The plan then deletes the half of the broken generation and creates both halves of the new one.

If the halves were applied, replace the broken generation in the same way. When it signs in the place 1, the calls of the caller fail already, so the short way of [When a key leaked](#when-a-key-leaked) costs nothing more.

## The first apply

A deployment applies the unit `keys` before web and the contexts, and makes generation `1` of every key; nothing is done by hand.
[Deploy to AWS](deploy.md#what-the-first-apply-must-confirm) lists what the first apply must confirm.
