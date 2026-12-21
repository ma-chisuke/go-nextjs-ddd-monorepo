output "queue_url" {
  description = "The URL of the queue. The worker of the consuming context gets it as EVENTS_QUEUE_URL."
  value       = aws_sqs_queue.this.url
}

output "queue_arn" {
  description = "The ARN of the queue, for the policy of the role that reads it."
  value       = aws_sqs_queue.this.arn
}

output "dead_letter_queue_url" {
  description = "The URL of the dead-letter queue, which holds the events that the consumer gave up on."
  value       = aws_sqs_queue.dead_letter.url
}

output "dead_letter_queue_arn" {
  description = "The ARN of the dead-letter queue, for an alarm on messages that arrive there."
  value       = aws_sqs_queue.dead_letter.arn
}

output "queue_name" {
  description = "The name of the queue, `<name>-events`, for an alarm on the age of its oldest message (infra/modules/monitoring)."
  value       = aws_sqs_queue.this.name
}

output "dead_letter_queue_name" {
  description = "The name of the dead-letter queue, `<name>-events-dlq`, for an alarm on an event that the consumer gave up on (infra/modules/monitoring)."
  value       = aws_sqs_queue.dead_letter.name
}

output "undelivered_queue_url" {
  description = "The URL of the queue of the events that the bus could not deliver to the queue: the dead-letter queue of the target of the rule."
  value       = aws_sqs_queue.undelivered.url
}

output "undelivered_queue_arn" {
  description = "The ARN of the queue of the events that the bus could not deliver to the queue."
  value       = aws_sqs_queue.undelivered.arn
}

output "undelivered_queue_name" {
  description = "The name of the queue of the events that the bus could not deliver to the queue, `<name>-events-undelivered`, for an alarm on an event that arrives there (infra/modules/monitoring)."
  value       = aws_sqs_queue.undelivered.name
}

output "rule_name" {
  description = "The name of the rule on the bus that selects the events into the queue, for an alarm on the events that it could neither deliver nor keep (infra/modules/monitoring)."
  value       = aws_cloudwatch_event_rule.this.name
}
