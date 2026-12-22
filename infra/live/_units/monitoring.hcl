# The alarms, the dashboard, and the topic of the alarms of an environment:
# infra/modules/monitoring (TPL-0035). It reads the names of what the alarms
# watch from the units that create those things, so it is applied after all
# of them.

locals {
  env    = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  system = read_terragrunt_config("${dirname(find_in_parent_folders("root.hcl"))}/system.hcl").locals
  mocks  = read_terragrunt_config("${dirname(find_in_parent_folders("root.hcl"))}/mocks.hcl").locals
}

terraform {
  source = "${get_repo_root()}/infra/modules//monitoring"
}

dependency "platform" {
  config_path = "../platform"

  mock_outputs                            = local.mocks.platform
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "database" {
  config_path = "../database"

  mock_outputs                            = local.mocks.database
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "web" {
  config_path = "../web"

  mock_outputs                            = local.mocks.web
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}
# init:remove:begin

# Every context of system.hcl, for its services, its subscription, and its
# relays. A context that this unit does not name fails `make validate-live`
# below, where the inputs index the dependencies by the list of contexts.
dependency "facility" {
  config_path = "../contexts/facility"

  mock_outputs                            = local.mocks.contexts["facility"]
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "notification" {
  config_path = "../contexts/notification"

  mock_outputs                            = local.mocks.contexts["notification"]
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "reservation" {
  config_path = "../contexts/reservation"

  mock_outputs                            = local.mocks.contexts["reservation"]
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}
# init:remove:end

inputs = {
  environment  = local.env.name
  cluster_name = dependency.platform.outputs.cluster_name

  # Every service of the cluster: web, and those of each context.
  services = concat(
    [dependency.web.outputs.service_name],
    flatten([for context in local.system.contexts : dependency[context].outputs.service_names]),
  )

  load_balancer = {
    arn_suffix              = dependency.web.outputs.load_balancer_arn_suffix
    target_group_arn_suffix = dependency.web.outputs.target_group_arn_suffix
    service_name            = dependency.web.outputs.service_name
  }

  # Whether the services stop outside the working hours of the environment
  # (TPL-0034), which leaves out the alarms that cannot tell (env.hcl).
  tasks_stop_outside_working_hours = local.env.working_hours != null

  # Terraform leaves an output whose value is null out of the outputs of a
  # unit, so a context without a subscription has no key `subscription`.
  event_bus_name = dependency.platform.outputs.event_bus.name
  subscriptions = {
    for context in local.system.contexts : context => dependency[context].outputs.subscription
    if try(dependency[context].outputs.subscription, null) != null
  }
  relays = flatten([for context in local.system.contexts : dependency[context].outputs.relays])

  # The jobs of a context (TPL-0036), for the alarms on the dead-letter queue
  # of their schedules, and for the rule of the failed jobs, which names the
  # families of the task definitions of the jobs of the way task; a context
  # without jobs has no key `jobs`, as for `subscription`.
  jobs = {
    for context in local.system.contexts : context => dependency[context].outputs.jobs
    if try(dependency[context].outputs.jobs, null) != null
  }

  database = {
    instance_identifiers = dependency.database.outputs.instance_identifiers
    serverless           = dependency.database.outputs.serverless
  }

  # Who receives the notifications of the topic (env.hcl).
  subscribers = local.env.alarm_subscribers
}
