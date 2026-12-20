# The keys of an environment: infra/modules/keys. The secrets of the sessions
# of the web server, and a key pair for each caller of an API, with which it
# signs its tokens and the APIs that it calls verify them (TPL-0030). The
# generations of each key are key_generations in env.hcl, and a key is
# replaced by changing them (docs/guides/replace-a-key.md). The units of web
# and of the contexts read the secrets from this unit, which is applied
# before them.

locals {
  env = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals

  # The APIs that each caller may call, web and every context: those whose
  # documents name it in x-callers. `make gen` writes the files (TPL-0033).
  callers = "${get_repo_root()}/infra/callers"
  calls = {
    for file in fileset(local.callers, "*.gen.json") :
    trimsuffix(file, ".gen.json") => jsondecode(file("${local.callers}/${file}")).apis
  }
}

terraform {
  source = "${get_repo_root()}/infra/modules//keys"
}

inputs = {
  environment = local.env.name
  generations = local.env.key_generations
  calls       = local.calls
}
