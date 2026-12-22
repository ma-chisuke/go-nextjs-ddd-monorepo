# The schedules of the jobs of a context, their retry policy, their
# dead-letter queue, and the role with which Scheduler sends, without an AWS
# account: the provider is a mock, so `terraform test` needs no credentials
# and creates nothing. The policies of the role come from documents that the
# mock does not render, so the tests read the statements in locals, and the
# arguments of the documents.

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
      arn = "arn:aws:sqs:ap-northeast-1:123456789012:cleaning-jobs-undelivered"
    }
  }

  mock_resource "aws_iam_role" {
    defaults = {
      arn = "arn:aws:iam::123456789012:role/stg-cleaning-scheduler"
    }
  }
}

variables {
  environment = "stg"
  name        = "cleaning"
  queue_arn   = "arn:aws:sqs:ap-northeast-1:123456789012:cleaning-events"
  jobs = {
    sweep-rooms = {
      schedule = "rate(5 minutes)"
    }
    count-towels = {
      schedule  = "cron(0 3 * * ? *)"
      time_zone = "Asia/Tokyo"
    }
  }
}

# Each job has a schedule in the group of the context, at the time of its
# expression, without a flexible window, whose target is the queue of the
# context, with the role of the module.
run "each_job_has_a_schedule_on_the_queue_of_the_context" {
  command = plan

  assert {
    condition     = toset(keys(aws_scheduler_schedule.this)) == toset(["sweep-rooms", "count-towels"])
    error_message = "Each job, and nothing else, has a schedule."
  }

  assert {
    condition = alltrue([
      for job, schedule in aws_scheduler_schedule.this :
      schedule.name == job && schedule.group_name == "cleaning"
      && schedule.flexible_time_window[0].mode == "OFF"
      && schedule.target[0].arn == "arn:aws:sqs:ap-northeast-1:123456789012:cleaning-events"
      && schedule.target[0].role_arn == "arn:aws:iam::123456789012:role/stg-cleaning-scheduler"
    ])
    error_message = "The schedule of each job is named after the job, in the group cleaning, at its exact time, and sends to the queue cleaning-events with the role of the module."
  }

  assert {
    condition = (
      aws_scheduler_schedule.this["sweep-rooms"].schedule_expression == "rate(5 minutes)"
      && aws_scheduler_schedule.this["sweep-rooms"].schedule_expression_timezone == "UTC"
      && aws_scheduler_schedule.this["count-towels"].schedule_expression == "cron(0 3 * * ? *)"
      && aws_scheduler_schedule.this["count-towels"].schedule_expression_timezone == "Asia/Tokyo"
    )
    error_message = "A schedule has the expression of its job, in the time zone of a cron expression, and in UTC without one."
  }

  assert {
    condition     = aws_scheduler_schedule_group.this.name == "cleaning" && aws_iam_role.scheduler.name == "stg-cleaning-scheduler"
    error_message = "The group has the name of the context, and the role the names of the environment and of the context."
  }
}

# The message of each job is the envelope that the consumer reads: its type
# names the context and the job, and Scheduler fills in the time for which
# the invocation was scheduled. The consumer makes the rest
# (backend/internal/platform/job).
run "the_message_names_the_job_and_its_time" {
  command = plan

  assert {
    condition = jsondecode(aws_scheduler_schedule.this["sweep-rooms"].target[0].input) == {
      specversion     = "1.0"
      source          = "/contexts/cleaning"
      type            = "cleaning.job.sweep-rooms"
      subject         = "sweep-rooms"
      time            = "<aws.scheduler.scheduled-time>"
      datacontenttype = "application/json"
      data            = {}
    }
    error_message = "The message of sweep-rooms is the envelope of the type cleaning.job.sweep-rooms, with the time of the invocation, and nothing that the consumer derives."
  }
}

