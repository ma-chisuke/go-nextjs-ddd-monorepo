# The alarms, the topic, and the dashboard of an environment, without an AWS
# account: the provider is a mock, so `terraform test` needs no credentials
# and creates nothing.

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

  mock_resource "aws_kms_key" {
    defaults = {
      arn    = "arn:aws:kms:ap-northeast-1:123456789012:key/00000000-0000-0000-0000-000000000000"
      key_id = "00000000-0000-0000-0000-000000000000"
    }
  }

  mock_resource "aws_sns_topic" {
    defaults = {
      arn = "arn:aws:sns:ap-northeast-1:123456789012:test-alarms"
    }
  }

  mock_resource "aws_cloudwatch_event_rule" {
    defaults = {
      arn = "arn:aws:events:ap-northeast-1:123456789012:rule/test-deployment-failed"
    }
  }

  mock_resource "aws_sqs_queue" {
    defaults = {
      arn = "arn:aws:sqs:ap-northeast-1:123456789012:test-deployment-failed-undelivered"
    }
  }

  mock_resource "aws_cloudwatch_metric_alarm" {
    defaults = {
      arn = "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:test-mock"
    }
  }
}

# The sample system: web, Facility, Reservation with its relay, and
# Notification, which consumes from a queue, on Aurora Serverless v2.
variables {
  environment  = "test"
  cluster_name = "test"
  services     = ["web", "facility", "notification-worker", "reservation", "reservation-relay"]
  load_balancer = {
    arn_suffix              = "app/test-web/0123456789abcdef"
    target_group_arn_suffix = "targetgroup/test-web/0123456789abcdef"
    service_name            = "web"
  }
  event_bus_name = "contexts"
  subscriptions = {
    notification = {
      queue_name             = "notification-events"
      dead_letter_queue_name = "notification-events-dlq"
      undelivered_queue_name = "notification-events-undelivered"
      rule_name              = "notification-events"
    }
  }
  relays = ["reservation-relay"]
  database = {
    instance_identifiers = ["test-1"]
    serverless           = true
  }
}

run "every_alarm_notifies_the_topic" {
  command = plan

  assert {
    condition = alltrue(flatten([
      for alarms in [aws_cloudwatch_metric_alarm.metric, aws_cloudwatch_metric_alarm.math, aws_cloudwatch_metric_alarm.promql] : [
        for alarm in values(alarms) :
        alarm.alarm_actions == toset(["arn:aws:sns:ap-northeast-1:123456789012:test-alarms"])
        && alarm.ok_actions == toset(["arn:aws:sns:ap-northeast-1:123456789012:test-alarms"])
      ]
    ]))
    error_message = "Every alarm notifies the topic when it goes to ALARM and when it goes back to OK."
  }

  assert {
    condition = alltrue(flatten([
      for alarms in [aws_cloudwatch_metric_alarm.metric, aws_cloudwatch_metric_alarm.math, aws_cloudwatch_metric_alarm.promql] : [
        for alarm in values(alarms) :
        startswith(alarm.alarm_name, "test-")
        && strcontains(alarm.alarm_description, "(docs/guides/alarms.md#")
        && length(alarm.alarm_description) <= 1024
      ]
    ]))
    error_message = "The name of every alarm starts with the environment, which the policies of the topic and of its key allow, and its description says what to do, with the heading of the guide."
  }

  assert {
    condition = output.alarm_names == sort([
      "test-database-1-capacity",
      "test-database-1-connections",
      "test-database-1-cpu",
      "test-outbox-reservation-relay-age",
      "test-outbox-reservation-relay-silent",
      "test-queue-notification-events-age",
      "test-queue-notification-events-dlq-age",
      "test-queue-notification-events-dlq-messages",
      "test-queue-notification-events-undelivered-age",
      "test-queue-notification-events-undelivered-messages",
      "test-queue-test-deployment-failed-undelivered-age",
      "test-queue-test-deployment-failed-undelivered-messages",
      "test-rule-notification-events-lost-events",
      "test-rule-test-deployment-failed-lost-events",
      "test-service-facility-tasks",
      "test-service-notification-worker-tasks",
      "test-service-reservation-relay-tasks",
      "test-service-reservation-tasks",
      "test-service-web-tasks",
      "test-web-server-errors",
      "test-web-unhealthy-targets",
    ])
    error_message = "The sample system has the alarms of TPL-0035: the 5xx and the unhealthy targets of the site, the tasks of each service, the queue of each consumer, and the messages in its dead-letter queue and their age, the messages in the dead-letter queue of the target of each rule and their age, the events that each rule lost, the outbox of each relay and its absence, and the CPU, the connections, and the capacity of each instance."
  }
}

