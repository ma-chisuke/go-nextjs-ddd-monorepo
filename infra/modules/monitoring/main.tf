# The alarms of one environment, one dashboard, and the topic that the alarms
# notify (TPL-0035). This module is the part of the monitoring that depends on
# where the data goes, CloudWatch: a project that sends its data elsewhere
# replaces it, and nothing else reads it (docs/guides/alarms.md).
#
# It owns no resource of another module: the units read the names of what an
# alarm watches from the outputs of the other units.
#
# Every alarm, the rule of a failed deployment, and the rule of the failed
# jobs notify one SNS topic, on ALARM and on OK, which env.hcl lets people
# subscribe to. What those rules cannot deliver to the topic waits in a
# dead-letter queue of their targets, which has alarms of its own, as the
# target of every rule does (TPL-0035). The topic is
# encrypted with a key of the account, because an AWS service can publish to
# an encrypted topic only with a customer managed key whose policy lets it
# use the key (Amazon SNS, "Enable compatibility between event sources from
# AWS services and encrypted topics", read on 2026-12-21). A topic that the
# alarms cannot reach is the failure to avoid: the policies below name
# CloudWatch and EventBridge, and the tests and the rehearsal check both.
#
# The name of every alarm starts with the environment, and its description
# says what a person does next, with the heading of docs/guides/alarms.md
# that explains it.

