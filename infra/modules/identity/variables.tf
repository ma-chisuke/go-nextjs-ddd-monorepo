variable "environment" {
  description = "The name of the environment, such as `stg`. The user pool is named after it."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]*$", var.environment))
    error_message = "The name of the environment is in lowercase letters, digits, and hyphens, and starts with a letter, such as stg."
  }
}

variable "domain_prefix" {
  description = <<-EOT
    The prefix of the domain of Amazon Cognito at which a person signs in, `<prefix>.auth.<Region>.amazoncognito.com`, such as `room-booking-stg-111111111111`.
    It is unique in the Region among all accounts, so the unit builds it from the name of the system, the environment, and the account.
    A project that wants a domain of its own, such as `id.example.com`, changes the module: [README](README.md#a-domain-of-your-own).
  EOT
  type        = string

  validation {
    condition     = can(regex("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$", var.domain_prefix))
    error_message = "The prefix \"${var.domain_prefix}\" is not one that Amazon Cognito accepts: 1 to 63 lowercase letters, digits, and hyphens, which neither starts nor ends with a hyphen."
  }

  validation {
    condition     = !can(regex("aws|amazon|cognito", var.domain_prefix))
    error_message = "The prefix \"${var.domain_prefix}\" holds aws, amazon, or cognito, which Amazon Cognito refuses in a prefix: change the prefix that infra/live/_units/identity.hcl builds from the name of the system."
  }
}

variable "web_origin" {
  description = <<-EOT
    The origin of the site, at which the load balancer of the module web serves it, such as `https://stg.example.com`.
    The client allows the callback and the sign-out built from it, and the module hands it to the web tasks as `WEB_ORIGIN`, from which the server builds the same addresses, so the two cannot differ.
  EOT
  type        = string

  validation {
    condition     = can(regex("^https://[a-z0-9]([a-z0-9.-]*[a-z0-9])?$", var.web_origin))
    error_message = "The origin \"${var.web_origin}\" is not https://<host> in lowercase, without a port, a path, or a slash at its end, such as https://stg.example.com: Amazon Cognito compares a callback with each address that the client allows, character by character."
  }
}

variable "callback_path" {
  description = "The path at which the web server takes a person back from the provider: `callbackPath` of `frontend/src/lib/session/cookies.ts`, which the unit reads, such as `/auth/callback`."
  type        = string

  validation {
    condition     = can(regex("^/[A-Za-z0-9/._~-]*$", var.callback_path))
    error_message = "The path \"${var.callback_path}\" is not a path that starts with a slash, without a query or a fragment, such as /auth/callback."
  }
}

variable "groups" {
  description = <<-EOT
    The groups of the user pool, which are the roles of a person, by name, each with what it allows, such as `{ staff = "The people who run the rooms." }`.
    Amazon Cognito writes the groups of a person into the claim `cognito:groups` of the ID token, and the web server reads the roles from it (`OIDC_ROLES_CLAIM`). A person gets a role when an operator adds the person to its group (`docs/guides/deploy.md`).
  EOT
  type        = map(string)
  default     = {}

  validation {
    condition     = alltrue([for name in keys(var.groups) : can(regex("^[a-z][a-z0-9]*(-[a-z0-9]+)*$", name))])
    error_message = "Name each group as the role that the code names, in lowercase letters, digits, and single hyphens, such as staff."
  }
}

variable "deletion_protection" {
  description = "Whether the user pool refuses to be deleted: `deletion_protection` of the `env.hcl` of the environment. Deleting the user pool deletes every person in it."
  type        = bool
  default     = true
}
