# The schedules of the jobs of one context (TPL-0036). Amazon EventBridge
# Scheduler holds a schedule for each job, in a schedule group of the
# context, with one role and one dead-letter queue for all of them.
#
# A job of the way queue, the first way, puts a message straight on the queue
# from which the consumer of the context reads its events, not through the
# event bus: the time of a job is an instruction to one context, and no fact
# for others (TPL-0013). The message is the envelope of an event that
# message.json.tftpl writes, and in which Scheduler puts the time for which
# the invocation was scheduled. Its type names the job. The consumer makes
# the id of its fact, and the other members of the envelope that the
# template leaves out, from the job and that time
# (backend/internal/platform/job), so its inbox drops a second delivery of
# one invocation (TPL-0031). A run that fails is a message that fails: SQS
# delivers it again, and then moves it to the dead-letter queue of the
# context, which has its alarm already.
#
# A job of the way task, the second way, starts a task of ECS of its own, on
# Fargate, from the task definition of the job, whose command is the mode job
# of the command of the context (infra/modules/context-service). The module
# gives such a schedule no input: EcsParameters of the API of Scheduler has
# no member for the command or the environment of a container (read on
# 2026-12-23), and the documentation does not say what the Input of a target
# does for ECS. So the task learns no time for which it was scheduled.
# Scheduler tries again only the call of RunTask; a task that started and
# then failed is a matter for the rule of the failed jobs
# (infra/modules/monitoring, TPL-0035).
#
# What Scheduler cannot hand over, after the retries of its policy, waits in
# a dead-letter queue of the schedules, which an alarm watches
# (infra/modules/monitoring, TPL-0035).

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

  queue_jobs = { for name, job in var.jobs : name => job if job.way == "queue" }
  task_jobs  = { for name, job in var.jobs : name => job if job.way == "task" }

  # The name of the cluster, the last part of its ARN, which the ARN of a
  # task names (Service Authorization Reference, Amazon ECS: "task/
  # ${ClusterName}/${TaskId}", read on 2026-12-23).
  cluster_name = var.tasks == null ? null : reverse(split("/", var.tasks.cluster_arn))[0]
  ecs_prefix   = "arn:${data.aws_partition.current.partition}:ecs:${data.aws_region.current.region}:${data.aws_caller_identity.current.account_id}"

  # What the role of Scheduler may do, and nothing else (TPL-0036):
  # - send the invocations of the jobs of the way queue to the queue of the
  #   context;
  # - start a task of the task definition of each job of the way task, every
  #   revision of its family and no other family, on the cluster of the
  #   environment alone (ecs:cluster), and tag it as it starts, since a task
  #   gets the tags of its task definition and those that ECS manages
  #   (ecs:CreateAction). RunTask authorizes the ARN of the task definition
  #   with its revision, and a policy names "every revision" as
  #   task-definition/<family>:* (Amazon ECS API Reference, RunTask, read on
  #   2026-12-23: "To specify all revisions, use the wildcard (*) in the
  #   ARN"). "To allow tagging on creation, create or modify a policy to
  #   include both the permissions to use the action that creates the
  #   resource, such as ecs:CreateCluster or ecs:RunTask and the
  #   ecs:TagResource action" (Amazon ECS Developer Guide, "Grant permission
  #   to tag resources on creation", read on 2026-12-23); whether tags that
  #   are propagated count as tags of the request, it does not say;
  # - pass the execution role and the role of the tasks of the context to ECS
  #   alone (iam:PassedToService): "If your scheduled tasks require the use
  #   of the task execution role, a task role, or a task role override, then
  #   you must add iam:PassRole permissions for each task execution role,
  #   task role, or task role override" (Amazon ECS Developer Guide, "Amazon
  #   ECS EventBridge IAM Role", read on 2026-12-23). That page is about the
  #   role of a rule of EventBridge; the pages of Scheduler that were read
  #   give no statement for RunTask, so the module infers that the role of
  #   Scheduler needs the same, and the first apply of stg shows it;
  # - keep what it cannot hand over in the dead-letter queue of the
  #   schedules, which needs sqs:SendMessage on that queue (EventBridge
  #   Scheduler User Guide, "Configuring a schedule's dead-letter queue in
  #   EventBridge Scheduler", read on 2026-12-23).
  # The queues are encrypted with keys that SQS manages, which need no
  # statement.
  scheduler_statements = concat(
    length(local.queue_jobs) == 0 ? [] : [{
      sid        = "SendTheInvocations"
      actions    = ["sqs:SendMessage"]
      resources  = [var.queue_arn]
      conditions = []
    }],
    length(local.task_jobs) == 0 ? [] : [
      {
        sid       = "StartTheTasksOfTheJobs"
        actions   = ["ecs:RunTask"]
        resources = [for name in sort(keys(local.task_jobs)) : "${local.ecs_prefix}:task-definition/${var.tasks.task_definitions[name].family}:*"]
        conditions = [{
          test     = "ArnEquals"
          variable = "ecs:cluster"
          values   = [var.tasks.cluster_arn]
        }]
      },
      {
        sid       = "TagTheTasksAsTheyStart"
        actions   = ["ecs:TagResource"]
        resources = ["${local.ecs_prefix}:task/${local.cluster_name}/*"]
        conditions = [{
          test     = "StringEquals"
          variable = "ecs:CreateAction"
          values   = ["RunTask"]
        }]
      },
      {
        sid       = "PassTheRolesOfTheTasks"
        actions   = ["iam:PassRole"]
        resources = [for arn in sort(var.tasks.role_arns) : arn]
        conditions = [{
          test     = "StringEquals"
          variable = "iam:PassedToService"
          values   = ["ecs-tasks.amazonaws.com"]
        }]
      },
    ],
    [{
      sid        = "KeepWhatCannotBeSent"
      actions    = ["sqs:SendMessage"]
      resources  = [local.undelivered_arn]
      conditions = []
    }],
  )

  # The message of each job of the way queue: the envelope that the consumer
  # reads, with the time of the invocation for Scheduler to fill in.
  messages = {
    for job in keys(local.queue_jobs) : job => templatefile("${path.module}/message.json.tftpl", { context = var.name, job = job })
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

      dynamic "condition" {
        for_each = statement.value.conditions
        content {
          test     = condition.value.test
          variable = condition.value.variable
          values   = condition.value.values
        }
      }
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
  description = each.value.way == "queue" ? "Starts the job ${each.key} of the context ${var.name}, through its queue (TPL-0036)." : "Starts the job ${each.key} of the context ${var.name}, as a task of its own (TPL-0036)."

  # A rate counts from the creation of the schedule; UTC, spelled out, is
  # the time zone of a cron expression without one.
  schedule_expression          = each.value.schedule
  schedule_expression_timezone = coalesce(each.value.time_zone, "UTC")

  flexible_time_window {
    mode = "OFF"
  }

  target {
    # The queue of the context, or the cluster on which the task runs: the
    # target of RunTask is the cluster, as the provider says ("ARN of the
    # target of this schedule, such as a SQS queue or ECS cluster",
    # hashicorp/aws, aws_scheduler_schedule, read on 2026-12-23); the pages
    # of Scheduler say only "The Amazon Resource Name (ARN) of the target".
    arn      = each.value.way == "queue" ? var.queue_arn : var.tasks.cluster_arn
    role_arn = aws_iam_role.scheduler.arn
    input    = lookup(local.messages, each.key, null)

    # The task of a job of the way task: one task of the task definition of
    # the job, on Fargate, in the private subnets and the security groups of
    # the services of the context, without a public address, with the tags
    # of its task definition and those that ECS manages, as the services
    # have theirs.
    dynamic "ecs_parameters" {
      for_each = each.value.way == "task" ? [var.tasks.task_definitions[each.key]] : []
      content {
        task_definition_arn     = ecs_parameters.value.arn
        launch_type             = "FARGATE"
        task_count              = 1
        enable_ecs_managed_tags = true
        propagate_tags          = "TASK_DEFINITION"

        network_configuration {
          subnets          = var.tasks.subnet_ids
          security_groups  = var.tasks.security_group_ids
          assign_public_ip = false
        }
      }
    }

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