# The topic is encrypted with a key of the account, and both policies let
# the alarms of the environment and the rule publish: an AWS service cannot
# publish to an encrypted topic otherwise.
run "the_alarms_and_the_rule_may_publish_to_the_topic" {
  command = plan

  assert {
    condition     = aws_sns_topic.alarms.name == "test-alarms" && aws_sns_topic.alarms.kms_master_key_id == aws_kms_key.alarms.arn
    error_message = "The topic of the alarms is encrypted with the key of the module."
  }

  assert {
    condition     = aws_kms_key.alarms.enable_key_rotation
    error_message = "The key rotates."
  }

  assert {
    condition = contains([
      for statement in data.aws_iam_policy_document.topic.statement : {
        actions    = statement.actions
        principals = toset([for principal in statement.principals : "${principal.type} ${join(",", sort(principal.identifiers))}"])
        conditions = toset([for condition in statement.condition : "${condition.test} ${condition.variable} ${join(",", condition.values)}"])
      }
      ], {
      actions    = toset(["sns:Publish"])
      principals = toset(["Service cloudwatch.amazonaws.com"])
      conditions = toset([
        "StringEquals aws:SourceAccount 123456789012",
        "ArnLike aws:SourceArn arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:test-*",
      ])
    })
    error_message = "The policy of the topic lets the alarms of the environment, and those alone, publish."
  }

  assert {
    condition = contains([
      for statement in data.aws_iam_policy_document.topic.statement : {
        actions    = statement.actions
        principals = toset([for principal in statement.principals : "${principal.type} ${join(",", sort(principal.identifiers))}"])
        conditions = toset([for condition in statement.condition : "${condition.test} ${condition.variable} ${join(",", condition.values)}"])
      }
      ], {
      actions    = toset(["sns:Publish"])
      principals = toset(["Service events.amazonaws.com"])
      conditions = toset(["ArnEquals aws:SourceArn arn:aws:events:ap-northeast-1:123456789012:rule/test-deployment-failed"])
    })
    error_message = "The policy of the topic lets the rule of a failed deployment, and that rule alone, publish."
  }

  assert {
    condition = alltrue([
      for service in ["cloudwatch.amazonaws.com", "events.amazonaws.com"] :
      length([
        for statement in data.aws_iam_policy_document.key.statement : statement
        if statement.actions == toset(["kms:Decrypt", "kms:GenerateDataKey*"])
        && anytrue([for principal in statement.principals : principal.type == "Service" && contains(principal.identifiers, service)])
      ]) == 1
    ])
    error_message = "The policy of the key lets CloudWatch and EventBridge encrypt what they publish to the topic."
  }

  assert {
    condition = anytrue([
      for statement in data.aws_iam_policy_document.key.statement :
      statement.actions == toset(["kms:*"])
      && anytrue([for principal in statement.principals : principal.type == "AWS" && contains(principal.identifiers, "arn:aws:iam::123456789012:root")])
    ])
    error_message = "The account manages the key, so that no policy locks it out."
  }

  assert {
    condition     = aws_sns_topic_policy.alarms.arn == aws_sns_topic.alarms.arn
    error_message = "The policy is that of the topic."
  }
}

# The rule sends the failed deployments of the services of the cluster, and
# nothing else, to the topic.
run "a_failed_deployment_goes_to_the_topic" {
  command = plan

  assert {
    condition = jsondecode(aws_cloudwatch_event_rule.deployment_failed.event_pattern) == {
      source      = ["aws.ecs"]
      detail-type = ["ECS Deployment State Change"]
      resources   = [{ prefix = "arn:aws:ecs:ap-northeast-1:123456789012:service/test/" }]
      detail      = { eventName = ["SERVICE_DEPLOYMENT_FAILED"] }
    }
    error_message = "The rule selects the failed deployments of the services of the cluster."
  }

  assert {
    condition = (
      aws_cloudwatch_event_rule.deployment_failed.name == "test-deployment-failed"
      && aws_cloudwatch_event_rule.deployment_failed.event_bus_name == null
      && aws_cloudwatch_event_target.deployment_failed.arn == aws_sns_topic.alarms.arn
      && strcontains(aws_cloudwatch_event_target.deployment_failed.input_transformer[0].input_template, "(docs/guides/alarms.md#a-deployment-failed)")
    )
    error_message = "The rule is on the default bus, where ECS sends its events, and notifies the topic with what to do next."
  }
}

