# The provider of OpenID Connect of an environment: infra/modules/identity. A
# user pool of Amazon Cognito with managed login, and the client of the web
# server, which signs a person in there (TPL-0030). The unit of web reads the
# variables of its tasks from this unit, which is applied before it.

locals {
  env    = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  system = read_terragrunt_config("${dirname(find_in_parent_folders("root.hcl"))}/system.hcl").locals

  # The path at which the web server takes a person back from the provider,
  # read from the code, so that the callback that the client allows is the
  # one that the server sends. A change to the line that declares it fails
  # here, in every run of the unit.
  callback_path = regex(
    "export const callbackPath = \"(/[^\"]*)\";",
    file("${get_repo_root()}/frontend/src/lib/session/cookies.ts"),
  )[0]
}

terraform {
  source = "${get_repo_root()}/infra/modules//identity"
}

inputs = {
  environment = local.env.name

  # The prefix of the domain of managed login, unique in the Region among all
  # accounts: the name of the system, the environment, and the account, such
  # as room-booking-stg-111111111111.
  domain_prefix = "${local.system.system}-${local.env.name}-${local.env.account_id}"

  # The origin at which the load balancer of the unit web serves the site.
  web_origin    = "https://${local.env.domain_name}"
  callback_path = local.callback_path

  deletion_protection = local.env.deletion_protection

  # The roles that the code names, each a group of the user pool.
  groups = {
    # init:remove:begin
    staff = "The people who run the rooms: they register and retire a room, and cancel a reservation that another person booked."
    # init:remove:end
  }
}