locals {
  account   = data.aws_caller_identity.current.account_id
  region    = data.aws_region.current.region
  partition = data.aws_partition.current.partition

  topic = [aws_sns_topic.alarms.arn]
  guide = "docs/guides/alarms.md"

  # Every alarm of this module, and only those, in the policies of the topic
  # and of its key.
  alarm_arns = "arn:${local.partition}:cloudwatch:${local.region}:${local.account}:alarm:${var.environment}-*"

  t = var.thresholds

  # The rule of a failed deployment, on the default bus, and the dead-letter
  # queue of its target.
  deployment_failed_rule        = "${var.environment}-deployment-failed"
  deployment_failed_undelivered = "${local.deployment_failed_rule}-undelivered"

  # The families of the task definitions of the jobs of the way task, of
  # every context (TPL-0036), and the rule of their failed tasks, on the
  # default bus, with the dead-letter queue of its target: an environment
  # without such a job has neither.
  task_families          = sort(distinct(flatten([for context, jobs in var.jobs : jobs.task_families])))
  job_failed_rule        = "${var.environment}-job-failed"
  job_failed_undelivered = "${local.job_failed_rule}-undelivered"

  # The target of every rule of the environment, which keeps what it cannot
  # deliver in a dead-letter queue of its own (TPL-0035): the rule of each
  # subscription, which delivers to the queue of its context, and the rule of
  # a failed deployment, which delivers to the topic. `bus` is the custom
  # bus of the rule, and null for a rule on the default bus.
  targets = merge(
    {
      for context, subscription in var.subscriptions : subscription.rule_name => {
        what        = "events for the queue of ${context}"
        undelivered = subscription.undelivered_queue_name
        bus         = var.event_bus_name
      }
    },
    {
      (local.deployment_failed_rule) = {
        what        = "notifications of a failed deployment for the topic ${var.environment}-alarms"
        undelivered = local.deployment_failed_undelivered
        bus         = null
      }
    },
    length(local.task_families) == 0 ? {} : {
      (local.job_failed_rule) = {
        what        = "notifications of a failed job for the topic ${var.environment}-alarms"
        undelivered = local.job_failed_undelivered
        bus         = null
      }
    },
  )

  # The queues on which a schedule puts the invocations of jobs (TPL-0036)
  # all night, while the worker runs no task: no alarm watches their age in an
  # environment with working hours. A context whose jobs all run as tasks
  # has none.
  queues_of_jobs = toset([for context, jobs in var.jobs : jobs.queue_name if jobs.queue_name != null])

  # The number of an instance, without the environment in front, such as 1
  # for stg-1, for the name of its alarms.
  instances = { for id in var.database.instance_identifiers : trimprefix(id, "${var.environment}-") => id }

  # What the alarm on the lost events of each rule says. No alarm watches
  # FailedInvocations: an event that a rule fails to deliver ends in the
  # dead-letter queue of the target, where the alarm on a message tells of
  # it with the event at hand, or in no queue, which
  # InvocationsFailedToBeSentToDlq counts. That one is lost, and only the
  # archive of the bus still holds it.
  lost_events = {
    for rule, target in local.targets : rule =>
    "The rule ${rule} could neither deliver ${target.what} nor keep them in ${target.undelivered}, so they are lost: find why the queue refused them, then replay them from the archive (${local.guide}#events-that-a-rule-lost)."
  }

  # The alarms on one metric each, by name. `missing` is what a period
  # without data counts as: each choice says why.
  metric_alarms = merge(
    {
      "${var.environment}-web-unhealthy-targets" = {
        description = "A web task fails the health check of the load balancer: read the log of web for the reason (${local.guide}#unhealthy-targets)."
        namespace   = "AWS/ApplicationELB"
        metric      = "UnHealthyHostCount"
        dimensions = tomap({
          LoadBalancer = var.load_balancer.arn_suffix
          TargetGroup  = var.load_balancer.target_group_arn_suffix
        })
        # Every node of the load balancer sees the target fail, as Elastic
        # Load Balancing recommends.
        statistic  = "Minimum"
        period     = 60
        periods    = 5
        threshold  = local.t.unhealthy_targets
        comparison = "GreaterThanThreshold"
        # Reported only while targets are registered: a service without a
        # task has none, and the alarm on its tasks watches that.
        missing = "notBreaching"
      }
    },
    merge([
      for context, subscription in var.subscriptions : {
        "${var.environment}-queue-${subscription.queue_name}-age" = {
          description = "Events wait in the queue of ${context}: look at the tasks and the log of its worker (${local.guide}#old-messages-in-a-queue)."
          namespace   = "AWS/SQS"
          metric      = "ApproximateAgeOfOldestMessage"
          dimensions  = tomap({ QueueName = subscription.queue_name })
          statistic   = "Maximum"
          period      = 60
          periods     = 5
          threshold   = local.t.queue_age_seconds
          comparison  = "GreaterThanThreshold"
          # Reported only while the queue holds a message.
          missing = "notBreaching"
        }
      }
      if !(var.tasks_stop_outside_working_hours && contains(local.queues_of_jobs, subscription.queue_name))
    ]...),
    merge([
      for context, subscription in var.subscriptions : {
        "${var.environment}-queue-${subscription.dead_letter_queue_name}-messages" = {
          description = "An event that ${context} gave up on waits in its dead-letter queue: read why in its log, then move it back or delete it (${local.guide}#a-message-in-a-dead-letter-queue)."
          namespace   = "AWS/SQS"
          metric      = "ApproximateNumberOfMessagesVisible"
          dimensions  = tomap({ QueueName = subscription.dead_letter_queue_name })
          statistic   = "Maximum"
          period      = 60
          periods     = 1
          threshold   = local.t.dead_letter_messages
          comparison  = "GreaterThanThreshold"
          # SQS reports the metric only while the queue is active (SQS,
          # "Available CloudWatch metrics for Amazon SQS", read on
          # 2026-12-21), and a queue that is not holds no message.
          missing = "notBreaching"
        }
        "${var.environment}-queue-${subscription.dead_letter_queue_name}-age" = {
          description = "An event that ${context} gave up on still waits in its dead-letter queue, and expires with the retention of the queue: move it back or delete it (${local.guide}#a-message-in-a-dead-letter-queue)."
          namespace   = "AWS/SQS"
          # In a dead-letter queue, the age counts from when the message
          # moved there.
          metric     = "ApproximateAgeOfOldestMessage"
          dimensions = tomap({ QueueName = subscription.dead_letter_queue_name })
          statistic  = "Maximum"
          period     = 300
          periods    = 1
          threshold  = local.t.dead_letter_age_seconds
          comparison = "GreaterThanThreshold"
          # Reported only while the queue holds a message.
          missing = "notBreaching"
        }
      }
    ]...),
    merge([
      for context, jobs in var.jobs : {
        "${var.environment}-queue-${jobs.undelivered_queue_name}-messages" = {
          description = "Scheduler could not hand an invocation of a job of ${context} to its queue, and keeps it in ${jobs.undelivered_queue_name}: read why in the attributes of the message, fix the cause, then delete it (${local.guide}#an-invocation-that-a-schedule-could-not-hand-over)."
          namespace   = "AWS/SQS"
          metric      = "ApproximateNumberOfMessagesVisible"
          dimensions  = tomap({ QueueName = jobs.undelivered_queue_name })
          statistic   = "Maximum"
          period      = 60
          periods     = 1
          threshold   = local.t.dead_letter_messages
          comparison  = "GreaterThanThreshold"
          # Reported only while the queue is active, as for the dead-letter
          # queue of a consumer.
          missing = "notBreaching"
        }
        "${var.environment}-queue-${jobs.undelivered_queue_name}-age" = {
          description = "An invocation of a job of ${context} that Scheduler could not hand over still waits in ${jobs.undelivered_queue_name}, and expires with the retention of the queue: delete it once its cause is fixed (${local.guide}#an-invocation-that-a-schedule-could-not-hand-over)."
          namespace   = "AWS/SQS"
          metric      = "ApproximateAgeOfOldestMessage"
          dimensions  = tomap({ QueueName = jobs.undelivered_queue_name })
          statistic   = "Maximum"
          period      = 300
          periods     = 1
          threshold   = local.t.dead_letter_age_seconds
          comparison  = "GreaterThanThreshold"
          # Reported only while the queue holds a message.
          missing = "notBreaching"
        }
      }
    ]...),
    merge([
      for rule, target in local.targets : {
        "${var.environment}-queue-${target.undelivered}-messages" = {
          description = "The rule ${rule} could not deliver ${target.what}, and keeps them in ${target.undelivered}: read why in the attributes of a message, fix the cause, then send them again (${local.guide}#a-message-in-the-queue-of-the-undelivered-events)."
          namespace   = "AWS/SQS"
          metric      = "ApproximateNumberOfMessagesVisible"
          dimensions  = tomap({ QueueName = target.undelivered })
          statistic   = "Maximum"
          period      = 60
          periods     = 1
          threshold   = local.t.dead_letter_messages
          comparison  = "GreaterThanThreshold"
          # Reported only while the queue is active, as for the dead-letter
          # queue of a consumer.
          missing = "notBreaching"
        }
        "${var.environment}-queue-${target.undelivered}-age" = {
          description = "What the rule ${rule} could not deliver still waits in ${target.undelivered}, and expires with the retention of the queue: send it again or delete it (${local.guide}#a-message-in-the-queue-of-the-undelivered-events)."
          namespace   = "AWS/SQS"
          metric      = "ApproximateAgeOfOldestMessage"
          dimensions  = tomap({ QueueName = target.undelivered })
          statistic   = "Maximum"
          period      = 300
          periods     = 1
          threshold   = local.t.dead_letter_age_seconds
          comparison  = "GreaterThanThreshold"
          # Reported only while the queue holds a message.
          missing = "notBreaching"
        }
      }
    ]...),
    # The events that a rule could neither deliver nor keep, for the rule on
    # the default bus; those of the rules on the custom bus are below, among
    # the alarms on an expression.
    {
      for rule, target in local.targets : "${var.environment}-rule-${rule}-lost-events" => {
        description = local.lost_events[rule]
        namespace   = "AWS/Events"
        metric      = "InvocationsFailedToBeSentToDlq"
        dimensions  = tomap({ RuleName = rule })
        statistic   = "Sum"
        period      = 300
        periods     = 1
        threshold   = local.t.lost_events
        comparison  = "GreaterThanThreshold"
        # EventBridge sends the metric only when it is not zero.
        missing = "notBreaching"
      }
      if target.bus == null
    },
    merge([
      for number, id in local.instances : merge(
        {
          "${var.environment}-database-${number}-cpu" = {
            description = "The instance ${id} of the database is busy: find the requests that got slower in the traces of the services (${local.guide}#database-cpu)."
            namespace   = "AWS/RDS"
            metric      = "CPUUtilization"
            dimensions  = tomap({ DBInstanceIdentifier = id })
            statistic   = "Average"
            period      = 60
            periods     = 5
            threshold   = local.t.database_cpu_percent
            comparison  = "GreaterThanThreshold"
            # A paused instance reports 0: no data is no instance to watch.
            missing = "notBreaching"
          }
          "${var.environment}-database-${number}-connections" = {
            description = "The instance ${id} of the database holds many connections: find which service opens them (${local.guide}#database-connections)."
            namespace   = "AWS/RDS"
            metric      = "DatabaseConnections"
            dimensions  = tomap({ DBInstanceIdentifier = id })
            statistic   = "Average"
            period      = 60
            periods     = 5
            threshold   = local.t.database_connections
            comparison  = "GreaterThanThreshold"
            # A paused instance reports no connections: it has none.
            missing = "notBreaching"
          }
        },
        var.database.serverless ? {
          "${var.environment}-database-${number}-capacity" = {
            description = "The instance ${id} of the database runs near the maximum capacity of the cluster: raise the maximum, or find the load that needs it (${local.guide}#database-capacity)."
            namespace   = "AWS/RDS"
            metric      = "ACUUtilization"
            dimensions  = tomap({ DBInstanceIdentifier = id })
            statistic   = "Average"
            period      = 300
            periods     = 3
            threshold   = local.t.database_capacity_percent
            comparison  = "GreaterThanThreshold"
            # A paused instance reports 0: no data is no instance to watch.
            missing = "notBreaching"
          }
        } : {},
      )
    ]...),
  )

  # The alarms on an expression of metric math, by name.
  math_alarms = merge(
    {
      "${var.environment}-web-server-errors" = {
        description = "Many requests of the site get a 5xx: find the failing route in the log of web and in the trace of one of its requests (${local.guide}#server-errors-of-the-site)."
        # 5xx of the load balancer itself, such as 503 without a healthy
        # target, are not in RequestCount, which counts the requests that
        # reached a target: the share counts them on both sides.
        #
        # Outside the working hours of an environment that has them
        # (TPL-0034), the service of the web tasks wants no task, and the
        # load balancer answers every request with 503, as it does for a
        # target group without a registered target (Elastic Load Balancing,
        # "Troubleshoot your Application Load Balancers", read on
        # 2026-12-21). Those 503 are the schedule, not a fault: while the
        # service wants no task, the share is 0. A minute without the count
        # of Container Insights counts as one that wants tasks, so that the
        # alarm stays on when Container Insights reports nothing.
        expression = "IF(FILL(wanted, 1) > 0, 100 * (FILL(elb, 0) + FILL(target, 0)) / (FILL(requests, 0) + FILL(elb, 0)), 0)"
        label      = "Requests answered with a 5xx, in percent"
        metrics = tomap({
          requests = { namespace = "AWS/ApplicationELB", metric = "RequestCount", stat = "Sum", dimensions = tomap({ LoadBalancer = var.load_balancer.arn_suffix }) }
          target   = { namespace = "AWS/ApplicationELB", metric = "HTTPCode_Target_5XX_Count", stat = "Sum", dimensions = tomap({ LoadBalancer = var.load_balancer.arn_suffix }) }
          elb      = { namespace = "AWS/ApplicationELB", metric = "HTTPCode_ELB_5XX_Count", stat = "Sum", dimensions = tomap({ LoadBalancer = var.load_balancer.arn_suffix }) }
          wanted   = { namespace = "ECS/ContainerInsights", metric = "DesiredTaskCount", stat = "Maximum", dimensions = tomap({ ClusterName = var.cluster_name, ServiceName = var.load_balancer.service_name }) }
        })
        period     = 60
        periods    = 5
        threshold  = local.t.server_errors_percent
        comparison = "GreaterThanThreshold"
        # Elastic Load Balancing reports nothing while no request flows: no
        # request is no error. The IF gives 0 for such a minute already, when
        # Container Insights reports one.
        missing = "notBreaching"
      }
    },
    {
      for rule, target in local.targets : "${var.environment}-rule-${rule}-lost-events" => {
        description = local.lost_events[rule]
        # The documentation lists the metric with the dimension RuleName
        # alone, which it gives to the rules of the default bus, and says
        # that a metric of a custom bus has EventBusName and RuleName
        # (EventBridge, "Monitoring Amazon EventBridge", read on
        # 2026-12-21). It does not say which of the two a rule on a custom
        # bus gets for this metric, and an alarm on the wrong one never has
        # data: the alarm adds both.
        expression = "FILL(on_the_bus, 0) + FILL(by_rule, 0)"
        label      = "Events that the rule could neither deliver nor keep"
        metrics = tomap({
          on_the_bus = { namespace = "AWS/Events", metric = "InvocationsFailedToBeSentToDlq", stat = "Sum", dimensions = tomap({ EventBusName = target.bus, RuleName = rule }) }
          by_rule    = { namespace = "AWS/Events", metric = "InvocationsFailedToBeSentToDlq", stat = "Sum", dimensions = tomap({ RuleName = rule }) }
        })
        period     = 300
        periods    = 1
        threshold  = local.t.lost_events
        comparison = "GreaterThanThreshold"
        # EventBridge sends the metric only when it is not zero.
        missing = "notBreaching"
      }
      if target.bus != null
    },
    {
      for service in var.services : "${var.environment}-service-${service}-tasks" => {
        description = "The service ${service} runs fewer tasks than it wants: read why its tasks stopped in the events of the service and in its log (${local.guide}#fewer-tasks-than-wanted)."
        # Both counts come from Container Insights, which the cluster has on
        # (infra/modules/platform), once a minute for every service. A
        # service that wants no task, outside working hours (TPL-0034),
        # runs as many as it wants, so the alarm stays quiet with no
        # mechanism of its own. Over five minutes, a task that comes and
        # goes lowers the average of the running tasks.
        expression = "desired - running"
        label      = "Tasks that the service wants and does not run"
        metrics = tomap({
          desired = { namespace = "ECS/ContainerInsights", metric = "DesiredTaskCount", stat = "Maximum", dimensions = tomap({ ClusterName = var.cluster_name, ServiceName = service }) }
          running = { namespace = "ECS/ContainerInsights", metric = "RunningTaskCount", stat = "Average", dimensions = tomap({ ClusterName = var.cluster_name, ServiceName = service }) }
        })
        period     = 300
        periods    = local.t.missing_tasks_minutes / 5
        threshold  = 0
        comparison = "GreaterThanThreshold"
        # No data means that nothing reports on the service: it is not
        # known to be healthy. This counts on Container Insights to report
        # both counts, zero included, while the service exists, which its
        # documentation does not say: the first apply of stg shows it
        # (docs/guides/deploy.md).
        missing = "breaching"
      }
    },
  )

  # The PromQL alarms on the metrics that the processes send over OTLP, by
  # name. A PromQL alarm holds its threshold in its query, and each series
  # that the query returns breaches; the alarm fires when one has breached
  # for the pending period (CloudWatch, "PromQL alarms", read on 2026-12-21).
  # max() makes one series of the tasks of a relay, whatever their labels.
  # A series that stops does not breach, so each relay also gets an alarm on
  # absent(), unless the schedule of the environment stops the relay
  # (var.tasks_stop_outside_working_hours). Missing data does not apply to
  # PromQL alarms.
  outbox_selector = { for relay in var.relays : relay => "{\"outbox.oldest_event.age\", \"@resource.service.name\"=\"${relay}\"}" }
  promql_alarms = merge(
    {
      for relay, selector in local.outbox_selector : "${var.environment}-outbox-${relay}-age" => {
        description = "Events wait in the outbox that ${relay} publishes: read the errors of ${relay} in its log (${local.guide}#old-events-in-an-outbox)."
        query       = "max(${selector}) > ${local.t.outbox_age_seconds}"
        pending     = 300
        recovery    = 300
      }
    },
    {
      for relay, selector in local.outbox_selector : "${var.environment}-outbox-${relay}-silent" => {
        description = "${relay} reports no age of its outbox: look at its tasks and its log (${local.guide}#a-silent-relay)."
        query       = "absent(${selector})"
        pending     = local.t.outbox_silent_seconds
        recovery    = 120
      }
      if !var.tasks_stop_outside_working_hours
    },
  )
}