# A notification that the topic refuses is kept in a dead-letter queue of
# the target, after the retries (TPL-0035).
run "the_target_of_a_failed_deployment_keeps_what_it_cannot_deliver" {
  command = plan

  assert {
    condition = (
      aws_cloudwatch_event_target.deployment_failed.dead_letter_config[0].arn == aws_sqs_queue.deployment_failed_undelivered.arn
      && aws_sqs_queue.deployment_failed_undelivered.name == "test-deployment-failed-undelivered"
      && aws_sqs_queue.deployment_failed_undelivered.sqs_managed_sse_enabled
      && aws_sqs_queue.deployment_failed_undelivered.message_retention_seconds == 1209600
      && jsondecode(aws_sqs_queue.deployment_failed_undelivered.redrive_allow_policy) == { redrivePermission = "denyAll" }
    )
    error_message = "The target of the rule of a failed deployment has the dead-letter queue test-deployment-failed-undelivered, encrypted by SQS, which keeps a message for 14 days."
  }

  assert {
    condition = (
      aws_cloudwatch_event_target.deployment_failed.retry_policy[0].maximum_event_age_in_seconds == 86400
      && aws_cloudwatch_event_target.deployment_failed.retry_policy[0].maximum_retry_attempts == 185
    )
    error_message = "The target tries again for a day, 185 times at most, before it keeps the notification."
  }

  assert {
    condition = [
      for statement in data.aws_iam_policy_document.deployment_failed_undelivered.statement : {
        actions    = statement.actions
        resources  = statement.resources
        principals = toset([for principal in statement.principals : "${principal.type} ${join(",", sort(principal.identifiers))}"])
        conditions = toset([for condition in statement.condition : "${condition.test} ${condition.variable} ${join(",", condition.values)}"])
      }
      ] == [{
        actions    = toset(["sqs:SendMessage"])
        resources  = toset(["arn:aws:sqs:ap-northeast-1:123456789012:test-deployment-failed-undelivered"])
        principals = toset(["Service events.amazonaws.com"])
        conditions = toset(["ArnEquals aws:SourceArn arn:aws:events:ap-northeast-1:123456789012:rule/test-deployment-failed"])
    }]
    error_message = "The policy of the queue lets EventBridge send to it for the rule of a failed deployment alone."
  }
}

run "the_retry_policy_of_the_notification_follows_the_inputs" {
  command = plan

  variables {
    retry_maximum_event_age_seconds = 3600
    retry_maximum_attempts          = 20
  }

  assert {
    condition = (
      aws_cloudwatch_event_target.deployment_failed.retry_policy[0].maximum_event_age_in_seconds == 3600
      && aws_cloudwatch_event_target.deployment_failed.retry_policy[0].maximum_retry_attempts == 20
    )
    error_message = "The retry policy of the target takes the inputs."
  }
}

run "a_retry_policy_beyond_the_limits_of_eventbridge_is_rejected" {
  command = plan

  variables {
    retry_maximum_event_age_seconds = 86401
    retry_maximum_attempts          = -1
  }

  expect_failures = [var.retry_maximum_event_age_seconds, var.retry_maximum_attempts]
}

