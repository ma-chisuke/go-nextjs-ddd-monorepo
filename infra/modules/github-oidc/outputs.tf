output "plan_role_arn" {
  description = "The ARN of the read-only role, for the workflow that plans on pull requests."
  value       = aws_iam_role.plan.arn
}

output "deploy_role_arn" {
  description = "The ARN of the role that applies changes, for the workflow that deploys."
  value       = aws_iam_role.deploy.arn
}

output "plan_subject" {
  description = "The subject that a token must have to assume the read-only role."
  value       = local.plan_subject
}

output "deploy_subject" {
  description = "The subject that a token must have to assume the role that applies changes."
  value       = local.deploy_subject
}

output "smoke_role_arn" {
  description = "The ARN of the role of the smoke test, for the job of the workflow that runs it; null without `smoke_environment`."
  value       = one(aws_iam_role.smoke[*].arn)
}

output "smoke_subject" {
  description = "The subject that a token must have to assume the role of the smoke test; null without `smoke_environment`."
  value       = local.smoke_subject
}
