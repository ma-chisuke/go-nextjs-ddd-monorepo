output "name" {
  description = "The name of the event bus."
  value       = aws_cloudwatch_event_bus.this.name
}

output "arn" {
  description = "The ARN of the event bus."
  value       = aws_cloudwatch_event_bus.this.arn
}

output "archive_name" {
  description = "The name of the archive of the bus, for a replay; null without an archive."
  value       = one(aws_cloudwatch_event_archive.this[*].name)
}

output "archive_arn" {
  description = "The ARN of the archive of the bus, the source of a replay; null without an archive."
  value       = one(aws_cloudwatch_event_archive.this[*].arn)
}