run "each_service_queue_and_rule_has_its_alarm" {
  command = plan

  assert {
    condition = alltrue([
      for service in var.services :
      one([for query in aws_cloudwatch_metric_alarm.math["test-service-${service}-tasks"].metric_query : query.expression if query.id == "alarm"]) == "desired - running"
      && aws_cloudwatch_metric_alarm.math["test-service-${service}-tasks"].treat_missing_data == "breaching"
      && aws_cloudwatch_metric_alarm.math["test-service-${service}-tasks"].evaluation_periods == 2
      && alltrue([
        for query in aws_cloudwatch_metric_alarm.math["test-service-${service}-tasks"].metric_query :
        one(query.metric).dimensions == tomap({ ClusterName = "test", ServiceName = service }) if query.id != "alarm"
      ])
    ])
    error_message = "Each service has an alarm on fewer running tasks than it wants for ten minutes, from Container Insights; no data from it breaches."
  }

  assert {
    condition = (
      aws_cloudwatch_metric_alarm.metric["test-queue-notification-events-dlq-messages"].dimensions == tomap({ QueueName = "notification-events-dlq" })
      && aws_cloudwatch_metric_alarm.metric["test-queue-notification-events-dlq-messages"].metric_name == "ApproximateNumberOfMessagesVisible"
      && aws_cloudwatch_metric_alarm.metric["test-queue-notification-events-dlq-messages"].threshold == 0
      && aws_cloudwatch_metric_alarm.metric["test-queue-notification-events-dlq-messages"].treat_missing_data == "notBreaching"
    )
    error_message = "A message in a dead-letter queue fires its alarm; a queue that reports nothing holds no message."
  }

  assert {
    condition = (
      aws_cloudwatch_metric_alarm.metric["test-queue-notification-events-dlq-age"].dimensions == tomap({ QueueName = "notification-events-dlq" })
      && aws_cloudwatch_metric_alarm.metric["test-queue-notification-events-dlq-age"].metric_name == "ApproximateAgeOfOldestMessage"
      && aws_cloudwatch_metric_alarm.metric["test-queue-notification-events-dlq-age"].threshold == 86400
    )
    error_message = "A message that waits a day in a dead-letter queue fires a second alarm."
  }

  assert {
    condition = (
      aws_cloudwatch_metric_alarm.metric["test-queue-notification-events-age"].dimensions == tomap({ QueueName = "notification-events" })
      && aws_cloudwatch_metric_alarm.metric["test-queue-notification-events-age"].metric_name == "ApproximateAgeOfOldestMessage"
      && aws_cloudwatch_metric_alarm.metric["test-queue-notification-events-age"].threshold == 900
    )
    error_message = "The queue of each consumer has an alarm on the age of its oldest message."
  }

  assert {
    condition = alltrue([
      for queue in ["notification-events-undelivered", "test-deployment-failed-undelivered"] :
      aws_cloudwatch_metric_alarm.metric["test-queue-${queue}-messages"].dimensions == tomap({ QueueName = queue })
      && aws_cloudwatch_metric_alarm.metric["test-queue-${queue}-messages"].metric_name == "ApproximateNumberOfMessagesVisible"
      && aws_cloudwatch_metric_alarm.metric["test-queue-${queue}-messages"].threshold == 0
      && aws_cloudwatch_metric_alarm.metric["test-queue-${queue}-messages"].treat_missing_data == "notBreaching"
      && strcontains(aws_cloudwatch_metric_alarm.metric["test-queue-${queue}-messages"].alarm_description, "#a-message-in-the-queue-of-the-undelivered-events)")
      && aws_cloudwatch_metric_alarm.metric["test-queue-${queue}-age"].dimensions == tomap({ QueueName = queue })
      && aws_cloudwatch_metric_alarm.metric["test-queue-${queue}-age"].threshold == 86400
    ])
    error_message = "A message in the dead-letter queue of the target of a rule fires its alarm, and a second one after a day: an event that the bus could not deliver."
  }

  assert {
    condition = (
      one([for query in aws_cloudwatch_metric_alarm.math["test-rule-notification-events-lost-events"].metric_query : query.expression if query.id == "alarm"]) == "FILL(on_the_bus, 0) + FILL(by_rule, 0)"
      && one([for query in aws_cloudwatch_metric_alarm.math["test-rule-notification-events-lost-events"].metric_query : one(query.metric).dimensions if query.id == "on_the_bus"]) == tomap({ EventBusName = "contexts", RuleName = "notification-events" })
      && one([for query in aws_cloudwatch_metric_alarm.math["test-rule-notification-events-lost-events"].metric_query : one(query.metric).dimensions if query.id == "by_rule"]) == tomap({ RuleName = "notification-events" })
      && alltrue([
        for query in aws_cloudwatch_metric_alarm.math["test-rule-notification-events-lost-events"].metric_query :
        one(query.metric).namespace == "AWS/Events" && one(query.metric).metric_name == "InvocationsFailedToBeSentToDlq" && one(query.metric).stat == "Sum" if query.id != "alarm"
      ])
      && aws_cloudwatch_metric_alarm.math["test-rule-notification-events-lost-events"].threshold == 0
      && aws_cloudwatch_metric_alarm.math["test-rule-notification-events-lost-events"].treat_missing_data == "notBreaching"
    )
    error_message = "The rule of each subscription on the bus has an alarm on the events that it could neither deliver nor keep, under the dimensions of the bus and of the rule, and under that of the rule alone: the documentation does not say which EventBridge uses, and it reports only when there are some."
  }

  assert {
    condition = (
      aws_cloudwatch_metric_alarm.metric["test-rule-test-deployment-failed-lost-events"].dimensions == tomap({ RuleName = "test-deployment-failed" })
      && aws_cloudwatch_metric_alarm.metric["test-rule-test-deployment-failed-lost-events"].metric_name == "InvocationsFailedToBeSentToDlq"
    )
    error_message = "The rule of a failed deployment, on the default bus, has the same alarm, with the dimension RuleName alone."
  }

  assert {
    condition     = length([for name in keys(aws_cloudwatch_metric_alarm.metric) : name if endswith(name, "-failed-invocations")]) == 0
    error_message = "No alarm watches FailedInvocations, which also counts the events that the dead-letter queue of the target kept."
  }

  assert {
    condition = (
      aws_cloudwatch_metric_alarm.metric["test-web-unhealthy-targets"].dimensions == tomap({ LoadBalancer = "app/test-web/0123456789abcdef", TargetGroup = "targetgroup/test-web/0123456789abcdef" })
      && aws_cloudwatch_metric_alarm.metric["test-web-unhealthy-targets"].statistic == "Minimum"
      && aws_cloudwatch_metric_alarm.math["test-web-server-errors"].threshold == 5
      && aws_cloudwatch_metric_alarm.math["test-web-server-errors"].treat_missing_data == "notBreaching"
    )
    error_message = "The site has an alarm on unhealthy targets, seen by every node of the load balancer, and one on the share of its requests answered with a 5xx."
  }
}