data "aws_caller_identity" "current" {}

data "aws_region" "current" {}

data "aws_partition" "current" {}

# The topic ----------------------------------------------------------------

resource "aws_kms_key" "alarms" {
  description             = "Encrypts the topic of the alarms of ${var.environment}."
  enable_key_rotation     = true
  deletion_window_in_days = 30
  policy                  = data.aws_iam_policy_document.key.json
}

resource "aws_kms_alias" "alarms" {
  name          = "alias/${var.environment}-alarms"
  target_key_id = aws_kms_key.alarms.key_id
}

# The account manages the key, as the default policy of a key lets it.
# CloudWatch and EventBridge encrypt what they publish to the topic with it.
# SNS does not support aws:SourceAccount or aws:SourceArn for EventBridge on
# an encrypted topic, so the statement of EventBridge has none.
data "aws_iam_policy_document" "key" {
  statement {
    sid       = "TheAccountManagesTheKey"
    actions   = ["kms:*"]
    resources = ["*"]

    principals {
      type        = "AWS"
      identifiers = ["arn:${local.partition}:iam::${local.account}:root"]
    }
  }

  statement {
    sid       = "TheAlarmsPublish"
    actions   = ["kms:Decrypt", "kms:GenerateDataKey*"]
    resources = ["*"]

    principals {
      type        = "Service"
      identifiers = ["cloudwatch.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account]
    }

    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values   = [local.alarm_arns]
    }
  }

  statement {
    sid       = "TheRulePublishes"
    actions   = ["kms:Decrypt", "kms:GenerateDataKey*"]
    resources = ["*"]

    principals {
      type        = "Service"
      identifiers = ["events.amazonaws.com"]
    }
  }
}

