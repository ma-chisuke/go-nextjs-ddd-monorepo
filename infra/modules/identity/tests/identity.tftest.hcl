# What the module plans, without an AWS account: the provider is a mock, so
# `terraform test` needs no credentials and creates nothing.

mock_provider "aws" {
  mock_data "aws_region" {
    defaults = {
      region = "ap-northeast-1"
    }
  }
}

# The user pool and the client, as AWS would name them during the apply.
override_resource {
  target          = aws_cognito_user_pool.this
  override_during = plan
  values = {
    id       = "ap-northeast-1_AbCdEf123"
    endpoint = "cognito-idp.ap-northeast-1.amazonaws.com/ap-northeast-1_AbCdEf123"
  }
}

override_resource {
  target          = aws_cognito_user_pool_client.web
  override_during = plan
  values = {
    id = "1example23456789abcdefghij"
  }
}

variables {
  environment   = "test"
  domain_prefix = "room-booking-test-111111111111"
  web_origin    = "https://test.example.com"
  callback_path = "/auth/callback"
  groups = {
    staff = "The people who run the rooms."
  }
  deletion_protection = false
}

run "the_client_is_public_and_signs_in_with_a_code" {
  command = plan

  assert {
    condition     = aws_cognito_user_pool_client.web.generate_secret == false
    error_message = "The client has no secret: the web server signs in as a public client, with PKCE (TPL-0030)."
  }

  assert {
    condition = (
      aws_cognito_user_pool_client.web.allowed_oauth_flows_user_pool_client == true
      && toset(aws_cognito_user_pool_client.web.allowed_oauth_flows) == toset(["code"])
      && toset(aws_cognito_user_pool_client.web.allowed_oauth_scopes) == toset(["openid", "email"])
      && toset(aws_cognito_user_pool_client.web.supported_identity_providers) == toset(["COGNITO"])
    )
    error_message = "The client signs a person in with the authorization code flow, at the user pool alone, for an ID token with the email address."
  }

  assert {
    condition     = !contains(aws_cognito_user_pool_client.web.explicit_auth_flows, "ALLOW_CUSTOM_AUTH")
    error_message = "The client offers no custom flow, which needs a Lambda trigger."
  }

  assert {
    condition     = !contains(keys(output.environment_variables), "OIDC_CLIENT_SECRET")
    error_message = "The web tasks get no secret of the client."
  }
}

run "the_client_allows_the_addresses_that_the_server_builds_from_its_origin" {
  command = plan

  assert {
    condition     = output.environment_variables.WEB_ORIGIN == "https://test.example.com"
    error_message = "The web tasks get the origin of the site as WEB_ORIGIN."
  }

  assert {
    condition     = aws_cognito_user_pool_client.web.callback_urls == toset(["${output.environment_variables.WEB_ORIGIN}/auth/callback"])
    error_message = "The client allows one callback, WEB_ORIGIN followed by the path of the callback of the server: Amazon Cognito refuses a sign-in whose redirect_uri differs from it in one character."
  }

  assert {
    condition     = aws_cognito_user_pool_client.web.logout_urls == toset([output.environment_variables.WEB_ORIGIN])
    error_message = "The client allows one address after the sign-out, WEB_ORIGIN itself."
  }

  assert {
    condition     = output.environment_variables.OIDC_SIGN_OUT_URL == "https://room-booking-test-111111111111.auth.ap-northeast-1.amazoncognito.com/logout?client_id=1example23456789abcdefghij&logout_uri=${urlencode(output.environment_variables.WEB_ORIGIN)}"
    error_message = "The sign-out of managed login names the client and sends a person back to WEB_ORIGIN, the address that the client allows."
  }
}