# Outside the working hours (TPL-0034), the load balancer answers every
# request with 503, because the service of the web tasks wants no task: the
# share of 5xx is 0 while it wants none, and is counted when Container
# Insights reports nothing.
run "the_share_of_5xx_counts_nothing_while_the_site_wants_no_task" {
  command = plan

  assert {
    condition = (
      one([for query in aws_cloudwatch_metric_alarm.math["test-web-server-errors"].metric_query : query.expression if query.id == "alarm"])
      == "IF(FILL(wanted, 1) > 0, 100 * (FILL(elb, 0) + FILL(target, 0)) / (FILL(requests, 0) + FILL(elb, 0)), 0)"
    )
    error_message = "The share of 5xx is 0 while the service of the web tasks wants no task, and counts as usual when nothing says how many it wants."
  }

  assert {
    condition = one([
      for query in aws_cloudwatch_metric_alarm.math["test-web-server-errors"].metric_query : (
        one(query.metric).namespace == "ECS/ContainerInsights"
        && one(query.metric).metric_name == "DesiredTaskCount"
        && one(query.metric).stat == "Maximum"
        && one(query.metric).period == 60
        && one(query.metric).dimensions == tomap({ ClusterName = "test", ServiceName = "web" })
      ) if query.id == "wanted"
    ])
    error_message = "The alarm reads how many tasks the service of the web tasks wants, from Container Insights, a minute at a time."
  }
}

# Each relay has a PromQL alarm on the age of its outbox, and its twin on
# absent(): a relay that reports nothing leaves the first in OK.
run "each_relay_has_its_alarm_and_its_twin" {
  command = plan

  assert {
    condition = (
      aws_cloudwatch_metric_alarm.promql["test-outbox-reservation-relay-age"].evaluation_criteria[0].promql_criteria[0].query
      == "max({\"outbox.oldest_event.age\", \"@resource.service.name\"=\"reservation-relay\"}) > 300"
      && aws_cloudwatch_metric_alarm.promql["test-outbox-reservation-relay-age"].evaluation_interval == 60
    )
    error_message = "The age of the outbox is a PromQL alarm with its threshold in the query, on one series of all the tasks of the relay."
  }

  assert {
    condition = alltrue([
      for relay in var.relays :
      aws_cloudwatch_metric_alarm.promql["test-outbox-${relay}-silent"].evaluation_criteria[0].promql_criteria[0].query
      == "absent({\"outbox.oldest_event.age\", \"@resource.service.name\"=\"${relay}\"})"
      && aws_cloudwatch_metric_alarm.promql["test-outbox-${relay}-silent"].evaluation_criteria[0].promql_criteria[0].pending_period == 600
    ])
    error_message = "Each relay has an alarm on the absence of its metric, beside the alarm on its value."
  }
}

run "a_schedule_that_stops_the_relays_leaves_out_their_absence" {
  command = plan

  variables {
    tasks_stop_outside_working_hours = true
  }

  assert {
    condition = (
      !contains(keys(aws_cloudwatch_metric_alarm.promql), "test-outbox-reservation-relay-silent")
      && contains(keys(aws_cloudwatch_metric_alarm.promql), "test-outbox-reservation-relay-age")
      && contains(keys(aws_cloudwatch_metric_alarm.math), "test-service-reservation-relay-tasks")
    )
    error_message = "An absent relay is no fault while the schedule stops it; its age and its tasks are still watched."
  }
}

# Reservation consumes events, and has a job that sends to its queue
# (TPL-0036): the dead-letter queue of the schedules has the alarms of a
# queue that must stay empty.
run "the_dead_letter_queue_of_the_schedules_has_its_alarms" {
  command = plan

  variables {
    subscriptions = {
      notification = {
        queue_name             = "notification-events"
        dead_letter_queue_name = "notification-events-dlq"
        undelivered_queue_name = "notification-events-undelivered"
        rule_name              = "notification-events"
      }
      reservation = {
        queue_name             = "reservation-events"
        dead_letter_queue_name = "reservation-events-dlq"
        undelivered_queue_name = "reservation-events-undelivered"
        rule_name              = "reservation-events"
      }
    }
    jobs = {
      reservation = {
        undelivered_queue_name = "reservation-jobs-undelivered"
        queue_name             = "reservation-events"
        schedule_group_name    = "stg-reservation"
      }
    }
  }

  assert {
    condition = (
      aws_cloudwatch_metric_alarm.metric["test-queue-reservation-jobs-undelivered-messages"].dimensions == tomap({ QueueName = "reservation-jobs-undelivered" })
      && aws_cloudwatch_metric_alarm.metric["test-queue-reservation-jobs-undelivered-messages"].metric_name == "ApproximateNumberOfMessagesVisible"
      && aws_cloudwatch_metric_alarm.metric["test-queue-reservation-jobs-undelivered-messages"].threshold == 0
      && aws_cloudwatch_metric_alarm.metric["test-queue-reservation-jobs-undelivered-messages"].evaluation_periods == 1
      && aws_cloudwatch_metric_alarm.metric["test-queue-reservation-jobs-undelivered-messages"].treat_missing_data == "notBreaching"
      && strcontains(aws_cloudwatch_metric_alarm.metric["test-queue-reservation-jobs-undelivered-messages"].alarm_description, "#an-invocation-that-a-schedule-could-not-hand-over)")
      && aws_cloudwatch_metric_alarm.metric["test-queue-reservation-jobs-undelivered-age"].dimensions == tomap({ QueueName = "reservation-jobs-undelivered" })
      && aws_cloudwatch_metric_alarm.metric["test-queue-reservation-jobs-undelivered-age"].metric_name == "ApproximateAgeOfOldestMessage"
      && aws_cloudwatch_metric_alarm.metric["test-queue-reservation-jobs-undelivered-age"].threshold == 86400
    )
    error_message = "An invocation that Scheduler could not hand over fires the alarm of its dead-letter queue, and a second one after a day."
  }

  assert {
    condition     = contains(keys(aws_cloudwatch_metric_alarm.metric), "test-queue-reservation-events-age")
    error_message = "In an environment without working hours, the queue to which a job sends keeps its alarm on its age."
  }

  assert {
    condition = (
      length(aws_cloudwatch_event_rule.job_failed) == 0
      && length(aws_cloudwatch_event_target.job_failed) == 0
      && length(aws_sqs_queue.job_failed_undelivered) == 0
      && length([for name in keys(aws_cloudwatch_metric_alarm.metric) : name if strcontains(name, "job-failed")]) == 0
    )
    error_message = "Without a job of the way task, the environment has no rule of the failed jobs, no dead-letter queue of its target, and no alarm on them."
  }
}

