# What the module plans, without an AWS account: the provider is a mock, so
# `terraform test` needs no credentials and creates nothing. The policy
# documents are computed by the provider, so the tests look at the subjects
# that the module puts into them.

mock_provider "aws" {
  mock_data "aws_partition" {
    defaults = {
      partition = "aws"
    }
  }

  mock_data "aws_region" {
    defaults = {
      region = "ap-northeast-1"
    }
  }

  mock_data "aws_caller_identity" {
    defaults = {
      account_id = "111111111111"
    }
  }

  mock_data "aws_iam_policy_document" {
    defaults = {
      json = "{}"
    }
  }

  mock_resource "aws_iam_openid_connect_provider" {
    defaults = {
      arn = "arn:aws:iam::111111111111:oidc-provider/token.actions.githubusercontent.com"
    }
  }

  mock_data "aws_iam_openid_connect_provider" {
    defaults = {
      arn = "arn:aws:iam::111111111111:oidc-provider/token.actions.githubusercontent.com"
    }
  }
}

variables {
  environment  = "stg"
  repository   = "octo-org/octo-repo"
  state_bucket = "octo-terraform-state"
}

run "the_plan_role_is_for_pull_requests_and_read_only" {
  command = plan

  assert {
    condition     = output.plan_subject == "repo:octo-org/octo-repo:pull_request"
    error_message = "Only a job of a pull request of the repository may assume the read-only role."
  }

  assert {
    condition     = aws_iam_role_policy_attachment.plan_read_only.policy_arn == "arn:aws:iam::aws:policy/ReadOnlyAccess"
    error_message = "The role that plans must be read-only."
  }
}

run "the_deploy_role_is_for_one_github_environment" {
  command = plan

  assert {
    condition     = output.deploy_subject == "repo:octo-org/octo-repo:environment:stg"
    error_message = "Only a job of the GitHub Environment of this environment may assume the role that deploys."
  }

  assert {
    condition     = length(aws_iam_role_policy_attachment.deploy) == 1
    error_message = "The role that deploys gets the policies of deploy_policy_arns."
  }
}

run "the_immutable_form_of_a_repository_is_accepted" {
  command = plan

  variables {
    repository = "octo-org@123456/octo-repo@456789"
  }

  assert {
    condition     = output.deploy_subject == "repo:octo-org@123456/octo-repo@456789:environment:stg"
    error_message = "The subject must hold the repository as it was given."
  }
}

run "an_existing_provider_is_used" {
  command = plan

  variables {
    create_provider = false
  }

  assert {
    condition     = length(aws_iam_openid_connect_provider.github) == 0
    error_message = "With create_provider = false, the module creates no provider."
  }
}

run "a_wildcard_in_the_repository_is_rejected" {
  command = plan

  variables {
    repository = "octo-org/*"
  }

  expect_failures = [var.repository]
}

run "a_subject_smuggled_into_the_repository_is_rejected" {
  command = plan

  variables {
    repository = "octo-org/octo-repo:ref:refs/heads/main"
  }

  expect_failures = [var.repository]
}

run "a_role_without_policies_is_rejected" {
  command = plan

  variables {
    deploy_policy_arns = []
  }

  expect_failures = [var.deploy_policy_arns]
}

run "without_a_smoke_test_there_is_no_role_for_it" {
  command = plan

  assert {
    condition     = length(aws_iam_role.smoke) == 0 && length(aws_iam_role_policy.smoke) == 0
    error_message = "An environment that names no GitHub Environment of a smoke test gets no role for one."
  }

  assert {
    condition     = output.smoke_role_arn == null && output.smoke_subject == null
    error_message = "Without the role, its outputs are null."
  }
}

run "the_smoke_role_is_for_a_github_environment_of_its_own" {
  command = plan

  variables {
    smoke_environment = "stg-smoke"
  }

  assert {
    condition     = output.smoke_subject == "repo:octo-org/octo-repo:environment:stg-smoke"
    error_message = "Only a job of the GitHub Environment of the smoke test may assume its role."
  }

  assert {
    condition     = output.deploy_subject == "repo:octo-org/octo-repo:environment:stg"
    error_message = "The role that deploys still trusts the GitHub Environment of the deployment alone."
  }

  assert {
    condition     = aws_iam_role.smoke[0].name == "github-smoke"
    error_message = "The role of the smoke test is github-smoke."
  }
}

run "the_smoke_role_does_what_the_test_does_and_nothing_else" {
  command = plan

  variables {
    smoke_environment = "stg-smoke"
  }

  assert {
    condition     = length(data.aws_iam_policy_document.smoke[0].statement) == 2
    error_message = "The policy of the smoke test has two statements: the user pool and the logs."
  }

  assert {
    condition = data.aws_iam_policy_document.smoke[0].statement[0].actions == toset([
      "cognito-idp:AdminAddUserToGroup",
      "cognito-idp:AdminCreateUser",
      "cognito-idp:AdminDeleteUser",
      "cognito-idp:AdminSetUserPassword",
      "cognito-idp:ListGroups",
      "cognito-idp:ListUsers",
    ])
    error_message = "On a user pool, the role calls what tools/scripts/smoke-deployed.sh calls, and nothing else."
  }

  assert {
    condition     = data.aws_iam_policy_document.smoke[0].statement[0].resources == toset(["arn:aws:cognito-idp:ap-northeast-1:111111111111:userpool/*"])
    error_message = "The statement names the user pools of this account and Region alone."
  }

  assert {
    condition     = data.aws_iam_policy_document.smoke[0].statement[1].actions == toset(["logs:FilterLogEvents"])
    error_message = "On the logs, the role reads and does nothing else."
  }

  assert {
    condition     = data.aws_iam_policy_document.smoke[0].statement[1].resources == toset(["arn:aws:logs:ap-northeast-1:111111111111:log-group:/stg/*:*"])
    error_message = "The statement names the log groups of this environment alone."
  }

  assert {
    condition     = length(aws_iam_role_policy_attachment.deploy) == 1
    error_message = "The role of the smoke test gets no managed policy: the one attachment is that of the role that deploys."
  }
}

run "the_environment_of_the_deployment_is_rejected_for_the_smoke_test" {
  command = plan

  variables {
    smoke_environment = "stg"
  }

  expect_failures = [var.smoke_environment]
}

run "a_subject_smuggled_into_the_smoke_environment_is_rejected" {
  command = plan

  variables {
    smoke_environment = "stg-smoke:ref:refs/heads/main"
  }

  expect_failures = [var.smoke_environment]
}
