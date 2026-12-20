# What the module plans and applies, without an AWS account: the AWS provider
# is a mock, so `terraform test` needs no credentials and creates nothing. The
# runs with `command = apply` apply to the mock, which makes up an ARN of its
# own for each secret, so that an assertion can tell the secrets apart. The
# keys come from the real providers random and tls, which run on this
# machine; they go to the mock through write-only arguments, which no test
# can read.

mock_provider "aws" {}

# The samples: web calls both APIs, Reservation calls Facility, and
# Notification calls none.
variables {
  environment = "test"
  generations = {
    session = ["1"]
    api_token = {
      web         = ["1"]
      reservation = ["1"]
    }
  }
  calls = {
    web          = ["facility", "reservation"]
    reservation  = ["facility"]
    facility     = []
    notification = []
  }
}

run "each_generation_of_each_key_is_a_secret_of_its_own" {
  command = apply

  assert {
    condition     = [for secret in aws_secretsmanager_secret.session : secret.name] == ["test/keys/session/1"]
    error_message = "The secret of the sessions of each generation is <environment>/keys/session/<generation>."
  }

  assert {
    condition = (
      toset([for secret in aws_secretsmanager_secret.private_key : secret.name]) == toset(["test/keys/api-token/reservation/1/private", "test/keys/api-token/web/1/private"])
      && toset([for secret in aws_secretsmanager_secret.public_key : secret.name]) == toset(["test/keys/api-token/reservation/1/public", "test/keys/api-token/web/1/public"])
    )
    error_message = "Each signer gets, for each generation, its private key in <environment>/keys/api-token/<signer>/<generation>/private and its public key in .../public: two secrets, and no signer that calls no API gets one."
  }

  # The provider stores an empty secret_string when the value went through
  # the write-only argument.
  assert {
    condition = alltrue([
      for version in concat(values(aws_secretsmanager_secret_version.session), values(aws_secretsmanager_secret_version.private_key), values(aws_secretsmanager_secret_version.public_key)) :
      version.secret_string_wo_version == 1 && (version.secret_string == null || version.secret_string == "")
    ])
    error_message = "Each key goes to Secrets Manager through the write-only argument, once, at the version 1, and never into the state."
  }

  assert {
    condition     = local.session_secret.length >= 32 && local.session_secret.special == false
    error_message = "The secret of a session has 32 characters at least, and letters and digits alone, so no comma (frontend/src/lib/session/settings.ts)."
  }
}

run "each_task_gets_the_keys_of_its_place" {
  command = apply

  assert {
    condition     = output.session_secrets == { SESSION_KEY_1 = aws_secretsmanager_secret.session["1"].arn }
    error_message = "With one generation, web gets the secret of the sessions as SESSION_KEY_1, and no SESSION_KEY_2."
  }

  assert {
    condition = (
      output.signing_secrets["web"] == { API_TOKEN_SIGNING_KEY = aws_secretsmanager_secret.private_key["web/1"].arn }
      && output.signing_secrets["reservation"] == { API_TOKEN_SIGNING_KEY = aws_secretsmanager_secret.private_key["reservation/1"].arn }
    )
    error_message = "Each signer gets its own private key, as API_TOKEN_SIGNING_KEY."
  }

  assert {
    condition     = output.signing_secrets["facility"] == {} && output.signing_secrets["notification"] == {}
    error_message = "A context that calls no API gets no private key."
  }

  assert {
    condition = output.verifying_secrets["facility"] == {
      API_TOKEN_PUBLIC_KEY_1_WEB         = aws_secretsmanager_secret.public_key["web/1"].arn
      API_TOKEN_PUBLIC_KEY_1_RESERVATION = aws_secretsmanager_secret.public_key["reservation/1"].arn
    }
    error_message = "Facility, which both callers name, gets the public key of each, in the place 1."
  }

  assert {
    condition     = output.verifying_secrets["reservation"] == { API_TOKEN_PUBLIC_KEY_1_WEB = aws_secretsmanager_secret.public_key["web/1"].arn }
    error_message = "Reservation gets the public key of web, its one caller, and none of a context that does not call it, itself included."
  }

  assert {
    condition     = output.verifying_secrets["web"] == {} && output.verifying_secrets["notification"] == {}
    error_message = "What no caller names, web and a context without an API, gets no public key."
  }
}

