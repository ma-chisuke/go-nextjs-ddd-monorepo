terraform {
  required_version = ">= 1.17"

  required_providers {
    # aws_cognito_managed_login_branding, from version 6.12.0, which reads
    # the style of a client in a user pool with several clients from 6.13.0.
    aws = {
      source  = "hashicorp/aws"
      version = ">= 6.13"
    }
  }
}