# A job of the way task (TPL-0036): the rule of the failed jobs sends to the
# topic every task of its family on the cluster that stopped with a status
# other than 0 or could not start its container, and keeps what the topic
# refuses in a dead-letter queue of its target, which has its alarms.
run "a_failed_job_goes_to_the_topic" {
  command = plan

  override_resource {
    target          = aws_cloudwatch_event_rule.job_failed[0]
    override_during = plan
    values          = { arn = "arn:aws:events:ap-northeast-1:123456789012:rule/test-job-failed" }
  }

  override_resource {
    target          = aws_sqs_queue.job_failed_undelivered[0]
    override_during = plan
    values          = { arn = "arn:aws:sqs:ap-northeast-1:123456789012:test-job-failed-undelivered" }
  }

  variables {
    jobs = {
      reservation = {
        undelivered_queue_name = "reservation-jobs-undelivered"
        queue_name             = "reservation-events"
        schedule_group_name    = "test-reservation"
        task_families          = ["test-reservation-job-close-the-day"]
      }
      cleaning = {
        undelivered_queue_name = "cleaning-jobs-undelivered"
        schedule_group_name    = "test-cleaning"
        task_families          = ["test-cleaning-job-count-towels", "test-cleaning-job-sweep-rooms"]
      }
    }
  }

  assert {
    condition = jsondecode(aws_cloudwatch_event_rule.job_failed[0].event_pattern) == {
      source      = ["aws.ecs"]
      detail-type = ["ECS Task State Change"]
      detail = {
        clusterArn = ["arn:aws:ecs:ap-northeast-1:123456789012:cluster/test"]
        taskDefinitionArn = [
          { prefix = "arn:aws:ecs:ap-northeast-1:123456789012:task-definition/test-cleaning-job-count-towels:" },
          { prefix = "arn:aws:ecs:ap-northeast-1:123456789012:task-definition/test-cleaning-job-sweep-rooms:" },
          { prefix = "arn:aws:ecs:ap-northeast-1:123456789012:task-definition/test-reservation-job-close-the-day:" },
        ]
        lastStatus = ["STOPPED"]
        "$or" = [
          { stopCode = ["TaskFailedToStart"] },
          { containers = { exitCode = [{ anything-but = 0 }] } },
        ]
      }
    }
    error_message = "The rule selects the stopped tasks of the families of the jobs on the cluster that could not start, or in which a container returned a status other than 0."
  }

  assert {
    condition = (
      aws_cloudwatch_event_rule.job_failed[0].name == "test-job-failed"
      && aws_cloudwatch_event_rule.job_failed[0].event_bus_name == null
      && aws_cloudwatch_event_target.job_failed[0].arn == aws_sns_topic.alarms.arn
      && strcontains(aws_cloudwatch_event_target.job_failed[0].input_transformer[0].input_template, "(docs/guides/alarms.md#a-job-failed)")
      && aws_cloudwatch_event_target.job_failed[0].input_transformer[0].input_paths["reason"] == "$.detail.stoppedReason"
    )
    error_message = "The rule is on the default bus, where ECS sends its events, and notifies the topic with the task, the reason, and what to do next."
  }

  assert {
    condition = (
      aws_cloudwatch_event_target.job_failed[0].dead_letter_config[0].arn == "arn:aws:sqs:ap-northeast-1:123456789012:test-job-failed-undelivered"
      && aws_sqs_queue.job_failed_undelivered[0].name == "test-job-failed-undelivered"
      && aws_sqs_queue.job_failed_undelivered[0].sqs_managed_sse_enabled
      && aws_sqs_queue.job_failed_undelivered[0].message_retention_seconds == 1209600
      && aws_cloudwatch_event_target.job_failed[0].retry_policy[0].maximum_event_age_in_seconds == 86400
      && aws_cloudwatch_event_target.job_failed[0].retry_policy[0].maximum_retry_attempts == 185
    )
    error_message = "The target of the rule of the failed jobs tries again for a day, and then keeps the notification in test-job-failed-undelivered, encrypted by SQS, for 14 days."
  }

  assert {
    condition = [
      for statement in data.aws_iam_policy_document.job_failed_undelivered[0].statement : {
        actions    = statement.actions
        resources  = statement.resources
        principals = toset([for principal in statement.principals : "${principal.type} ${join(",", sort(principal.identifiers))}"])
        conditions = toset([for condition in statement.condition : "${condition.test} ${condition.variable} ${join(",", condition.values)}"])
      }
      ] == [{
        actions    = toset(["sqs:SendMessage"])
        resources  = toset(["arn:aws:sqs:ap-northeast-1:123456789012:test-job-failed-undelivered"])
        principals = toset(["Service events.amazonaws.com"])
        conditions = toset(["ArnEquals aws:SourceArn arn:aws:events:ap-northeast-1:123456789012:rule/test-job-failed"])
    }]
    error_message = "The policy of the queue lets EventBridge send to it for the rule of the failed jobs alone."
  }

  assert {
    condition = contains([
      for statement in data.aws_iam_policy_document.topic.statement : {
        actions    = statement.actions
        principals = toset([for principal in statement.principals : "${principal.type} ${join(",", sort(principal.identifiers))}"])
        conditions = toset([for condition in statement.condition : "${condition.test} ${condition.variable} ${join(",", condition.values)}"])
      }
      ], {
      actions    = toset(["sns:Publish"])
      principals = toset(["Service events.amazonaws.com"])
      conditions = toset(["ArnEquals aws:SourceArn arn:aws:events:ap-northeast-1:123456789012:rule/test-deployment-failed,arn:aws:events:ap-northeast-1:123456789012:rule/test-job-failed"])
    })
    error_message = "The policy of the topic lets the rule of a failed deployment and the rule of the failed jobs, and those alone, publish."
  }

  assert {
    condition = (
      contains(keys(aws_cloudwatch_metric_alarm.metric), "test-queue-test-job-failed-undelivered-messages")
      && contains(keys(aws_cloudwatch_metric_alarm.metric), "test-queue-test-job-failed-undelivered-age")
      && contains(keys(aws_cloudwatch_metric_alarm.metric), "test-rule-test-job-failed-lost-events")
      && contains(keys(aws_cloudwatch_metric_alarm.metric), "test-queue-cleaning-jobs-undelivered-messages")
    )
    error_message = "The dead-letter queue of the target of the rule of the failed jobs has its alarms, the rule an alarm on its lost events, and the dead-letter queue of the schedules of a context of tasks alone its alarms."
  }
}

