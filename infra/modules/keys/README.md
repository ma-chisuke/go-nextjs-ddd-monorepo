# keys

The keys of one environment, each a secret of Secrets Manager (TPL-0030): the secret of the sessions of the web server, and a key pair of P-256 for each caller of an API, web and each context that calls one, with which the caller signs its tokens and the APIs verify them.

| Secret | What it holds | Whose execution role reads it | The variable of the task |
|---|---|---|---|
| `<environment>/keys/session/<generation>` | The secret of the sessions: 64 letters and digits | That of web | `SESSION_KEY_1` or `SESSION_KEY_2`, by the place of the generation |
| `<environment>/keys/api-token/<signer>/<generation>/private` | The private key of the signer: P-256 in PEM, PKCS #8 | That of the signer, web or a context, for the generation in the place 1 alone | `API_TOKEN_SIGNING_KEY` of the process that calls |
| `<environment>/keys/api-token/<signer>/<generation>/public` | Its public key: P-256 in PEM | That of each API whose document names the signer in `x-callers` | `API_TOKEN_PUBLIC_KEY_1_<SIGNER>` or `API_TOKEN_PUBLIC_KEY_2_<SIGNER>`, by the place of the generation |

## Generations and places

- `generations` is `key_generations` of the `env.hcl` of the environment: `session` lists the generations of the secret of the sessions, and `api_token` the generations of the key pair of each signer.
- The order of a list is the place of each generation. The first seals the sessions, or signs the tokens of its signer; the second, while a key is replaced, opens a session that the first did not seal, or verifies a token that the first did not sign, and does nothing else. The web server and the APIs read the two places as two variables, because ECS gives one secret to one variable.
- A list holds one generation or two. The validation of `generations` refuses a list of none or of three, and a list that names a generation twice.
- A generation is a name that is never used twice for the same key. Secrets Manager keeps a deleted secret for 30 days, and makes no secret of the same name meanwhile, so a generation that comes back fails the apply.
- A key is replaced by three changes of its list, without ending a session or refusing a token: [Replace a key](../../../docs/guides/replace-a-key.md).

## The signers are the callers

`calls` is the content of `infra/callers/<caller>.gen.json`, which `make gen` writes for web and for each context from `x-callers` of the API documents (TPL-0033).
A caller that calls at least one API is a signer, and every signer is such a caller: the validation of `generations` names each signer of `api_token` that calls no API, and each caller that has no entry there.
An API verifies the tokens of the callers whose lists name it, and gets the public keys of those callers alone.

## No key in the state

Each key comes from an ephemeral resource: `random_password` of the provider hashicorp/random for the secret of the sessions, and `tls_private_key` of the provider hashicorp/tls, ECDSA on P-256, for a key pair.
A write-only argument, `secret_string_wo`, sends it to Secrets Manager, and Terraform keeps neither in its plan nor in its state.
TPL-0016 does the same for the passwords of the database (the module [database](../database/README.md)).

The version of each secret is the constant 1, so a generation is written once, when its secret is created, and never again: an ephemeral resource makes a new key at every run, and Terraform sends it only when the version changes.
A new key is therefore a new generation, with secrets of its own, and no task ever reads a value that changed under it.

## Why the private key and the public key are apart

One secret of JSON would hold both halves of a pair, written in one step.
The execution role of every API that verifies the tokens of a signer would then read its private key as well, and could sign as that signer.
So the private key and the public key are two secrets, and the execution role of an API reads the public key alone.