resource "aws_sns_topic" "alarms" {
  name              = "${var.environment}-alarms"
  kms_master_key_id = aws_kms_key.alarms.arn
}

# The alarms of this module, the rule of a failed deployment, and the rule of
# the failed jobs may publish, and nothing else from outside the account. The account reaches
# the topic through the policies of its roles.
resource "aws_sns_topic_policy" "alarms" {
  arn    = aws_sns_topic.alarms.arn
  policy = data.aws_iam_policy_document.topic.json
}

data "aws_iam_policy_document" "topic" {
  statement {
    sid       = "TheAlarmsPublish"
    actions   = ["sns:Publish"]
    resources = [aws_sns_topic.alarms.arn]

    principals {
      type        = "Service"
      identifiers = ["cloudwatch.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account]
    }

    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values   = [local.alarm_arns]
    }
  }

  statement {
    sid       = "TheRulePublishes"
    actions   = ["sns:Publish"]
    resources = [aws_sns_topic.alarms.arn]

    principals {
      type        = "Service"
      identifiers = ["events.amazonaws.com"]
    }

    condition {
      test     = "ArnEquals"
      variable = "aws:SourceArn"
      values   = concat([aws_cloudwatch_event_rule.deployment_failed.arn], aws_cloudwatch_event_rule.job_failed[*].arn)
    }
  }
}

