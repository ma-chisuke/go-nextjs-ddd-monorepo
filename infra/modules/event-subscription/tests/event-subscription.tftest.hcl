# How long the queues keep a message, and what the target of the rule does
# with an event that it cannot deliver, without an AWS account: the provider
# is a mock, so `terraform test` needs no credentials and creates nothing.

mock_provider "aws" {
  override_during = plan

  mock_data "aws_caller_identity" {
    defaults = {
      account_id = "123456789012"
    }
  }

  mock_data "aws_region" {
    defaults = {
      region = "ap-northeast-1"
    }
  }

  mock_data "aws_partition" {
    defaults = {
      partition = "aws"
    }
  }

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

  mock_resource "aws_cloudwatch_event_rule" {
    defaults = {
      arn = "arn:aws:events:ap-northeast-1:123456789012:rule/contexts/cleaning-events"
    }
  }
}

# The queue of the undelivered events, which AWS would name during the apply.
override_resource {
  target          = aws_sqs_queue.undelivered
  override_during = plan
  values = {
    arn = "arn:aws:sqs:ap-northeast-1:123456789012:cleaning-events-undelivered"
  }
}

variables {
  name           = "cleaning"
  event_bus_name = "contexts"
  sources        = ["/contexts/facility"]
  event_types    = ["facility.RoomCleaned.v1"]
}

run "every_queue_keeps_a_message_for_the_retention" {
  command = plan

  variables {
    retention_days = 3
  }

  assert {
    condition = (
      aws_sqs_queue.this.message_retention_seconds == 259200
      && aws_sqs_queue.dead_letter.message_retention_seconds == 259200
      && aws_sqs_queue.undelivered.message_retention_seconds == 259200
    )
    error_message = "Three days are 259200 seconds, in the queue and in both dead-letter queues: each holds the personal data of the events."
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
      && aws_sqs_queue.undelivered.message_retention_seconds == 1209600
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

# An event that the bus cannot deliver to the queue goes to a dead-letter
# queue of the target, apart from the one where SQS moves what the consumer
# gave up on, and encrypted as they are (TPL-0035).
run "the_target_keeps_what_it_cannot_deliver" {
  command = plan

  assert {
    condition = (
      aws_cloudwatch_event_target.queue.dead_letter_config[0].arn == aws_sqs_queue.undelivered.arn
      && aws_sqs_queue.undelivered.name == "cleaning-events-undelivered"
      && aws_sqs_queue.dead_letter.name == "cleaning-events-dlq"
    )
    error_message = "The target of the rule has the dead-letter queue cleaning-events-undelivered, beside cleaning-events-dlq of the consumer."
  }

  assert {
    condition = (
      aws_sqs_queue.undelivered.sqs_managed_sse_enabled
      && aws_sqs_queue.undelivered.fifo_queue != true
      && jsondecode(aws_sqs_queue.undelivered.redrive_allow_policy) == { redrivePermission = "denyAll" }
    )
    error_message = "The queue of the undelivered events is a standard queue, encrypted by SQS, and no queue may use it as its dead-letter queue."
  }

  assert {
    condition     = aws_cloudwatch_event_target.queue.input_path == "$.detail" && aws_cloudwatch_event_target.queue.arn == aws_sqs_queue.this.arn
    error_message = "The target delivers the envelope alone to the queue of the consumer."
  }
}

# EventBridge may send to the queue of the undelivered events for the rule of
# the subscription, and for nothing else: without the statement the event is
# lost after all.
run "the_rule_alone_may_send_to_the_undelivered_events" {
  command = plan

  assert {
    condition = [
      for statement in data.aws_iam_policy_document.undelivered.statement : {
        actions    = statement.actions
        resources  = statement.resources
        principals = toset([for principal in statement.principals : "${principal.type} ${join(",", sort(principal.identifiers))}"])
        conditions = toset([for condition in statement.condition : "${condition.test} ${condition.variable} ${join(",", condition.values)}"])
      }
      ] == [{
        actions    = toset(["sqs:SendMessage"])
        resources  = toset(["arn:aws:sqs:ap-northeast-1:123456789012:cleaning-events-undelivered"])
        principals = toset(["Service events.amazonaws.com"])
        conditions = toset(["ArnEquals aws:SourceArn arn:aws:events:ap-northeast-1:123456789012:rule/contexts/cleaning-events"])
    }]
    error_message = "The policy of cleaning-events-undelivered lets EventBridge send to it for the rule cleaning-events alone."
  }
}

# By default the target tries again for a day, 185 times at most: what
# EventBridge does for a target without a policy, spelled out.
run "the_target_tries_again_for_a_day" {
  command = plan

  assert {
    condition = (
      aws_cloudwatch_event_target.queue.retry_policy[0].maximum_event_age_in_seconds == 86400
      && aws_cloudwatch_event_target.queue.retry_policy[0].maximum_retry_attempts == 185
    )
    error_message = "The target of the rule has a retry policy of a day and 185 tries."
  }
}

run "the_retry_policy_follows_the_inputs" {
  command = plan

  variables {
    retry_maximum_event_age_seconds = 3600
    retry_maximum_attempts          = 10
  }

  assert {
    condition = (
      aws_cloudwatch_event_target.queue.retry_policy[0].maximum_event_age_in_seconds == 3600
      && aws_cloudwatch_event_target.queue.retry_policy[0].maximum_retry_attempts == 10
    )
    error_message = "The retry policy of the target takes the inputs."
  }
}

run "a_retry_shorter_than_a_minute_is_rejected" {
  command = plan

  variables {
    retry_maximum_event_age_seconds = 59
  }

  expect_failures = [var.retry_maximum_event_age_seconds]
}

run "more_than_185_retries_are_rejected" {
  command = plan

  variables {
    retry_maximum_attempts = 186
  }

  expect_failures = [var.retry_maximum_attempts]
}