# No task may read the private key of another signer: each map of
# signing_secrets holds the private key of its own signer alone, and no other
# output holds a private key. The modules web and context-service let an
# execution role read exactly the secrets of its tasks.
run "no_task_gets_the_private_key_of_another_signer" {
  command = apply

  assert {
    condition = alltrue([
      for name, secrets in output.signing_secrets : alltrue([
        for arn in values(secrets) :
        contains([for key, secret in aws_secretsmanager_secret.private_key : secret.arn if startswith(key, "${name}/")], arn)
      ])
    ])
    error_message = "The signing secrets of a name hold its own private key alone."
  }

  assert {
    condition = alltrue([
      for secrets in concat(values(output.verifying_secrets), [output.session_secrets]) :
      length(setintersection(values(secrets), [for secret in aws_secretsmanager_secret.private_key : secret.arn])) == 0
    ])
    error_message = "Neither the public keys of an API nor the secrets of the sessions hold a private key."
  }
}

# The three changes of a replacement (docs/guides/replace-a-key.md), one
# after the other on the same state: a secret stays where it is, and its
# place alone moves.
run "a_new_generation_joins_in_the_place_2" {
  command = apply

  variables {
    generations = {
      session = ["1", "2"]
      api_token = {
        web         = ["1", "2"]
        reservation = ["1"]
      }
    }
  }

  assert {
    condition = output.session_secrets == {
      SESSION_KEY_1 = aws_secretsmanager_secret.session["1"].arn
      SESSION_KEY_2 = aws_secretsmanager_secret.session["2"].arn
    }
    error_message = "The first generation stays in the place 1, and seals; the new one joins in the place 2, and opens alone."
  }

  assert {
    condition     = output.session_secrets["SESSION_KEY_1"] == run.each_task_gets_the_keys_of_its_place.session_secrets["SESSION_KEY_1"]
    error_message = "A new generation leaves the secret of the first as it is."
  }

  assert {
    condition     = output.signing_secrets["web"] == { API_TOKEN_SIGNING_KEY = aws_secretsmanager_secret.private_key["web/1"].arn }
    error_message = "The signer still signs with the generation in the place 1."
  }

  assert {
    condition = output.verifying_secrets["facility"] == {
      API_TOKEN_PUBLIC_KEY_1_WEB         = aws_secretsmanager_secret.public_key["web/1"].arn
      API_TOKEN_PUBLIC_KEY_2_WEB         = aws_secretsmanager_secret.public_key["web/2"].arn
      API_TOKEN_PUBLIC_KEY_1_RESERVATION = aws_secretsmanager_secret.public_key["reservation/1"].arn
    }
    error_message = "An API gets the public keys of both generations of a caller, each in its place, and those of its other callers as they were."
  }

  assert {
    condition = output.verifying_secrets["reservation"] == {
      API_TOKEN_PUBLIC_KEY_1_WEB = aws_secretsmanager_secret.public_key["web/1"].arn
      API_TOKEN_PUBLIC_KEY_2_WEB = aws_secretsmanager_secret.public_key["web/2"].arn
    }
    error_message = "Every API that the signer calls gets both of its public keys."
  }
}

run "the_two_generations_change_places" {
  command = apply

  variables {
    generations = {
      session = ["2", "1"]
      api_token = {
        web         = ["2", "1"]
        reservation = ["1"]
      }
    }
  }

  assert {
    condition = output.session_secrets == {
      SESSION_KEY_1 = run.a_new_generation_joins_in_the_place_2.session_secrets["SESSION_KEY_2"]
      SESSION_KEY_2 = run.a_new_generation_joins_in_the_place_2.session_secrets["SESSION_KEY_1"]
    }
    error_message = "The two secrets change places, and neither changes."
  }

  assert {
    condition     = output.signing_secrets["web"] == { API_TOKEN_SIGNING_KEY = aws_secretsmanager_secret.private_key["web/2"].arn }
    error_message = "The signer signs with the new generation, now in the place 1."
  }

  assert {
    condition = (
      output.verifying_secrets["facility"]["API_TOKEN_PUBLIC_KEY_1_WEB"] == run.a_new_generation_joins_in_the_place_2.verifying_secrets["facility"]["API_TOKEN_PUBLIC_KEY_2_WEB"]
      && output.verifying_secrets["facility"]["API_TOKEN_PUBLIC_KEY_2_WEB"] == run.a_new_generation_joins_in_the_place_2.verifying_secrets["facility"]["API_TOKEN_PUBLIC_KEY_1_WEB"]
    )
    error_message = "The APIs still verify with both public keys, which change places."
  }
}

