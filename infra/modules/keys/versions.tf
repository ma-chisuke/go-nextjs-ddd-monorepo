terraform {
  required_version = ">= 1.17"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 6.0"
    }
    # The ephemeral resource random_password, whose value never enters the
    # state.
    random = {
      source  = "hashicorp/random"
      version = ">= 3.7"
    }
    # The ephemeral resource tls_private_key, from version 4.1.0, whose value
    # never enters the state either.
    tls = {
      source  = "hashicorp/tls"
      version = ">= 4.1"
    }
  }
}
