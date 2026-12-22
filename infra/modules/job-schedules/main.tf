# The schedules of the jobs of one context that run through its queue: the
# first way of TPL-0036. Amazon EventBridge Scheduler holds a schedule for
# each job, in a schedule group of the context, and at each invocation puts a
# message straight on the queue from which the consumer of the context reads
# its events, not through the event bus: the time of a job is an instruction
# to one context, and no fact for others (TPL-0013).
#
# The message is the envelope of an event that message.json.tftpl writes, and
# in which Scheduler puts the time for which the invocation was scheduled.
# Its type names the job. The consumer makes the id of its fact, and the
# other members of the envelope that the template leaves out, from the job and
# that time (backend/internal/platform/job), so its inbox drops a second
# delivery of one invocation (TPL-0031).
#
# What Scheduler cannot hand to the queue, after the retries of its policy,
# waits in a dead-letter queue of the schedules, which an alarm watches
# (infra/modules/monitoring, TPL-0035). A run that fails is a message that
# fails: SQS delivers it again, and then moves it to the dead-letter queue of
# the context, which has its alarm already.

locals {
  undelivered_name = "${var.name}-jobs-undelivered"
  # The group is named as the roles of the context are, after the environment
  # and the context. An account holds one environment, but Scheduler of AWS
  # Emulator keeps the groups of every region together, where the schedules of
  # the local system (infra/local) and those of the rehearsal of stg meet.
  group_name = "${var.environment}-${var.name}"

  # The ARNs that the role and its trust policy name, spelled out, as the
  # module event-subscription spells out those of its queues.
  arn_prefix      = "arn:${data.aws_partition.current.partition}:sqs:${data.aws_region.current.region}:${data.aws_caller_identity.current.account_id}"
  undelivered_arn = "${local.arn_prefix}:${local.undelivered_name}"
  group_arn       = "arn:${data.aws_partition.current.partition}:scheduler:${data.aws_region.current.region}:${data.aws_caller_identity.current.account_id}:schedule-group/${local.group_name}"

  # What the role of Scheduler may do: send the invocations to the queue of
  # the context, and nowhere else (TPL-0036), and keep what it cannot send in
  # the dead-letter queue of the schedules, which needs the same action on
  # that queue (EventBridge Scheduler User Guide, "Configuring a schedule's
  # dead-letter queue in EventBridge Scheduler", read on 2026-12-23). The
  # queues are encrypted with
  # keys that SQS manages, which need no statement.
  scheduler_statements = [
    {
      sid       = "SendTheInvocations"
      actions   = ["sqs:SendMessage"]
      resources = [var.queue_arn]
    },
    {
      sid       = "KeepWhatCannotBeSent"
      actions   = ["sqs:SendMessage"]
      resources = [local.undelivered_arn]
    },
  ]

  # The message of each job: the envelope that the consumer reads, with the
  # time of the invocation for Scheduler to fill in.
  messages = {
    for job in keys(var.jobs) : job => templatefile("${path.module}/message.json.tftpl", { context = var.name, job = job })
  }
}

data "aws_caller_identity" "current" {}

data "aws_region" "current" {}

data "aws_partition" "current" {}

# The schedules of the context, in a group of their own: the trust policy of
# the role names the group, and a person finds the jobs of the context there.
resource "aws_scheduler_schedule_group" "this" {
  name = local.group_name
}

# An invocation that Scheduler could not hand to the queue waits here, with
# the error as attributes of the message. Scheduler supports a standard queue
# alone here. The queue keeps a message for 14 days, the longest that SQS
# allows: an invocation holds no personal data, only the name of the job and
# its time.
resource "aws_sqs_queue" "undelivered" {
  name                      = local.undelivered_name
  message_retention_seconds = 14 * 24 * 60 * 60
  sqs_managed_sse_enabled   = true

  # No queue may make it its dead-letter queue: it holds the invocations of
  # the schedules alone.
  redrive_allow_policy = jsonencode({
    redrivePermission = "denyAll"
  })
}

# Scheduler assumes the role for the schedules of this group alone, in this
# account: the conditions keep another schedule, or another account, from
# using it (EventBridge Scheduler User Guide, "Confused deputy prevention in
# EventBridge Scheduler", read on 2026-12-23: "The ARN you specify must be a
# schedule group").
data "aws_iam_policy_document" "assume" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["scheduler.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [data.aws_caller_identity.current.account_id]
    }

    condition {
      test     = "ArnEquals"
      variable = "aws:SourceArn"
      values   = [local.group_arn]
    }
  }
}

resource "aws_iam_role" "scheduler" {
  name               = "${var.environment}-${var.name}-scheduler"
  assume_role_policy = data.aws_iam_policy_document.assume.json
}

data "aws_iam_policy_document" "scheduler" {
  dynamic "statement" {
    for_each = local.scheduler_statements
    content {
      sid       = statement.value.sid
      actions   = statement.value.actions
      resources = statement.value.resources
    }
  }
}

resource "aws_iam_role_policy" "scheduler" {
  name   = "send-the-invocations"
  role   = aws_iam_role.scheduler.id
  policy = data.aws_iam_policy_document.scheduler.json
}

# One schedule for each job, at the time of its expression, without a
# flexible window. The retry policy is set here, because the API reference
# of RetryPolicy gives the ranges and no default (TPL-0036).
resource "aws_scheduler_schedule" "this" {
  for_each = var.jobs

  name        = each.key
  group_name  = aws_scheduler_schedule_group.this.name
  description = "Starts the job ${each.key} of the context ${var.name}, through its queue (TPL-0036)."

  # A rate counts from the creation of the schedule; UTC, spelled out, is
  # the time zone of a cron expression without one.
  schedule_expression          = each.value.schedule
  schedule_expression_timezone = coalesce(each.value.time_zone, "UTC")

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = var.queue_arn
    role_arn = aws_iam_role.scheduler.arn
    input    = local.messages[each.key]

    retry_policy {
      maximum_event_age_in_seconds = var.retry_maximum_event_age_seconds
      maximum_retry_attempts       = var.retry_maximum_attempts
    }

    dead_letter_config {
      arn = aws_sqs_queue.undelivered.arn
    }
  }

  # Scheduler checks that it may assume the role when the schedule is made,
  # and it may send only once the policy is there.
  depends_on = [aws_iam_role_policy.scheduler]
}