run "the_old_generation_goes" {
  command = apply

  variables {
    generations = {
      session = ["2"]
      api_token = {
        web         = ["2"]
        reservation = ["1"]
      }
    }
  }

  assert {
    condition     = keys(aws_secretsmanager_secret.session) == ["2"] && output.session_secrets == { SESSION_KEY_1 = run.the_two_generations_change_places.session_secrets["SESSION_KEY_1"] }
    error_message = "The secret of the old generation goes, and the new one stays in the place 1."
  }

  assert {
    condition = (
      toset(keys(aws_secretsmanager_secret.private_key)) == toset(["reservation/1", "web/2"])
      && output.verifying_secrets["reservation"] == { API_TOKEN_PUBLIC_KEY_1_WEB = run.the_two_generations_change_places.verifying_secrets["reservation"]["API_TOKEN_PUBLIC_KEY_1_WEB"] }
    )
    error_message = "Both halves of the old pair go, and the APIs verify with the new public key alone."
  }
}

run "three_generations_are_refused" {
  command = plan

  variables {
    generations = {
      session = ["1", "2", "3"]
      api_token = {
        web         = ["1"]
        reservation = ["1"]
      }
    }
  }

  expect_failures = [var.generations]
}

run "three_generations_of_a_signer_are_refused" {
  command = plan

  variables {
    generations = {
      session = ["1"]
      api_token = {
        web         = ["1", "2", "3"]
        reservation = ["1"]
      }
    }
  }

  expect_failures = [var.generations]
}

run "no_generation_is_refused" {
  command = plan

  variables {
    generations = {
      session = []
      api_token = {
        web         = ["1"]
        reservation = ["1"]
      }
    }
  }

  expect_failures = [var.generations]
}

run "no_generation_of_a_signer_is_refused" {
  command = plan

  variables {
    generations = {
      session = ["1"]
      api_token = {
        web         = []
        reservation = ["1"]
      }
    }
  }

  expect_failures = [var.generations]
}

run "a_generation_twice_is_refused" {
  command = plan

  variables {
    generations = {
      session = ["1"]
      api_token = {
        web         = ["2", "2"]
        reservation = ["1"]
      }
    }
  }

  expect_failures = [var.generations]
}

run "a_generation_that_cannot_end_the_name_of_a_secret_is_refused" {
  command = plan

  variables {
    generations = {
      session = ["1/2"]
      api_token = {
        web         = ["1"]
        reservation = ["1"]
      }
    }
  }

  expect_failures = [var.generations]
}

run "a_signer_that_calls_no_api_is_refused" {
  command = plan

  variables {
    generations = {
      session = ["1"]
      api_token = {
        web          = ["1"]
        reservation  = ["1"]
        notification = ["1"]
      }
    }
  }

  expect_failures = [var.generations]
}

run "a_caller_without_generations_is_refused" {
  command = plan

  variables {
    generations = {
      session = ["1"]
      api_token = {
        web = ["1"]
      }
    }
  }

  expect_failures = [var.generations]
}

# A repository without a context: web calls no API, so no key pair, and the
# secret of the sessions alone.
run "no_caller_yet" {
  command = apply

  variables {
    generations = {
      session   = ["1"]
      api_token = {}
    }
    calls = {
      web = []
    }
  }

  assert {
    condition     = length(aws_secretsmanager_secret.private_key) == 0 && length(aws_secretsmanager_secret.public_key) == 0
    error_message = "Without a caller of an API, there is no key pair."
  }

  assert {
    condition     = output.signing_secrets == { web = {} } && output.verifying_secrets == { web = {} } && keys(output.session_secrets) == ["SESSION_KEY_1"]
    error_message = "Without a caller of an API, web gets the secret of the sessions alone."
  }
}