resource "aws_sns_topic_subscription" "subscribers" {
  for_each = { for subscriber in var.subscribers : "${subscriber.protocol}:${subscriber.endpoint}" => subscriber }

  topic_arn = aws_sns_topic.alarms.arn
  protocol  = each.value.protocol
  endpoint  = each.value.endpoint
}

# A failed deployment ----------------------------------------------------------

# ECS sends SERVICE_DEPLOYMENT_FAILED to the default bus when the circuit
# breaker of a service, which every service has on, stops a deployment and
# rolls it back. The rule selects that event alone, not the start or the end
# of a deployment, so the topic hears of a failure, and of nothing that goes
# back to OK after it.
resource "aws_cloudwatch_event_rule" "deployment_failed" {
  name        = local.deployment_failed_rule
  description = "A deployment of a service of ${var.environment} failed, and ECS rolled it back."

  event_pattern = jsonencode({
    source      = ["aws.ecs"]
    detail-type = ["ECS Deployment State Change"]
    resources   = [{ prefix = "arn:${local.partition}:ecs:${local.region}:${local.account}:service/${var.cluster_name}/" }]
    detail = {
      eventName = ["SERVICE_DEPLOYMENT_FAILED"]
    }
  })
}

# A notification that the topic refuses is tried again for as long as the
# retry policy allows, and then kept in the queue below.
resource "aws_cloudwatch_event_target" "deployment_failed" {
  rule      = aws_cloudwatch_event_rule.deployment_failed.name
  target_id = "topic"
  arn       = aws_sns_topic.alarms.arn

  retry_policy {
    maximum_event_age_in_seconds = var.retry_maximum_event_age_seconds
    maximum_retry_attempts       = var.retry_maximum_attempts
  }

  dead_letter_config {
    arn = aws_sqs_queue.deployment_failed_undelivered.arn
  }

  # The notification says which service failed, why, and what to do, as the
  # description of an alarm does.
  input_transformer {
    input_paths = {
      service = "$.resources[0]"
      reason  = "$.detail.reason"
      time    = "$.time"
    }
    input_template = <<-EOT
      {"rule": "${var.environment}-deployment-failed", "service": <service>, "reason": <reason>, "time": <time>, "next": "ECS rolled the deployment back: read why its tasks stopped in the events of the service and in its log (${local.guide}#a-deployment-failed)."}
    EOT
  }
}

