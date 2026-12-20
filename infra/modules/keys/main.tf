# The keys of one environment (TPL-0030), each a secret of Secrets Manager:
# the secret of the sessions of the web server, and for each caller of an API,
# web and each context that calls one, the key pair with which it signs its
# tokens. No key enters the state of Terraform: an ephemeral resource makes it
# at each run, and a write-only argument sends it to Secrets Manager once, when
# the version of the secret is created (TPL-0016 does the same for the
# passwords of the database).
#
# The generations of each key come from key_generations of env.hcl, and a key
# is replaced by changing that list (docs/guides/replace-a-key.md). A secret
# holds one generation of one key, and a generation is written once: the
# version of each secret is a constant, so a new key is a new generation, with
# secrets of its own, and never a new value in a secret that tasks read.
#
# The module only makes the secrets. It hands each consumer the variables that
# its tasks get, from the name of a variable to the ARN of its secret, and the
# units pass them to the modules web and context-service, whose execution
# roles read exactly those.

locals {
  # The secret of a session: letters and digits, so it has no comma, and 64
  # of them, where the web server needs 32 at least (shortestSecret of
  # frontend/src/lib/session/settings.ts).
  session_secret = {
    length  = 64
    special = false
  }

  # Every name that the lists of the callers know: web, and every context.
  # Each gets an entry in each output, an empty one when it has nothing.
  names = toset(concat(keys(var.calls), flatten(values(var.calls))))

  # The key pairs, keyed "<signer>/<generation>".
  pairs = merge([
    for signer, generations in var.generations.api_token : {
      for generation in distinct(generations) : "${signer}/${generation}" => {
        signer     = signer
        generation = generation
      }
    }
  ]...)

  # The name of a signer as a part of the name of a variable, as the APIs
  # read it (PublicKeyVariables of backend/internal/platform/apitoken): in
  # upper case, with each hyphen an underscore.
  variable_names = { for signer in keys(var.generations.api_token) : signer => upper(replace(signer, "-", "_")) }
}

# Sessions --------------------------------------------------------------------

resource "aws_secretsmanager_secret" "session" {
  for_each = toset(var.generations.session)

  name        = "${var.environment}/keys/session/${each.key}"
  description = "The secret of the sessions of the web server of ${var.environment}, generation ${each.key}: ${local.session_secret.length} letters and digits. The tasks of web read it as SESSION_KEY_1 or SESSION_KEY_2, by its place in key_generations.session."
}

ephemeral "random_password" "session" {
  for_each = toset(var.generations.session)

  length  = local.session_secret.length
  special = local.session_secret.special
}

resource "aws_secretsmanager_secret_version" "session" {
  for_each = toset(var.generations.session)

  secret_id                = aws_secretsmanager_secret.session[each.key].id
  secret_string_wo         = ephemeral.random_password.session[each.key].result
  secret_string_wo_version = 1
}

# Key pairs of the tokens -----------------------------------------------------

# The private key and the public key of one generation are two secrets, so
# that the execution role of an API that verifies the tokens of a signer reads
# its public key and never its private key. The price: an apply that stops
# between the two writes leaves one half without the other, and the next apply
# makes a new pair, of which it writes the missing half alone, because the
# version of the other did not change. The halves then do not match, and the
# APIs refuse every token of that signer, until the list names a new
# generation (README.md).
resource "aws_secretsmanager_secret" "private_key" {
  for_each = local.pairs

  name        = "${var.environment}/keys/api-token/${each.value.signer}/${each.value.generation}/private"
  description = "The private key with which ${each.value.signer} signs the tokens of its calls to the APIs of ${var.environment}, generation ${each.value.generation}: P-256 in PEM, PKCS #8. The tasks of ${each.value.signer} alone read it, as API_TOKEN_SIGNING_KEY."
}

resource "aws_secretsmanager_secret" "public_key" {
  for_each = local.pairs

  name        = "${var.environment}/keys/api-token/${each.value.signer}/${each.value.generation}/public"
  description = "The public key of ${var.environment}/keys/api-token/${each.value.signer}/${each.value.generation}/private: P-256 in PEM. The tasks of each API that ${each.value.signer} calls read it, as API_TOKEN_PUBLIC_KEY_1_${local.variable_names[each.value.signer]} or API_TOKEN_PUBLIC_KEY_2_${local.variable_names[each.value.signer]}. It is no secret, but it comes from an ephemeral value, which leaves Terraform through a write-only argument alone."
}

ephemeral "tls_private_key" "api_token" {
  for_each = local.pairs

  algorithm   = "ECDSA"
  ecdsa_curve = "P256"
}

resource "aws_secretsmanager_secret_version" "private_key" {
  for_each = local.pairs

  secret_id                = aws_secretsmanager_secret.private_key[each.key].id
  secret_string_wo         = ephemeral.tls_private_key.api_token[each.key].private_key_pem_pkcs8
  secret_string_wo_version = 1
}

resource "aws_secretsmanager_secret_version" "public_key" {
  for_each = local.pairs

  secret_id                = aws_secretsmanager_secret.public_key[each.key].id
  secret_string_wo         = ephemeral.tls_private_key.api_token[each.key].public_key_pem
  secret_string_wo_version = 1
}

# What each task gets -----------------------------------------------------------

locals {
  # The first generation of a list in the place 1, the second in the place 2.
  session_secrets = {
    for place, generation in var.generations.session :
    "SESSION_KEY_${place + 1}" => aws_secretsmanager_secret.session[generation].arn
  }

  # A signer signs with the generation in the place 1 alone.
  signing_secrets = {
    for name in local.names : name => {
      for signer, generations in var.generations.api_token :
      "API_TOKEN_SIGNING_KEY" => aws_secretsmanager_secret.private_key["${signer}/${generations[0]}"].arn
      if signer == name && length(generations) > 0
    }
  }

  # An API verifies the tokens of the callers whose lists name it, with the
  # public key of each generation of each caller, in its place.
  verifying_secrets = {
    for name in local.names : name => merge([
      for signer, generations in var.generations.api_token : {
        for place, generation in generations :
        "API_TOKEN_PUBLIC_KEY_${place + 1}_${local.variable_names[signer]}" => aws_secretsmanager_secret.public_key["${signer}/${generation}"].arn
      }
      if contains(lookup(var.calls, signer, []), name)
    ]...)
  }
}
