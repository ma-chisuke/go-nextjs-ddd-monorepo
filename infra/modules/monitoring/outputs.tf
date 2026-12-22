output "topic_arn" {
  description = "The ARN of the SNS topic that every alarm, the rule of a failed deployment, and the rule of the failed jobs notify, on ALARM and on OK. Subscribe to it in env.hcl; another notification, such as a chat or a pager, subscribes here too (docs/guides/alarms.md)."
  value       = aws_sns_topic.alarms.arn
}

output "alarm_names" {
  description = "The names of every alarm of the environment, each starting with the environment."
  value       = sort(concat(keys(local.metric_alarms), keys(local.math_alarms), keys(local.promql_alarms)))
}

output "dashboard_name" {
  description = "The name of the dashboard of the environment in CloudWatch: the name of the environment."
  value       = aws_cloudwatch_dashboard.this.dashboard_name
}
