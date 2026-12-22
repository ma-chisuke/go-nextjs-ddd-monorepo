output "api_url" {
  description = "The URL at which the other services call the API of the context, such as `http://reservation:8080`, through ECS Service Connect; null when the context has no API."
  value       = var.api == null ? null : "http://${var.name}:${local.port}"
}

output "security_group_id" {
  description = "The ID of the security group of the context, which its tasks join besides the group of the services. The unit of each caller of the API of the context passes it in `calls`, so that the group accepts the calls of that caller (TPL-0033). A rule that only this context needs, such as one to a service outside AWS, belongs here."
  value       = aws_security_group.this.id
}

output "task_role_arn" {
  description = "The ARN of the role with which the processes of the context call AWS."
  value       = aws_iam_role.task.arn
}

output "service_names" {
  description = "The names of the ECS services of the context: `<name>` for the API, and `<name>-<key>` for each worker. A job of the way task has no service: its schedule starts each of its tasks."
  value       = sort([for service in aws_ecs_service.this : service.name])
}

output "log_group_name" {
  description = "The name of the CloudWatch log group of every process of the context, such as `/stg/reservation`."
  value       = aws_cloudwatch_log_group.this.name
}

output "events_queue_url" {
  description = "The URL of the queue of the events that the context consumes, which its processes get as EVENTS_QUEUE_URL; null without a subscription."
  value       = one(module.subscription[*].queue_url)
}

output "subscription" {
  description = "What an alarm watches of the subscription of the context (infra/modules/monitoring): the names of its queue, of its dead-letter queue, of the queue of the events that the bus could not deliver, and of its rule on the bus; null without a subscription."
  value = var.subscription == null ? null : {
    queue_name             = module.subscription[0].queue_name
    dead_letter_queue_name = module.subscription[0].dead_letter_queue_name
    undelivered_queue_name = module.subscription[0].undelivered_queue_name
    rule_name              = module.subscription[0].rule_name
  }
}

output "jobs" {
  description = "What the alarms watch of the jobs of the context (infra/modules/monitoring): the name of the dead-letter queue of their schedules, which holds the invocations that Scheduler could not hand over, and the name of their schedule group; the name of the queue to which the jobs of the way queue send, null without such a job; and the families of the task definitions of the jobs of the way task, whose tasks that fail the rule of the failed jobs sends to the topic of the alarms, empty without such a job. Null for a context without jobs."
  value = length(module.jobs) == 0 ? null : {
    undelivered_queue_name = module.jobs[0].undelivered_queue_name
    queue_name             = anytrue([for job in values(var.jobs) : job.way == "queue"]) ? module.subscription[0].queue_name : null
    schedule_group_name    = module.jobs[0].schedule_group_name
    task_families          = sort([for name in keys(local.task_jobs) : aws_ecs_task_definition.this["${var.name}-job-${name}"].family])
  }
}

output "relays" {
  description = "The names of the ECS services that relay the outbox of the context to the bus: the workers whose command is `relay`, when the context publishes events. Each reports the gauge `outbox.oldest_event.age` under the name of its service, `<name>-relay`, as backend/cmd names the process, for the alarms on the outbox (infra/modules/monitoring, TPL-0035)."
  value = sort([
    for service, process in local.processes : service
    if var.publishes_events && try(join(" ", process.command), "") == "relay"
  ])
}
