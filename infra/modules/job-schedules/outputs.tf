output "schedule_group_name" {
  description = "The name of the schedule group that holds the schedule of each job of the context: `<environment>-<name>`."
  value       = aws_scheduler_schedule_group.this.name
}

output "schedule_names" {
  description = "The name of the schedule of each job, by the name of the job: the name of the job, in the schedule group of the context."
  value       = { for job, schedule in aws_scheduler_schedule.this : job => schedule.name }
}

output "undelivered_queue_name" {
  description = "The name of the dead-letter queue of the schedules, `<name>-jobs-undelivered`, which holds the invocations that Scheduler could not hand to the queue of the context: an alarm watches it (infra/modules/monitoring)."
  value       = aws_sqs_queue.undelivered.name
}

output "undelivered_queue_arn" {
  description = "The ARN of the dead-letter queue of the schedules."
  value       = aws_sqs_queue.undelivered.arn
}

output "role_arn" {
  description = "The ARN of the role with which Scheduler sends the invocations of the jobs, and starts their tasks."
  value       = aws_iam_role.scheduler.arn
}

output "schedules" {
  description = "The schedule of each job, by the name of the job, as the module gives it to Scheduler: its expression and time zone, its target and role, its retry policy, and its dead-letter queue, and for a job of the way task the task that it starts: its task definition, launch type, subnets, security groups, and whether it gets a public address. The tests of infra/modules/context-service read it, and a person reads it in a plan."
  value = {
    for job, schedule in aws_scheduler_schedule.this : job => {
      way                             = var.jobs[job].way
      group_name                      = schedule.group_name
      expression                      = schedule.schedule_expression
      time_zone                       = schedule.schedule_expression_timezone
      target_arn                      = schedule.target[0].arn
      role_arn                        = schedule.target[0].role_arn
      retry_maximum_event_age_seconds = schedule.target[0].retry_policy[0].maximum_event_age_in_seconds
      retry_maximum_attempts          = schedule.target[0].retry_policy[0].maximum_retry_attempts
      dead_letter_arn                 = schedule.target[0].dead_letter_config[0].arn
      task = length(schedule.target[0].ecs_parameters) == 0 ? null : {
        task_definition_arn = schedule.target[0].ecs_parameters[0].task_definition_arn
        launch_type         = schedule.target[0].ecs_parameters[0].launch_type
        task_count          = schedule.target[0].ecs_parameters[0].task_count
        subnet_ids          = sort(schedule.target[0].ecs_parameters[0].network_configuration[0].subnets)
        security_group_ids  = sort(schedule.target[0].ecs_parameters[0].network_configuration[0].security_groups)
        assign_public_ip    = schedule.target[0].ecs_parameters[0].network_configuration[0].assign_public_ip
      }
    }
  }
}

output "role_statements" {
  description = "The statements of the policy of the role with which Scheduler acts, with their conditions: `sqs:SendMessage` on the queue of the context for the jobs of the way queue; `ecs:RunTask` on the task definitions of the jobs of the way task on the cluster, `ecs:TagResource` on the tasks that it starts, and `iam:PassRole` on the roles of those tasks, for ECS; and `sqs:SendMessage` on the dead-letter queue of the schedules. The tests of infra/modules/context-service read it."
  value       = local.scheduler_statements
}
