# The web front end of an environment: infra/modules/web. The server of
# Next.js, behind the one public load balancer (TPL-0014).

locals {
  env      = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  mocks    = read_terragrunt_config("${dirname(find_in_parent_folders("root.hcl"))}/mocks.hcl").locals
  emulator = get_env("INFRA_EMULATOR", "") != ""

  # The tag of the image: a hash of what the image is built from, so a
  # deployment restarts the server only when the frontend changed.
  image_tag = run_cmd("--terragrunt-quiet", "${get_repo_root()}/tools/scripts/images.sh", "tag", "web")

  # The tag of the image of the collector beside the server, in the same way
  # (TPL-0035).
  collector_tag = run_cmd("--terragrunt-quiet", "${get_repo_root()}/tools/scripts/images.sh", "tag", "collector")

  # The APIs that the server may call: those whose documents name web in
  # x-callers. `make gen` writes the file (TPL-0033).
  calls = jsondecode(file("${get_repo_root()}/infra/callers/web.gen.json")).apis
}

terraform {
  source = "${get_repo_root()}/infra/modules//web"
}

dependency "network" {
  config_path = "../network"

  mock_outputs                            = local.mocks.network
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "registry" {
  config_path = "../registry"

  mock_outputs                            = local.mocks.registry
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "platform" {
  config_path = "../platform"

  mock_outputs                            = local.mocks.platform
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "keys" {
  config_path = "../keys"

  mock_outputs                            = local.mocks.keys
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

# The provider of OpenID Connect, and the origin of the site, which the
# module web compares with its domain name: the mock names the origin of this
# environment, so that a plan before the first apply passes.
dependency "identity" {
  config_path = "../identity"

  mock_outputs = merge(local.mocks.identity, {
    environment_variables = merge(local.mocks.identity.environment_variables, {
      WEB_ORIGIN = "https://${local.env.domain_name}"
    })
  })
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}
# init:remove:begin

# The APIs that the server calls, for their addresses and their groups.
# Their units are applied first.
dependency "facility" {
  config_path = "../contexts/facility"

  mock_outputs                            = local.mocks.contexts["facility"]
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}

dependency "reservation" {
  config_path = "../contexts/reservation"

  mock_outputs                            = local.mocks.contexts["reservation"]
  mock_outputs_allowed_terraform_commands = ["init", "validate", "plan"]
}
# init:remove:end

inputs = merge(
  {
    environment = local.env.name

    image          = "${dependency.registry.outputs.repository_urls["web"]}:${local.image_tag}"
    repository_arn = dependency.registry.outputs.repository_arns["web"]

    # The collector beside the server, and the share of the traces that the
    # environment keeps (TPL-0035).
    collector = {
      image          = "${dependency.registry.outputs.repository_urls["collector"]}:${local.collector_tag}"
      repository_arn = dependency.registry.outputs.repository_arns["collector"]
    }
    trace_sampling_ratio = local.env.trace_sampling_ratio

    # The working hours of the environment, or null (TPL-0034): outside them,
    # the server runs no task.
    working_hours = local.env.working_hours

    cluster_arn                = dependency.platform.outputs.cluster_arn
    namespace_arn              = dependency.platform.outputs.namespace_arn
    services_security_group_id = dependency.platform.outputs.services_security_group_id

    vpc_id            = dependency.network.outputs.vpc_id
    public_subnet_ids = dependency.network.outputs.public_subnet_ids
    subnet_ids        = dependency.network.outputs.private_subnet_ids

    # The group of each API that the server may call, from the unit of that
    # context, which this unit names as a dependency: the module lets the
    # server reach those APIs on 8080 and each of them accept it, and nothing
    # else (TPL-0033).
    calls = { for api in local.calls : api => dependency[api].outputs.security_group_id }

    domain_name         = local.env.domain_name
    hosted_zone_id      = local.env.hosted_zone_id
    desired_count       = local.env.desired_count
    deletion_protection = local.env.deletion_protection

    # How long the bucket keeps the access log of the load balancer
    # (TPL-0035).
    access_log_retention_days = local.env.access_log_retention_days

    # The secrets of the sessions, and the private key with which the server
    # signs a token for each call of an API, when it calls one (TPL-0030).
    secrets = merge(dependency.keys.outputs.session_secrets, dependency.keys.outputs.signing_secrets["web"])

    # The variables of the service `web` in compose.yaml: the provider of
    # OpenID Connect and the origin of the site, from the unit identity, whose
    # client is public, so there is no OIDC_CLIENT_SECRET (TPL-0030); and the
    # addresses of the APIs.
    environment_variables = merge(
      dependency.identity.outputs.environment_variables,
      {
        # init:remove:begin
        FACILITY_API_URL    = dependency.facility.outputs.api_url
        RESERVATION_API_URL = dependency.reservation.outputs.api_url
        # init:remove:end
      },
    )
  },
  # AWS Emulator holds no hosted zone of the team and never issues a
  # certificate, so the rehearsal creates the one and requests the other
  # itself, and names them here (tools/scripts/infra.sh).
  local.emulator ? {
    hosted_zone_id  = get_env("INFRA_EMULATOR_HOSTED_ZONE_ID")
    certificate_arn = get_env("INFRA_EMULATOR_CERTIFICATE_ARN")
  } : {},
)
