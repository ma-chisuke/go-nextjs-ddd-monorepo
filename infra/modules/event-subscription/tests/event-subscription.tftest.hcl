# How long the queues keep a message, without an AWS account: the provider is
# a mock, so `terraform test` needs no credentials and creates nothing.

mock_provider "aws" {
  override_during = plan

  mock_data "aws_iam_policy_document" {
    defaults = {
      json = "{}"
    }
  }

  mock_resource "aws_sqs_queue" {
    defaults = {
      arn = "arn:aws:sqs:ap-northeast-1:123456789012:cleaning-events"
    }
  }
}

variables {
  name           = "cleaning"
  event_bus_name = "contexts"
  sources        = ["/contexts/facility"]
  event_types    = ["facility.RoomCleaned.v1"]
}

run "both_queues_keep_a_message_for_the_retention" {
  command = plan

  variables {
    retention_days = 3
  }

  assert {
    condition = (
      aws_sqs_queue.this.message_retention_seconds == 259200
      && aws_sqs_queue.dead_letter.message_retention_seconds == 259200
    )
    error_message = "Three days are 259200 seconds, in the queue and in its dead-letter queue."
  }
}

run "the_queues_keep_a_message_for_14_days_at_most" {
  command = plan

  variables {
    retention_days = 400
  }

  assert {
    condition = (
      aws_sqs_queue.this.message_retention_seconds == 1209600
      && aws_sqs_queue.dead_letter.message_retention_seconds == 1209600
    )
    error_message = "SQS keeps a message for 14 days at most, also for a context that keeps the data for longer."
  }
}

# A context without personal data declares no retention, and its generated
# subscription holds null.
run "no_retention_is_14_days" {
  command = plan

  variables {
    retention_days = null
  }

  assert {
    condition = (
      aws_sqs_queue.this.message_retention_seconds == 1209600
      && aws_sqs_queue.dead_letter.message_retention_seconds == 1209600
    )
    error_message = "Without a retention, the queues keep a message for 14 days."
  }
}

run "a_retention_of_no_day_is_rejected" {
  command = plan

  variables {
    retention_days = 0
  }

  expect_failures = [var.retention_days]
}

run "a_part_of_a_day_is_rejected" {
  command = plan

  variables {
    retention_days = 1.5
  }

  expect_failures = [var.retention_days]
}