# A notification of a failed deployment that the topic refused, such as one
# that the policy of the topic or of its key does not let EventBridge
# publish, waits here with the error as attributes, for 14 days, the longest
# that SQS allows. It holds the event of ECS, with no personal data, and is
# encrypted as the queues of the contexts are.
resource "aws_sqs_queue" "deployment_failed_undelivered" {
  name                      = local.deployment_failed_undelivered
  message_retention_seconds = 14 * 24 * 60 * 60
  sqs_managed_sse_enabled   = true

  # No queue may make it its dead-letter queue: it holds the events of the
  # rule alone.
  redrive_allow_policy = jsonencode({
    redrivePermission = "denyAll"
  })

  policy = data.aws_iam_policy_document.deployment_failed_undelivered.json
}

# EventBridge may send to the queue for the rule of a failed deployment, and
# for nothing else.
data "aws_iam_policy_document" "deployment_failed_undelivered" {
  statement {
    sid       = "KeepWhatTheRuleCannotDeliver"
    actions   = ["sqs:SendMessage"]
    resources = ["arn:${local.partition}:sqs:${local.region}:${local.account}:${local.deployment_failed_undelivered}"]

    principals {
      type        = "Service"
      identifiers = ["events.amazonaws.com"]
    }

    condition {
      test     = "ArnEquals"
      variable = "aws:SourceArn"
      values   = [aws_cloudwatch_event_rule.deployment_failed.arn]
    }
  }
}

# A failed job -----------------------------------------------------------------

# ECS sends a task state change to the default bus whenever a task changes,
# "When the event is generated for a stopped task, the stoppedReason and
# stopCode fields provide additional information about why the task stopped"
# (Amazon ECS Developer Guide, "Amazon ECS task state change events", read on
# 2026-12-23). Scheduler tries again only the call of RunTask (TPL-0036), so
# the rule sends to the topic every task of a job of the way task, on the
# cluster of the environment, that stopped with a status other than 0 or
# could not start its container: job-failed.json says which, and a test of
# platform/job tries it on AWS Emulator. A task whose run ended with 0, its
# work done or the lock of the job taken by another run, is left out. The
# rule names the family of each such job, with the colon after it, so that
# another family that starts with the same name does not count.
#
# Which container of a task returned which status the pattern cannot tell:
# EventBridge matches an array when one of its values does ("Matching on
# multiple values", read on 2026-12-23), so a collector that ends with a
# status other than 0 after a job that worked sends the task too. The pages
# do not say whether anything-but matches a container that has no exit code;
# AWS Emulator does not match it.
resource "aws_cloudwatch_event_rule" "job_failed" {
  count = length(local.task_families) == 0 ? 0 : 1

  name        = local.job_failed_rule
  description = "A task of a job of ${var.environment} stopped with a status other than 0, or could not start its container."

  event_pattern = jsonencode({
    source      = ["aws.ecs"]
    detail-type = ["ECS Task State Change"]
    detail = merge(jsondecode(file("${path.module}/job-failed.json")), {
      clusterArn        = ["arn:${local.partition}:ecs:${local.region}:${local.account}:cluster/${var.cluster_name}"]
      taskDefinitionArn = [for family in local.task_families : { prefix = "arn:${local.partition}:ecs:${local.region}:${local.account}:task-definition/${family}:" }]
    })
  })
}

