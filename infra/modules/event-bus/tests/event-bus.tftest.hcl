# The bus and its archive, without an AWS account: the provider is a mock, so
# `terraform test` needs no credentials and creates nothing.

mock_provider "aws" {
  override_during = plan

  mock_resource "aws_cloudwatch_event_bus" {
    defaults = {
      arn = "arn:aws:events:ap-northeast-1:123456789012:event-bus/contexts"
    }
  }
}

variables {
  name = "contexts"
}

# The archive keeps every event of the bus for the retention of the
# environment, so that a person can replay what a rule lost (TPL-0035).
run "the_archive_keeps_every_event_of_the_bus" {
  command = plan

  variables {
    archive_retention_days = 7
  }

  assert {
    condition = (
      length(aws_cloudwatch_event_archive.this) == 1
      && aws_cloudwatch_event_archive.this[0].name == "contexts"
      && aws_cloudwatch_event_archive.this[0].event_source_arn == "arn:aws:events:ap-northeast-1:123456789012:event-bus/contexts"
      && aws_cloudwatch_event_archive.this[0].retention_days == 7
    )
    error_message = "The archive contexts keeps the events of the bus contexts for the days of the input."
  }

  assert {
    condition     = aws_cloudwatch_event_archive.this[0].event_pattern == null
    error_message = "The archive has no pattern: it keeps every event of the bus."
  }

  assert {
    condition     = aws_cloudwatch_event_archive.this[0].kms_key_identifier == null
    error_message = "The archive is encrypted with a key that AWS owns, as the bus is."
  }

  assert {
    condition     = output.archive_name == "contexts"
    error_message = "The module names its archive, for a replay."
  }
}

# The local environment has no archive.
run "without_a_retention_there_is_no_archive" {
  command = plan

  assert {
    condition     = length(aws_cloudwatch_event_archive.this) == 0 && output.archive_name == null && output.archive_arn == null
    error_message = "Without a retention, the bus has no archive."
  }
}

run "a_retention_of_part_of_a_day_is_rejected" {
  command = plan

  variables {
    archive_retention_days = 0.5
  }

  expect_failures = [var.archive_retention_days]
}

run "a_retention_of_no_day_is_rejected" {
  command = plan

  variables {
    archive_retention_days = 0
  }

  expect_failures = [var.archive_retention_days]
}