# Every schedule sets its retry policy itself, and names the dead-letter
# queue of the schedules (TPL-0036).
run "every_schedule_sets_its_retry_policy_and_its_dead_letter_queue" {
  command = plan

  assert {
    condition = alltrue([
      for schedule in values(aws_scheduler_schedule.this) :
      schedule.target[0].retry_policy[0].maximum_event_age_in_seconds == 3600
      && schedule.target[0].retry_policy[0].maximum_retry_attempts == 185
      && schedule.target[0].dead_letter_config[0].arn == aws_sqs_queue.undelivered.arn
    ])
    error_message = "Every schedule tries again for an hour, 185 times at most, and then keeps the invocation in cleaning-jobs-undelivered."
  }

  assert {
    condition = (
      aws_sqs_queue.undelivered.name == "cleaning-jobs-undelivered"
      && aws_sqs_queue.undelivered.sqs_managed_sse_enabled
      && aws_sqs_queue.undelivered.fifo_queue != true
      && aws_sqs_queue.undelivered.message_retention_seconds == 1209600
      && jsondecode(aws_sqs_queue.undelivered.redrive_allow_policy) == { redrivePermission = "denyAll" }
    )
    error_message = "The dead-letter queue of the schedules is a standard queue, encrypted by SQS, that keeps a message for 14 days, and that no queue may use as its dead-letter queue."
  }
}

run "the_retry_policy_follows_the_inputs" {
  command = plan

  variables {
    retry_maximum_event_age_seconds = 600
    retry_maximum_attempts          = 3
  }

  assert {
    condition = alltrue([
      for schedule in values(aws_scheduler_schedule.this) :
      schedule.target[0].retry_policy[0].maximum_event_age_in_seconds == 600
      && schedule.target[0].retry_policy[0].maximum_retry_attempts == 3
    ])
    error_message = "The retry policy of every schedule is that of the inputs."
  }
}

# The role of Scheduler may send to the queue of the context, and to the
# dead-letter queue of the schedules, and to nothing else (TPL-0036).
run "the_role_sends_to_the_queue_of_the_context_alone" {
  command = plan

  assert {
    condition = local.scheduler_statements == [
      {
        sid       = "SendTheInvocations"
        actions   = ["sqs:SendMessage"]
        resources = ["arn:aws:sqs:ap-northeast-1:123456789012:cleaning-events"]
      },
      {
        sid       = "KeepWhatCannotBeSent"
        actions   = ["sqs:SendMessage"]
        resources = ["arn:aws:sqs:ap-northeast-1:123456789012:cleaning-jobs-undelivered"]
      },
    ]
    error_message = "The role may call sqs:SendMessage on the queue of the context, and on the dead-letter queue of the schedules, and nothing else."
  }

  assert {
    condition = (
      length(data.aws_iam_policy_document.scheduler.statement) == 2
      && aws_iam_role_policy.scheduler.role == aws_iam_role.scheduler.id
    )
    error_message = "The policy of the role holds those two statements."
  }
}

# Scheduler assumes the role for the schedules of the group of the context
# alone, in its account.
run "scheduler_assumes_the_role_for_the_group_of_the_context" {
  command = plan

  assert {
    condition = (
      length(data.aws_iam_policy_document.assume.statement) == 1
      && data.aws_iam_policy_document.assume.statement[0].actions == toset(["sts:AssumeRole"])
      && one(data.aws_iam_policy_document.assume.statement[0].principals).identifiers == toset(["scheduler.amazonaws.com"])
    )
    error_message = "Scheduler alone may assume the role."
  }

  assert {
    condition = {
      for c in data.aws_iam_policy_document.assume.statement[0].condition : c.variable => "${c.test} ${join(" ", c.values)}"
      } == {
      "aws:SourceAccount" = "StringEquals 123456789012"
      "aws:SourceArn"     = "ArnEquals arn:aws:scheduler:ap-northeast-1:123456789012:schedule-group/cleaning"
    }
    error_message = "Scheduler assumes the role for the schedule group cleaning of the account alone."
  }
}

run "a_schedule_of_another_form_is_rejected" {
  command = plan

  variables {
    jobs = {
      sweep-rooms = {
        schedule = "every 5 minutes"
      }
    }
  }

  expect_failures = [var.jobs]
}

run "a_time_zone_for_a_rate_is_rejected" {
  command = plan

  variables {
    jobs = {
      sweep-rooms = {
        schedule  = "rate(5 minutes)"
        time_zone = "Asia/Tokyo"
      }
    }
  }

  expect_failures = [var.jobs]
}

run "a_name_of_another_form_is_rejected" {
  command = plan

  variables {
    jobs = {
      Sweep_Rooms = {
        schedule = "rate(5 minutes)"
      }
    }
  }

  expect_failures = [var.jobs]
}