# As for a failed deployment: tried again for as long as the retry policy
# allows, and then kept in the queue below.
resource "aws_cloudwatch_event_target" "job_failed" {
  count = length(aws_cloudwatch_event_rule.job_failed)

  rule      = aws_cloudwatch_event_rule.job_failed[0].name
  target_id = "topic"
  arn       = aws_sns_topic.alarms.arn

  retry_policy {
    maximum_event_age_in_seconds = var.retry_maximum_event_age_seconds
    maximum_retry_attempts       = var.retry_maximum_attempts
  }

  dead_letter_config {
    arn = aws_sqs_queue.job_failed_undelivered[0].arn
  }

  # The notification says which task of which job stopped, why, and what to
  # do, as the description of an alarm does.
  input_transformer {
    input_paths = {
      task       = "$.detail.taskArn"
      definition = "$.detail.taskDefinitionArn"
      code       = "$.detail.stopCode"
      reason     = "$.detail.stoppedReason"
      time       = "$.time"
    }
    input_template = <<-EOT
      {"rule": "${local.job_failed_rule}", "task": <task>, "taskDefinition": <definition>, "stopCode": <code>, "reason": <reason>, "time": <time>, "next": "A job that runs as a task stopped with a status other than 0, or could not start its container: read why in its log and in the stopped reason of the task (${local.guide}#a-job-failed)."}
    EOT
  }
}

# A notification of a failed job that the topic refused waits here, as one
# of a failed deployment does.
resource "aws_sqs_queue" "job_failed_undelivered" {
  count = length(aws_cloudwatch_event_rule.job_failed)

  name                      = local.job_failed_undelivered
  message_retention_seconds = 14 * 24 * 60 * 60
  sqs_managed_sse_enabled   = true

  redrive_allow_policy = jsonencode({
    redrivePermission = "denyAll"
  })

  policy = data.aws_iam_policy_document.job_failed_undelivered[0].json
}

# EventBridge may send to the queue for the rule of the failed jobs, and for
# nothing else.
data "aws_iam_policy_document" "job_failed_undelivered" {
  count = length(aws_cloudwatch_event_rule.job_failed)

  statement {
    sid       = "KeepWhatTheRuleCannotDeliver"
    actions   = ["sqs:SendMessage"]
    resources = ["arn:${local.partition}:sqs:${local.region}:${local.account}:${local.job_failed_undelivered}"]

    principals {
      type        = "Service"
      identifiers = ["events.amazonaws.com"]
    }

    condition {
      test     = "ArnEquals"
      variable = "aws:SourceArn"
      values   = [aws_cloudwatch_event_rule.job_failed[0].arn]
    }
  }
}

# The alarms -------------------------------------------------------------------

resource "aws_cloudwatch_metric_alarm" "metric" {
  for_each = local.metric_alarms

  alarm_name          = each.key
  alarm_description   = each.value.description
  namespace           = each.value.namespace
  metric_name         = each.value.metric
  dimensions          = each.value.dimensions
  statistic           = each.value.statistic
  period              = each.value.period
  evaluation_periods  = each.value.periods
  datapoints_to_alarm = each.value.periods
  threshold           = each.value.threshold
  comparison_operator = each.value.comparison
  treat_missing_data  = each.value.missing

  alarm_actions = local.topic
  ok_actions    = local.topic
}

resource "aws_cloudwatch_metric_alarm" "math" {
  for_each = local.math_alarms

  alarm_name          = each.key
  alarm_description   = each.value.description
  evaluation_periods  = each.value.periods
  datapoints_to_alarm = each.value.periods
  threshold           = each.value.threshold
  comparison_operator = each.value.comparison
  treat_missing_data  = each.value.missing

  metric_query {
    id          = "alarm"
    expression  = each.value.expression
    label       = each.value.label
    return_data = true
  }

  dynamic "metric_query" {
    for_each = each.value.metrics

    content {
      id = metric_query.key

      metric {
        namespace   = metric_query.value.namespace
        metric_name = metric_query.value.metric
        dimensions  = metric_query.value.dimensions
        period      = each.value.period
        stat        = metric_query.value.stat
      }
    }
  }

  alarm_actions = local.topic
  ok_actions    = local.topic
}

resource "aws_cloudwatch_metric_alarm" "promql" {
  for_each = local.promql_alarms

  alarm_name          = each.key
  alarm_description   = each.value.description
  evaluation_interval = 60

  evaluation_criteria {
    promql_criteria {
      query           = each.value.query
      pending_period  = each.value.pending
      recovery_period = each.value.recovery
    }
  }

  alarm_actions = local.topic
  ok_actions    = local.topic
}

# The dashboard ----------------------------------------------------------------