run "the_web_tasks_find_the_provider_and_the_roles" {
  command = plan

  assert {
    condition = (
      output.environment_variables.OIDC_ISSUER_URL == "https://cognito-idp.ap-northeast-1.amazonaws.com/ap-northeast-1_AbCdEf123"
      && output.environment_variables.OIDC_CLIENT_ID == "1example23456789abcdefghij"
    )
    error_message = "The web tasks get the issuer of the user pool, under which its discovery document lies, and the id of the client."
  }

  assert {
    condition     = output.environment_variables.OIDC_ROLES_CLAIM == "cognito:groups"
    error_message = "The roles are the groups, which Amazon Cognito lists in the claim cognito:groups of the ID token."
  }

  assert {
    condition     = keys(aws_cognito_user_group.this) == ["staff"] && aws_cognito_user_group.this["staff"].user_pool_id == "ap-northeast-1_AbCdEf123"
    error_message = "Each role is a group of the user pool."
  }

  assert {
    condition     = toset(keys(output.environment_variables)) == toset(["OIDC_ISSUER_URL", "OIDC_CLIENT_ID", "OIDC_ROLES_CLAIM", "OIDC_SIGN_OUT_URL", "WEB_ORIGIN"])
    error_message = "The module hands the web tasks the variables of the provider and the origin, and nothing else."
  }
}

run "a_person_signs_in_with_the_email_address_on_managed_login" {
  command = plan

  assert {
    condition = (
      aws_cognito_user_pool.this.username_attributes == toset(["email"])
      && aws_cognito_user_pool.this.auto_verified_attributes == toset(["email"])
      && aws_cognito_user_pool.this.username_configuration[0].case_sensitive == false
      && aws_cognito_user_pool.this.admin_create_user_config[0].allow_admin_create_user_only == false
    )
    error_message = "A person signs up and signs in with the email address, which Amazon Cognito confirms, in any case."
  }

  assert {
    condition = (
      aws_cognito_user_pool.this.user_pool_tier == "ESSENTIALS"
      && aws_cognito_user_pool_domain.this.managed_login_version == 2
      && aws_cognito_user_pool_domain.this.domain == "room-booking-test-111111111111"
      && aws_cognito_user_pool_domain.this.certificate_arn == null
      && aws_cognito_managed_login_branding.web.use_cognito_provided_values == true
    )
    error_message = "Managed login, at a prefix domain of Amazon Cognito, with its own style for the client: the plan Essentials and version 2 of the domain."
  }

  assert {
    condition     = aws_cognito_user_pool.this.email_configuration[0].email_sending_account == "COGNITO_DEFAULT"
    error_message = "Amazon Cognito sends the mail of the user pool itself."
  }
}

run "the_user_pool_follows_the_deletion_protection_of_the_environment" {
  command = plan

  assert {
    condition     = aws_cognito_user_pool.this.deletion_protection == "INACTIVE"
    error_message = "Without deletion protection, the user pool may be deleted."
  }
}

run "a_protected_environment_keeps_its_user_pool" {
  command = plan

  variables {
    deletion_protection = true
  }

  assert {
    condition     = aws_cognito_user_pool.this.deletion_protection == "ACTIVE"
    error_message = "With deletion protection, the user pool refuses to be deleted."
  }
}

run "a_prefix_that_amazon_cognito_refuses_is_refused" {
  command = plan

  variables {
    domain_prefix = "my-aws-app-stg-111111111111"
  }

  expect_failures = [var.domain_prefix]
}

run "a_prefix_that_is_too_long_is_refused" {
  command = plan

  variables {
    domain_prefix = "a-system-whose-name-is-much-too-long-for-a-prefix-stg-111111111111"
  }

  expect_failures = [var.domain_prefix]
}

run "an_origin_with_a_path_or_a_slash_is_refused" {
  command = plan

  variables {
    web_origin = "https://test.example.com/"
  }

  expect_failures = [var.web_origin]
}

run "an_origin_of_http_is_refused" {
  command = plan

  variables {
    web_origin = "http://test.example.com"
  }

  expect_failures = [var.web_origin]
}

run "a_callback_with_a_query_is_refused" {
  command = plan

  variables {
    callback_path = "/auth/callback?next=/"
  }

  expect_failures = [var.callback_path]
}
