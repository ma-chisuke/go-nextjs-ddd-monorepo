# What a unit sees of a unit that it depends on while that unit has no state
# yet: in `terraform validate` without an account, and in a plan before the
# first apply. An apply never uses these values (`mock_outputs_allowed_
# terraform_commands` in _units/). The values only have the shape of the real
# outputs.

locals {
  system = read_terragrunt_config("${get_terragrunt_dir()}/system.hcl").locals

  images = concat(local.system.contexts, ["web", "db", "collector"])

  # The APIs that each caller may call (infra/callers/), for the keys.
  callers_dir = "${get_repo_root()}/infra/callers"
  callers = {
    for file in fileset(local.callers_dir, "*.gen.json") :
    trimsuffix(file, ".gen.json") => jsondecode(file("${local.callers_dir}/${file}")).apis
  }
  secret_arn = "arn:aws:secretsmanager:ap-northeast-1:000000000000:secret:mock/keys"

  network = {
    vpc_id                      = "vpc-00000000000000000"
    availability_zones          = ["ap-northeast-1a", "ap-northeast-1c"]
    public_subnet_ids           = ["subnet-00000000000000001", "subnet-00000000000000002"]
    private_subnet_ids          = ["subnet-00000000000000003", "subnet-00000000000000004"]
    database_subnet_ids         = ["subnet-00000000000000005", "subnet-00000000000000006"]
    endpoints_security_group_id = "sg-00000000000000001"
    s3_prefix_list_id           = "pl-00000000"
  }

  registry = {
    repository_urls = { for image in local.images : image => "000000000000.dkr.ecr.ap-northeast-1.amazonaws.com/${image}" }
    repository_arns = { for image in local.images : image => "arn:aws:ecr:ap-northeast-1:000000000000:repository/${image}" }
  }

  database = {
    security_group_id = "sg-00000000000000002"
    runtime_secret_arns = {
      for context in local.system.contexts :
      context => "arn:aws:secretsmanager:ap-northeast-1:000000000000:secret:mock/database/${context}/runtime-000000"
    }
    # The mocks are the same in every environment: a cluster with one
    # instance of Aurora Serverless v2.
    has_reader           = false
    instance_identifiers = ["mock-1"]
    serverless           = true
  }

  platform = {
    cluster_arn                = "arn:aws:ecs:ap-northeast-1:000000000000:cluster/mock"
    namespace_arn              = "arn:aws:servicediscovery:ap-northeast-1:000000000000:namespace/ns-0000000000000000"
    services_security_group_id = "sg-00000000000000003"
    cluster_name               = "mock"
    event_bus = {
      name = local.system.event_bus_name
      arn  = "arn:aws:events:ap-northeast-1:000000000000:event-bus/${local.system.event_bus_name}"
    }
  }

  # The keys, as the module keys hands them on, with one generation of each:
  # the private key of each caller of an API, and the public keys of its
  # callers for each API.
  keys = {
    session_secrets = {
      SESSION_KEY_1 = "${local.secret_arn}/session/1-000000"
    }
    signing_secrets = {
      for caller, apis in local.callers : caller => {
        for name in ["API_TOKEN_SIGNING_KEY"] : name => "${local.secret_arn}/api-token/${caller}/1/private-000000"
        if length(apis) > 0
      }
    }
    verifying_secrets = {
      for api in keys(local.callers) : api => {
        for caller, apis in local.callers :
        "API_TOKEN_PUBLIC_KEY_1_${upper(replace(caller, "-", "_"))}" => "${local.secret_arn}/api-token/${caller}/1/public-000000"
        if contains(apis, api)
      }
    }
  }

  # The variables of the web tasks, as the module identity hands them on. The
  # unit of web replaces WEB_ORIGIN with the origin of its environment.
  identity = {
    environment_variables = {
      OIDC_ISSUER_URL   = "https://cognito-idp.ap-northeast-1.amazonaws.com/ap-northeast-1_Mock00000"
      OIDC_CLIENT_ID    = "mock0000000000000000000000"
      OIDC_ROLES_CLAIM  = "cognito:groups"
      OIDC_SIGN_OUT_URL = "https://mock.auth.ap-northeast-1.amazoncognito.com/logout?client_id=mock0000000000000000000000&logout_uri=https%3A%2F%2Fmock.example.com"
      WEB_ORIGIN        = "https://mock.example.com"
    }
    user_pool_id = "ap-northeast-1_Mock00000"
  }

  # The unit of web, as the unit monitoring reads it: its service, and the
  # dimensions of its load balancer and its target group in CloudWatch.
  web = {
    service_name             = "web"
    load_balancer_arn_suffix = "app/mock-web/0000000000000000"
    target_group_arn_suffix  = "targetgroup/mock-web/0000000000000000"
  }

  # The unit of a context, as the unit of a caller of its API reads it: the
  # address at which the API answers, and the group that accepts the caller
  # (infra/modules/context-service). Each context has a group of its own. The
  # unit monitoring reads its services, its subscription, and its relays: a
  # mock context runs one service, and has neither.
  contexts = {
    for context in local.system.contexts : context => {
      api_url           = "http://${context}:8080"
      security_group_id = "sg-${substr(sha256(context), 0, 17)}"
      service_names     = [context]
      subscription      = null
      jobs              = null
      relays            = []
    }
  }
}
