# The subscription of one consuming context to events on the bus (TPL-0013):
# its queue, with a dead-letter queue, and the rule that selects the events
# into the queue, whose target keeps what it cannot deliver in a second
# dead-letter queue (TPL-0035). Everything here belongs to the consumer, so
# adding a consumer changes nothing in the publisher.
#
# The two dead-letter queues hold different events, and their names say
# which:
# - <name>-events-dlq holds the events that the consumer received and gave
#   up on, after max_receive_count receives. SQS moves them there.
# - <name>-events-undelivered holds the events that never reached the queue:
#   the bus could not deliver them to the target of the rule. EventBridge
#   sends them there.

locals {
  queue_name       = "${var.name}-events"
  undelivered_name = "${local.queue_name}-undelivered"

  # SQS counts the retention of a message from when it was first sent, also
  # after the message moved to the dead-letter queue. So the queues take the
  # same number, and no message outlives it. Only a message that a person
  # moves back from a dead-letter queue starts anew, and so does one that
  # EventBridge sends to the queue of the undelivered events, which it sends
  # anew.
  retention_seconds = min(var.retention_days, 14) * 24 * 60 * 60

  # The ARNs of the queues, spelled out: the queue and its dead-letter queue
  # name each other, and the policy of a queue names the queue. As arguments
  # of the queues themselves, these cost no extra resource: the provider waits
  # about half a minute after every change to a queue, and a separate policy
  # resource would wait once more.
  arn_prefix      = "arn:${data.aws_partition.current.partition}:sqs:${data.aws_region.current.region}:${data.aws_caller_identity.current.account_id}"
  queue_arn       = "${local.arn_prefix}:${local.queue_name}"
  undelivered_arn = "${local.arn_prefix}:${local.undelivered_name}"
}

data "aws_caller_identity" "current" {}

data "aws_region" "current" {}

data "aws_partition" "current" {}

# A message that the consumer could not handle max_receive_count times waits
# here, so that it does not hold up the rest and is not lost.
resource "aws_sqs_queue" "dead_letter" {
  name                      = "${local.queue_name}-dlq"
  message_retention_seconds = local.retention_seconds
  sqs_managed_sse_enabled   = true

  # Only the queue of this subscription may use it as its dead-letter queue.
  redrive_allow_policy = jsonencode({
    redrivePermission = "byQueue"
    sourceQueueArns   = [local.queue_arn]
  })
}

resource "aws_sqs_queue" "this" {
  name                       = local.queue_name
  message_retention_seconds  = local.retention_seconds
  visibility_timeout_seconds = var.visibility_timeout_seconds
  sqs_managed_sse_enabled    = true

  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.dead_letter.arn
    maxReceiveCount     = var.max_receive_count
  })

  policy = data.aws_iam_policy_document.deliver.json
}

# EventBridge may send to the queue, and only for the rule of this
# subscription. Without this statement EventBridge drops the events, in AWS
# and in AWS Emulator alike.
data "aws_iam_policy_document" "deliver" {
  statement {
    sid       = "DeliverFromTheRule"
    actions   = ["sqs:SendMessage"]
    resources = [local.queue_arn]

    principals {
      type        = "Service"
      identifiers = ["events.amazonaws.com"]
    }

    condition {
      test     = "ArnEquals"
      variable = "aws:SourceArn"
      values   = [aws_cloudwatch_event_rule.this.arn]
    }
  }
}

# An event that the bus could not deliver to the queue waits here: after the
# retries of the target, or at once for an error that no retry cures, such as
# a policy of the queue that refuses the rule, or a queue that is gone
# (EventBridge, "Using dead-letter queues to process undelivered events",
# read on 2026-12-21). EventBridge adds the rule, the target, the error code,
# and its message as attributes of the message. It is encrypted as the other
# queues are, and EventBridge supports a standard queue alone here.
resource "aws_sqs_queue" "undelivered" {
  name                      = local.undelivered_name
  message_retention_seconds = local.retention_seconds
  sqs_managed_sse_enabled   = true

  # No queue may make it its dead-letter queue: it holds the events of the
  # rule alone.
  redrive_allow_policy = jsonencode({
    redrivePermission = "denyAll"
  })

  policy = data.aws_iam_policy_document.undelivered.json
}

# EventBridge may send to the queue of the undelivered events for the rule of
# this subscription, and for nothing else. Without this statement an event
# that the bus cannot deliver is lost after all.
data "aws_iam_policy_document" "undelivered" {
  statement {
    sid       = "KeepWhatTheRuleCannotDeliver"
    actions   = ["sqs:SendMessage"]
    resources = [local.undelivered_arn]

    principals {
      type        = "Service"
      identifiers = ["events.amazonaws.com"]
    }

    condition {
      test     = "ArnEquals"
      variable = "aws:SourceArn"
      values   = [aws_cloudwatch_event_rule.this.arn]
    }
  }
}

# On the bus, the `source` and the `detail-type` of an entry are the `source`
# and the `type` of the CloudEvents envelope (backend/internal/platform/awsevents).
resource "aws_cloudwatch_event_rule" "this" {
  name           = local.queue_name
  description    = "The events that the context ${var.name} consumes."
  event_bus_name = var.event_bus_name

  event_pattern = jsonencode({
    source      = var.sources
    detail-type = var.event_types
  })
}

# The queue receives the `detail` alone, which is the envelope as the
# publisher wrote it, without the wrapping of EventBridge. A delivery that
# fails is tried again for as long as the retry policy allows, and then kept
# in the queue of the undelivered events.
resource "aws_cloudwatch_event_target" "queue" {
  rule           = aws_cloudwatch_event_rule.this.name
  event_bus_name = var.event_bus_name
  target_id      = "queue"
  arn            = aws_sqs_queue.this.arn
  input_path     = "$.detail"

  retry_policy {
    maximum_event_age_in_seconds = var.retry_maximum_event_age_seconds
    maximum_retry_attempts       = var.retry_maximum_attempts
  }

  dead_letter_config {
    arn = aws_sqs_queue.undelivered.arn
  }
}
