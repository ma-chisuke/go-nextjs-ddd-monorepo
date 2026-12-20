variable "environment" {
  description = "The name of the environment, such as `stg`. The name of every secret starts with it."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]*$", var.environment))
    error_message = "The name of the environment is in lowercase letters, digits, and hyphens, and starts with a letter, such as stg."
  }
}

variable "generations" {
  description = <<-EOT
    The generations of each key: `key_generations` of the `env.hcl` of the environment, such as `{ session = ["1"], api_token = { web = ["1"], reservation = ["1"] } }`.
    `session` lists the generations of the secret of the sessions of the web server. `api_token` lists, for each signer, the generations of its key pair: web, and each context that calls an API.
    A list holds one generation or two, and the order is the place of each. The first seals the sessions and opens them, or signs the tokens of its signer, and every API that the signer calls verifies them; the second, while a key is replaced, opens a session, or verifies a token, and does nothing else (`docs/guides/replace-a-key.md`).
    A generation is a name, such as `1`, of lowercase letters, digits, and hyphens, that is never used twice for the same key: Secrets Manager keeps a deleted secret for 30 days, and makes no secret of the same name meanwhile.
  EOT
  type = object({
    session   = list(string)
    api_token = map(list(string))
  })

  validation {
    condition     = length(var.generations.session) >= 1 && length(var.generations.session) <= 2
    error_message = "The list session holds ${length(var.generations.session)} generations: a list holds one generation, the one in use, or two while a key is replaced."
  }

  validation {
    condition     = alltrue([for generations in values(var.generations.api_token) : length(generations) >= 1 && length(generations) <= 2])
    error_message = "A list holds one generation, the one in use, or two while a key is replaced. In api_token, the list of ${join(", ", sort([for signer, generations in var.generations.api_token : signer if length(generations) < 1 || length(generations) > 2]))} holds another number."
  }

  validation {
    condition = alltrue([
      for generations in concat([var.generations.session], values(var.generations.api_token)) :
      length(distinct(generations)) == length(generations)
    ])
    error_message = "The list of ${join(", ", [for name, generations in merge({ session = var.generations.session }, { for signer, generations in var.generations.api_token : "api_token.${signer}" => generations }) : name if length(distinct(generations)) != length(generations)])} names a generation twice: each place of a key holds a generation of its own."
  }

  validation {
    condition = alltrue([
      for generation in flatten(concat([var.generations.session], values(var.generations.api_token))) :
      can(regex("^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$", generation))
    ])
    error_message = "Name each generation with 1 to 32 lowercase letters, digits, and hyphens, such as 1 or 2027-01: the name of its secret ends with it."
  }

  validation {
    condition     = alltrue([for signer in keys(var.generations.api_token) : can(regex("^[a-z][a-z0-9]*(-[a-z0-9]+)*$", signer))])
    error_message = "Name each signer of api_token as its caller, web or a context, in lowercase letters, digits, and single hyphens, such as reservation."
  }

  # The signers are the callers of the APIs, and no others: a caller signs
  # each of its calls with its own private key, and only a caller holds one.
  validation {
    condition     = length(setsubtract(keys(var.generations.api_token), [for caller, apis in var.calls : caller if length(apis) > 0])) == 0
    error_message = "api_token names a signer that calls no API (infra/callers/<caller>.gen.json): ${join(", ", sort(setsubtract(keys(var.generations.api_token), [for caller, apis in var.calls : caller if length(apis) > 0])))}. Only a caller of an API signs tokens: remove its entry from key_generations in the env.hcl of every environment."
  }

  validation {
    condition     = length(setsubtract([for caller, apis in var.calls : caller if length(apis) > 0], keys(var.generations.api_token))) == 0
    error_message = "A caller of an API (infra/callers/<caller>.gen.json) has no entry in api_token: ${join(", ", sort(setsubtract([for caller, apis in var.calls : caller if length(apis) > 0], keys(var.generations.api_token))))}. Each caller signs its tokens with a key of its own: add the generation of its key to key_generations in the env.hcl of every environment, such as <caller> = [\"1\"]."
  }
}

variable "calls" {
  description = <<-EOT
    The APIs that each caller may call, by the name of the caller: the list `apis` of `infra/callers/<caller>.gen.json`, which `make gen` writes for web and for every context from `x-callers` of the API documents (TPL-0033), such as `{ web = ["facility", "reservation"], reservation = ["facility"], facility = [], notification = [] }`.
    A caller with at least one API signs its tokens, and needs its generations in `generations.api_token`. An API verifies the tokens of the callers whose lists name it, with their public keys, and of no other.
  EOT
  type        = map(list(string))

  validation {
    condition     = alltrue([for name in concat(keys(var.calls), flatten(values(var.calls))) : can(regex("^[a-z][a-z0-9]*(-[a-z0-9]+)*$", name))])
    error_message = "Name each caller and each API as web or a context, in lowercase letters, digits, and single hyphens, such as facility."
  }
}