# Outside the working hours, the schedule of a job puts its invocations on
# the queue of the context, while its worker runs no task: the age of that
# queue is no fault then, and no alarm watches it. The other queues keep
# theirs, and the dead-letter queue of the schedules keeps its alarms.
run "a_schedule_that_stops_the_workers_leaves_out_the_age_of_a_queue_of_jobs" {
  command = plan

  variables {
    tasks_stop_outside_working_hours = true
    subscriptions = {
      notification = {
        queue_name             = "notification-events"
        dead_letter_queue_name = "notification-events-dlq"
        undelivered_queue_name = "notification-events-undelivered"
        rule_name              = "notification-events"
      }
      reservation = {
        queue_name             = "reservation-events"
        dead_letter_queue_name = "reservation-events-dlq"
        undelivered_queue_name = "reservation-events-undelivered"
        rule_name              = "reservation-events"
      }
    }
    jobs = {
      reservation = {
        undelivered_queue_name = "reservation-jobs-undelivered"
        queue_name             = "reservation-events"
        schedule_group_name    = "stg-reservation"
      }
    }
  }

  assert {
    condition = (
      !contains(keys(aws_cloudwatch_metric_alarm.metric), "test-queue-reservation-events-age")
      && contains(keys(aws_cloudwatch_metric_alarm.metric), "test-queue-notification-events-age")
      && contains(keys(aws_cloudwatch_metric_alarm.metric), "test-queue-reservation-events-dlq-messages")
      && contains(keys(aws_cloudwatch_metric_alarm.metric), "test-queue-reservation-jobs-undelivered-messages")
    )
    error_message = "The age of the queue of a job is left out, while the other queues and every dead-letter queue keep their alarms."
  }
}

run "an_environment_without_subscribers_has_the_topic_alone" {
  command = plan

  assert {
    condition     = length(aws_sns_topic_subscription.subscribers) == 0 && aws_sns_topic.alarms.name == "test-alarms"
    error_message = "Without subscribers, the topic exists, and nobody is told."
  }
}

