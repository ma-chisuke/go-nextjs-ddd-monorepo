output "url" {
  description = "The address of the site."
  value       = "https://${var.domain_name}"
}

output "load_balancer_dns_name" {
  description = "The DNS name of the load balancer, which the record of the domain name points at."
  value       = aws_lb.this.dns_name
}

output "security_group_id" {
  description = "The ID of the security group of the tasks, from which the APIs of `calls` accept port 8080."
  value       = aws_security_group.tasks.id
}

output "service_name" {
  description = "The name of the ECS service."
  value       = aws_ecs_service.this.name
}

output "load_balancer_arn_suffix" {
  description = "The last part of the ARN of the load balancer, such as `app/stg-web/0123456789abcdef`: the dimension `LoadBalancer` of its metrics in CloudWatch, for the alarms (infra/modules/monitoring)."
  value       = aws_lb.this.arn_suffix
}

output "target_group_arn_suffix" {
  description = "The last part of the ARN of the target group of the web tasks, such as `targetgroup/stg-web/0123456789abcdef`: the dimension `TargetGroup` of its metrics in CloudWatch, for the alarms (infra/modules/monitoring)."
  value       = aws_lb_target_group.this.arn_suffix
}

output "access_log_bucket_name" {
  description = "The name of the bucket that holds the access log of the load balancer, under `AWSLogs/<account>/elasticloadbalancing/<region>/<yyyy>/<mm>/<dd>/` (docs/guides/observe.md)."
  value       = aws_s3_bucket.access_log.bucket
}
