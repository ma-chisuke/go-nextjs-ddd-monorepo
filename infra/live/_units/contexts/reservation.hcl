# The Reservation context: infra/modules/context-service. Three processes,
# as in compose.yaml: its API, which calls the API of Facility; the relay of
# its outbox, which puts its events on the bus (TPL-0013); and its consumer,
# which reads the events of Facility from its queue, and runs the jobs whose
# schedules put their invocations there (TPL-0036). A job of the way task,
# such as summarize-usage, runs in a task of its own, which no service runs:
# its schedule starts the task at the time of the job.

locals {
  env   = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  mocks = read_terragrunt_config("${dirname(find_in_parent_folders("root.hcl"))}/mocks.hcl").locals

  name = "reservation"

  # The tag of the image: a hash of what the image is built from, so a
  # deployment restarts this context only when it changed.
  image_tag = run_cmd("--terragrunt-quiet", "${get_repo_root()}/tools/scripts/images.sh", "tag", local.name)

  # The tag of the image of the collector beside each process, in the same
  # way (TPL-0035).
  collector_tag = run_cmd("--terragrunt-quiet", "${get_repo_root()}/tools/scripts/images.sh", "tag", "collector")

  # The APIs that this context may call: those whose documents name it in
  # x-callers. `make gen` writes the file (TPL-0033).
  calls = jsondecode(file("${get_repo_root()}/infra/callers/${local.name}.gen.json")).apis
}

terraform {
  source = "${get_repo_root()}/infra/modules//context-service"
}

dependency "network" {
  config_path = "../../network"

  mock_outputs                            = local.mocks.network
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "registry" {
  config_path = "../../registry"

  mock_outputs                            = local.mocks.registry
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "database" {
  config_path = "../../database"

  mock_outputs                            = local.mocks.database
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "platform" {
  config_path = "../../platform"

  mock_outputs                            = local.mocks.platform
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "keys" {
  config_path = "../../keys"

  mock_outputs                            = local.mocks.keys
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

# The API that this context calls, for its address and its group. Its unit
# is applied first.
dependency "facility" {
  config_path = "../facility"

  mock_outputs                            = local.mocks.contexts["facility"]
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

inputs = {
  environment = local.env.name
  name        = local.name

  image          = "${dependency.registry.outputs.repository_urls[local.name]}:${local.image_tag}"
  repository_arn = dependency.registry.outputs.repository_arns[local.name]

  # The collector beside every process, and the share of the traces that the
  # environment keeps (TPL-0035).
  collector = {
    image          = "${dependency.registry.outputs.repository_urls["collector"]}:${local.collector_tag}"
    repository_arn = dependency.registry.outputs.repository_arns["collector"]
  }
  trace_sampling_ratio = local.env.trace_sampling_ratio

  # The working hours of the environment, or null (TPL-0034): outside them,
  # every service of the context runs no task.
  working_hours = local.env.working_hours

  cluster_arn                = dependency.platform.outputs.cluster_arn
  namespace_arn              = dependency.platform.outputs.namespace_arn
  services_security_group_id = dependency.platform.outputs.services_security_group_id
  event_bus                  = dependency.platform.outputs.event_bus

  vpc_id     = dependency.network.outputs.vpc_id
  subnet_ids = dependency.network.outputs.private_subnet_ids

  # The group of each API that the context may call, from the unit of that
  # context, which this unit names as a dependency: the module lets the
  # context reach those APIs on 8080 and each of them accept it, and nothing
  # else (TPL-0033).
  calls = { for api in local.calls : api => dependency[api].outputs.security_group_id }

  # With a reader, the processes also get DATABASE_READ_URL (TPL-0032).
  database = {
    security_group_id = dependency.database.outputs.security_group_id
    secret_arn        = dependency.database.outputs.runtime_secret_arns[local.name]
    has_reader        = dependency.database.outputs.has_reader
  }

  # The API verifies the tokens of the callers that its document names, with
  # their public keys, and signs its own calls of other APIs with the private
  # key of the context, if it makes any (TPL-0030).
  api = {
    desired_count = local.env.desired_count
    secrets       = merge(dependency.keys.outputs.verifying_secrets[local.name], dependency.keys.outputs.signing_secrets[local.name])
  }

  # One relay is enough: more of them would only take turns on the outbox. It
  # calls no API and serves none, so it gets no key. The consumer handles the
  # events of its queue, as many tasks as the API has, as the worker of
  # Notification does; it calls no API and serves none either.
  workers = {
    relay = {
      command = ["relay"]
    }
    consumer = {
      command       = ["consumer"]
      desired_count = local.env.desired_count
    }
  }

  publishes_events = true

  # The events that contracts/events/reservation.asyncapi.yaml receives.
  # `make gen` writes the file from that document, and the local system reads
  # it too (infra/local/main.tf).
  subscription = jsondecode(file("${get_repo_root()}/infra/subscriptions/${local.name}.gen.json"))

  # The jobs of the context, with their schedules and their ways (TPL-0036):
  # each of the way queue puts an invocation on the queue of the
  # subscription, which the consumer runs; each of the way task gets the task
  # definition <environment>-reservation-job-<job>, whose schedule starts a
  # task of it, and its share of the rule of the failed jobs of the unit
  # monitoring. lint-arch compares the file with the list of jobs of
  # backend/cmd/reservation (rule arch/job-list), and the local system reads
  # its jobs of the way queue too (infra/local/main.tf).
  jobs = jsondecode(file("${get_repo_root()}/infra/live/_units/contexts/${local.name}.jobs.json")).jobs

  environment_variables = {
    FACILITY_API_URL = dependency.facility.outputs.api_url
  }
}