run "each_subscriber_subscribes" {
  command = plan

  variables {
    subscribers = [
      { protocol = "email", endpoint = "team@example.com" },
      { protocol = "https", endpoint = "https://hooks.example.com/alarms" },
    ]
  }

  assert {
    condition = {
      for subscription in aws_sns_topic_subscription.subscribers : subscription.protocol => subscription.endpoint
      } == {
      email = "team@example.com"
      https = "https://hooks.example.com/alarms"
    }
    error_message = "Each subscriber of env.hcl is a subscription of the topic."
  }
}

run "a_subscriber_has_a_protocol_of_sns" {
  command = plan

  variables {
    subscribers = [{ protocol = "slack", endpoint = "#alarms" }]
  }

  expect_failures = [var.subscribers]
}

run "provisioned_instances_have_no_alarm_on_capacity" {
  command = plan

  variables {
    database = {
      instance_identifiers = ["test-1", "test-2"]
      serverless           = false
    }
  }

  assert {
    condition = (
      length([for name in keys(aws_cloudwatch_metric_alarm.metric) : name if endswith(name, "-capacity")]) == 0
      && contains(keys(aws_cloudwatch_metric_alarm.metric), "test-database-2-cpu")
      && contains(keys(aws_cloudwatch_metric_alarm.metric), "test-database-2-connections")
    )
    error_message = "Only Aurora Serverless v2 has a maximum capacity; every instance has its CPU and its connections watched."
  }
}

run "the_thresholds_change_the_alarms" {
  command = plan

  variables {
    thresholds = {
      server_errors_percent = 2
      missing_tasks_minutes = 20
      outbox_age_seconds    = 60
      database_connections  = 1500
    }
  }

  assert {
    condition = (
      aws_cloudwatch_metric_alarm.math["test-web-server-errors"].threshold == 2
      && aws_cloudwatch_metric_alarm.math["test-service-web-tasks"].evaluation_periods == 4
      && aws_cloudwatch_metric_alarm.metric["test-database-1-connections"].threshold == 1500
      && aws_cloudwatch_metric_alarm.metric["test-database-1-cpu"].threshold == 90
      && endswith(aws_cloudwatch_metric_alarm.promql["test-outbox-reservation-relay-age"].evaluation_criteria[0].promql_criteria[0].query, "> 60")
    )
    error_message = "A threshold that the unit sets replaces its default, and the others keep theirs."
  }
}

run "the_minutes_of_missing_tasks_are_periods_of_five" {
  command = plan

  variables {
    thresholds = {
      missing_tasks_minutes = 7
    }
  }

  expect_failures = [var.thresholds]
}

# The dashboard shows the site, the tasks, the queues, the outboxes, the
# database, and the request duration, the last two with PromQL.
run "the_dashboard_shows_the_environment" {
  command = plan

  assert {
    condition = [for widget in jsondecode(aws_cloudwatch_dashboard.this.dashboard_body).widgets : widget.properties.title] == [
      "Alarms",
      "Requests and 5xx of the site, a minute",
      "Running and wanted tasks of each service",
      "Request duration of each service, 99th percentile over five minutes",
      "Messages of the queues",
      "Age of the oldest event in each outbox, seconds",
      "CPU and capacity of the database, percent",
      "Connections to the database",
    ]
    error_message = "The dashboard has a widget for the alarms, the site, the tasks, the request duration, the queues, the outboxes, and the database."
  }

  assert {
    condition = alltrue([
      for widget in jsondecode(aws_cloudwatch_dashboard.this.dashboard_body).widgets :
      alltrue([for query in widget.properties.data.queries : query.language == "PromQL" && query.type == "cloudwatch-metrics"])
      if widget.type == "chart"
    ])
    error_message = "A widget of type chart runs PromQL on the metrics that arrive over OTLP."
  }

  assert {
    condition     = length(jsondecode(aws_cloudwatch_dashboard.this.dashboard_body).widgets[0].properties.alarms) == 21
    error_message = "The widget of the alarms lists every alarm."
  }
}

# After make init removes the sample contexts, web and the database remain.
run "a_system_without_contexts" {
  command = plan

  variables {
    services      = ["web"]
    subscriptions = {}
    relays        = []
  }

  assert {
    condition = (
      length(aws_cloudwatch_metric_alarm.promql) == 0
      && keys(aws_cloudwatch_metric_alarm.math) == ["test-service-web-tasks", "test-web-server-errors"]
      && length([for name in keys(aws_cloudwatch_metric_alarm.metric) : name if strcontains(name, "-queue-") || strcontains(name, "-rule-")]) == 3
      && length(jsondecode(aws_cloudwatch_dashboard.this.dashboard_body).widgets) == 6
    )
    error_message = "Without a context, the site, its tasks, the database, and the target of the rule of a failed deployment are watched, and the dashboard leaves out the queues and the outboxes."
  }
}
