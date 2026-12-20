# The provider of OpenID Connect of one environment (TPL-0030): a user pool of
# Amazon Cognito with managed login, at a prefix domain of Amazon Cognito, and
# the client of the web server in it. Amazon Cognito owns the screens of
# sign-in, sign-up, the confirmation of an address, and a forgotten password,
# and sends their mail itself. A person signs in with the email address, and
# the groups of the user pool are the roles.
#
# The client is public: it has no secret, and PKCE proves that a code is its
# own. Its callback and its sign-out are built from the origin of the site,
# the one that the module hands to the web tasks as WEB_ORIGIN, so the server
# sends a person to no address that the client does not allow.
#
# The web tasks reach the domain over the internet alone: Amazon Cognito
# serves a user pool domain through no VPC endpoint, so the private subnets
# have a NAT gateway (the module network) and the group of the web tasks
# allows HTTPS out (the module web).

data "aws_region" "current" {}

locals {
  # The address to which the provider sends a person back, and the one to
  # which it sends a person after signing out: the origin itself.
  callback_url = "${var.web_origin}${var.callback_path}"
  sign_out_url = var.web_origin

  # Where the managed login of the user pool answers.
  domain = "${aws_cognito_user_pool_domain.this.domain}.auth.${data.aws_region.current.region}.amazoncognito.com"
}

resource "aws_cognito_user_pool" "this" {
  name = "${var.environment}-identity"

  # Essentials, the plan that managed login needs; Lite has only the classic
  # hosted UI.
  user_pool_tier      = "ESSENTIALS"
  deletion_protection = var.deletion_protection ? "ACTIVE" : "INACTIVE"

  # A person signs in with the email address, in any case, and confirms it
  # with a code that Amazon Cognito sends there. A new address replaces the
  # old one only once it is confirmed.
  username_attributes      = ["email"]
  auto_verified_attributes = ["email"]

  username_configuration {
    case_sensitive = false
  }

  user_attribute_update_settings {
    attributes_require_verification_before_update = ["email"]
  }

  account_recovery_setting {
    recovery_mechanism {
      name     = "verified_email"
      priority = 1
    }
  }

  # A person signs up on the screens of managed login. A product that
  # invites its people instead sets allow_admin_create_user_only.
  admin_create_user_config {
    allow_admin_create_user_only = false
  }

  # Amazon Cognito sends the mail itself, from no-reply@verificationemail.com,
  # within a limit of mail a day for the account; docs/guides/deploy.md says
  # what a product changes to send through Amazon SES.
  email_configuration {
    email_sending_account = "COGNITO_DEFAULT"
  }
}

resource "aws_cognito_user_pool_domain" "this" {
  domain       = var.domain_prefix
  user_pool_id = aws_cognito_user_pool.this.id

  # Managed login; 1 would be the classic hosted UI.
  managed_login_version = 2
}

# The client of the web server: the authorization code flow, with the scopes
# that a sign-in asks for (frontend/src/lib/session/server/provider.ts), and
# without a secret.
resource "aws_cognito_user_pool_client" "web" {
  name         = "web"
  user_pool_id = aws_cognito_user_pool.this.id

  generate_secret = false

  allowed_oauth_flows_user_pool_client = true
  allowed_oauth_flows                  = ["code"]
  allowed_oauth_scopes                 = ["openid", "email"]
  supported_identity_providers         = ["COGNITO"]
  callback_urls                        = [local.callback_url]
  logout_urls                          = [local.sign_out_url]

  # The password, which managed login asks for with SRP, and the renewal of
  # tokens. No custom flow: it needs a Lambda trigger, and managed login
  # does not offer it.
  explicit_auth_flows = ["ALLOW_USER_SRP_AUTH", "ALLOW_REFRESH_TOKEN_AUTH"]

  # A sign-in, a confirmation, or a reset of a password for an address that
  # has no account answers as for one that has.
  prevent_user_existence_errors = "ENABLED"
  enable_token_revocation       = true
}

# Managed login shows its screens to a client that has a style, and Amazon
# Cognito gives none to a client that the API creates. This one is the style
# of Amazon Cognito.
resource "aws_cognito_managed_login_branding" "web" {
  user_pool_id = aws_cognito_user_pool.this.id
  client_id    = aws_cognito_user_pool_client.web.id

  use_cognito_provided_values = true
}

# The roles. Amazon Cognito lists the groups of a person in the claim
# cognito:groups of the ID token, and leaves the claim out for a person in no
# group, whom the web server then reads as a person without a role.
resource "aws_cognito_user_group" "this" {
  for_each = var.groups

  name         = each.key
  description  = each.value
  user_pool_id = aws_cognito_user_pool.this.id
}