locals {
  # Classic widgets read metrics by namespace and dimensions; a widget of
  # type chart runs PromQL on the metrics that arrive over OTLP
  # (CloudWatch API Reference, "Dashboard Body Structure and Syntax", read on
  # 2026-12-21). A widget without anything to show is left out, so the
  # dashboard of a system without a context or a database still loads.
  widgets = concat(
    [
      {
        type = "alarm"
        properties = {
          title  = "Alarms"
          alarms = sort(concat(values(aws_cloudwatch_metric_alarm.metric)[*].arn, values(aws_cloudwatch_metric_alarm.math)[*].arn, values(aws_cloudwatch_metric_alarm.promql)[*].arn))
        }
      },
      {
        type = "metric"
        properties = {
          title  = "Requests and 5xx of the site, a minute"
          region = local.region
          period = 60
          stat   = "Sum"
          metrics = [
            ["AWS/ApplicationELB", "RequestCount", "LoadBalancer", var.load_balancer.arn_suffix, { label = "Requests" }],
            ["AWS/ApplicationELB", "HTTPCode_Target_5XX_Count", "LoadBalancer", var.load_balancer.arn_suffix, { label = "5xx of web" }],
            ["AWS/ApplicationELB", "HTTPCode_ELB_5XX_Count", "LoadBalancer", var.load_balancer.arn_suffix, { label = "5xx of the load balancer" }],
          ]
        }
      },
      {
        type = "metric"
        properties = {
          title  = "Running and wanted tasks of each service"
          region = local.region
          period = 60
          stat   = "Average"
          metrics = flatten([
            for service in var.services : [
              ["ECS/ContainerInsights", "RunningTaskCount", "ClusterName", var.cluster_name, "ServiceName", service, { label = "${service} running" }],
              ["ECS/ContainerInsights", "DesiredTaskCount", "ClusterName", var.cluster_name, "ServiceName", service, { label = "${service} wanted" }],
            ]
          ])
        }
      },
      {
        type = "chart"
        properties = {
          title  = "Request duration of each service, 99th percentile over five minutes"
          view   = "line"
          region = local.region
          data = {
            queries = [{
              id       = "duration"
              type     = "cloudwatch-metrics"
              language = "PromQL"
              query    = "histogram_quantile(0.99, sum by (\"@resource.service.name\") (rate({\"http.server.request.duration\"}[5m])))"
              label    = "__verbose__"
            }]
          }
        }
      },
    ],
    [for widget in [
      {
        type = "metric"
        properties = {
          title  = "Messages of the queues"
          region = local.region
          period = 60
          stat   = "Maximum"
          metrics = flatten(concat([
            for context, subscription in var.subscriptions : [
              ["AWS/SQS", "ApproximateNumberOfMessagesVisible", "QueueName", subscription.queue_name, { label = "${subscription.queue_name} waiting" }],
              ["AWS/SQS", "ApproximateNumberOfMessagesVisible", "QueueName", subscription.dead_letter_queue_name, { label = "${subscription.dead_letter_queue_name} waiting" }],
              ["AWS/SQS", "ApproximateNumberOfMessagesVisible", "QueueName", subscription.undelivered_queue_name, { label = "${subscription.undelivered_queue_name} waiting" }],
              ["AWS/SQS", "ApproximateAgeOfOldestMessage", "QueueName", subscription.queue_name, { label = "${subscription.queue_name} oldest, seconds", yAxis = "right" }],
            ]
            ], [
            for context, jobs in var.jobs : [
              ["AWS/SQS", "ApproximateNumberOfMessagesVisible", "QueueName", jobs.undelivered_queue_name, { label = "${jobs.undelivered_queue_name} waiting" }],
            ]
          ]))
        }
      },
    ] : widget if length(var.subscriptions) > 0],
    [for widget in [
      {
        type = "chart"
        properties = {
          title  = "Age of the oldest event in each outbox, seconds"
          view   = "line"
          region = local.region
          data = {
            queries = [{
              id       = "outbox"
              type     = "cloudwatch-metrics"
              language = "PromQL"
              query    = "max by (\"@resource.service.name\") ({\"outbox.oldest_event.age\"})"
              label    = "__verbose__"
            }]
          }
        }
      },
    ] : widget if length(var.relays) > 0],
    [for widget in [
      {
        type = "metric"
        properties = {
          title  = "CPU and capacity of the database, percent"
          region = local.region
          period = 60
          stat   = "Average"
          metrics = flatten([
            for number, id in local.instances : concat(
              [["AWS/RDS", "CPUUtilization", "DBInstanceIdentifier", id, { label = "${id} CPU" }]],
              var.database.serverless ? [["AWS/RDS", "ACUUtilization", "DBInstanceIdentifier", id, { label = "${id} capacity" }]] : [],
            )
          ])
        }
      },
      {
        type = "metric"
        properties = {
          title  = "Connections to the database"
          region = local.region
          period = 60
          stat   = "Average"
          metrics = [
            for number, id in local.instances : ["AWS/RDS", "DatabaseConnections", "DBInstanceIdentifier", id, { label = id }]
          ]
        }
      },
    ] : widget if length(local.instances) > 0],
  )
}

# Two widgets a row, half the width of the dashboard each.
resource "aws_cloudwatch_dashboard" "this" {
  dashboard_name = var.environment

  dashboard_body = jsonencode({
    widgets = [
      for index, widget in local.widgets : merge(widget, {
        x      = (index % 2) * 12
        y      = floor(index / 2) * 6
        width  = 12
        height = 6
      })
    ]
  })
}