The price is one case: an apply that stops between the two writes, such as one that loses its connection, leaves one half without the other.
The next apply makes a new pair, and writes the missing half alone, because the version of the other half did not change.
The two halves then do not match, and the APIs refuse every token of that signer with 401.
A plan that creates the version of one half of a pair alone, `aws_secretsmanager_secret_version.private_key["<signer>/<generation>"]` without `aws_secretsmanager_secret_version.public_key["<signer>/<generation>"]` or the reverse, shows the case before it does harm.
The remedy is a new generation in the place of the broken one ([Replace a key](../../../docs/guides/replace-a-key.md#when-the-halves-of-a-key-do-not-match)).

## What the module hands on

The module creates no task and no role.
Its outputs are the variables that each task gets, each from the name of a variable to the ARN of its secret, and the units pass them on:

- `session_secrets` and `signing_secrets["web"]` to `secrets` of the module [web](../web/README.md);
- `signing_secrets["<context>"]` and `verifying_secrets["<context>"]` to the secrets of the API of the context, in the module [context-service](../context-service/README.md), or `signing_secrets["<context>"]` to the secrets of a worker that calls an API. A process that neither signs nor verifies, such as a relay, gets no key.

Each of those modules lets its execution role read exactly the secrets that its tasks get, and no other, so no task reads the private key of another signer.
The secrets use the key that AWS manages for Secrets Manager, as the secrets of the database do, so an execution role reads them without a permission of AWS KMS.

## Not yet applied to AWS

`make rehearse-infra` applies the module to AWS Emulator, with the values of stg, and plans it with the values of prd.
No environment has created the keys in AWS yet, and no task has read them: [Deploy to AWS](../../../docs/guides/deploy.md#what-the-first-apply-must-confirm) lists what the first apply must confirm.

<!-- BEGIN_TF_DOCS -->
## Requirements

| Name | Version |
| ---- | ------- |
| terraform | >= 1.17 |
| aws | >= 6.0 |
| random | >= 3.7 |
| tls | >= 4.1 |

## Providers

| Name | Version |
| ---- | ------- |
| aws | >= 6.0 |

## Modules

No modules.

## Resources

| Name | Type |
| ---- | ---- |
| [aws_secretsmanager_secret.private_key](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/secretsmanager_secret) | resource |
| [aws_secretsmanager_secret.public_key](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/secretsmanager_secret) | resource |
| [aws_secretsmanager_secret.session](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/secretsmanager_secret) | resource |
| [aws_secretsmanager_secret_version.private_key](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/secretsmanager_secret_version) | resource |
| [aws_secretsmanager_secret_version.public_key](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/secretsmanager_secret_version) | resource |
| [aws_secretsmanager_secret_version.session](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/secretsmanager_secret_version) | resource |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| calls | The APIs that each caller may call, by the name of the caller: the list `apis` of `infra/callers/<caller>.gen.json`, which `make gen` writes for web and for every context from `x-callers` of the API documents (TPL-0033), such as `{ web = ["facility", "reservation"], reservation = ["facility"], facility = [], notification = [] }`. A caller with at least one API signs its tokens, and needs its generations in `generations.api_token`. An API verifies the tokens of the callers whose lists name it, with their public keys, and of no other. | `map(list(string))` | n/a | yes |
| environment | The name of the environment, such as `stg`. The name of every secret starts with it. | `string` | n/a | yes |
| generations | The generations of each key: `key_generations` of the `env.hcl` of the environment, such as `{ session = ["1"], api_token = { web = ["1"], reservation = ["1"] } }`. `session` lists the generations of the secret of the sessions of the web server. `api_token` lists, for each signer, the generations of its key pair: web, and each context that calls an API. A list holds one generation or two, and the order is the place of each. The first seals the sessions and opens them, or signs the tokens of its signer, and every API that the signer calls verifies them; the second, while a key is replaced, opens a session, or verifies a token, and does nothing else (`docs/guides/replace-a-key.md`). A generation is a name, such as `1`, of lowercase letters, digits, and hyphens, that is never used twice for the same key: Secrets Manager keeps a deleted secret for 30 days, and makes no secret of the same name meanwhile. | ```object({ session = list(string) api_token = map(list(string)) })``` | n/a | yes |

## Outputs

| Name | Description |
| ---- | ----------- |
| session\_secrets | The secrets of the sessions, for the tasks of web: `SESSION_KEY_1`, the ARN of the secret of the first generation of `generations.session`, which seals the sessions and opens them, and `SESSION_KEY_2`, the ARN of the second while there is one, which opens them alone. Pass the map in `secrets` of the module web. |
| signing\_secrets | The private key of each caller, by the name of the caller, for the tasks of the processes that sign its calls: `API_TOKEN_SIGNING_KEY`, the ARN of the private key of the first generation of the caller in `generations.api_token`. A name that calls no API, such as a context that is called alone, has an empty map. Pass the map of a caller in the secrets of its process that calls: `secrets` of the module web, or of the API or the worker in the module context-service. |
| verifying\_secrets | The public keys of the callers of each API, by the name of its context, for the tasks of the API: `API_TOKEN_PUBLIC_KEY_<place>_<CALLER>`, the ARN of the public key of each generation of each caller whose list names the API, in the place of the generation, with the name of the caller in upper case and each hyphen an underscore. A name that no caller names, such as web or a context without an API, has an empty map. Pass the map of a context in `secrets` of its API, in the module context-service. |
<!-- END_TF_DOCS -->
