variable "name" {
  description = "The name of the consuming context, such as `notification`. The queue is named after it with the suffix `-events`, and its dead-letter queue with the suffix `-events-dlq`."
  type        = string
}

variable "event_bus_name" {
  description = "The name of the event bus that carries the events."
  type        = string
}

variable "sources" {
  description = "The sources of the events to receive: the CloudEvents `source` of each publishing context, such as `/contexts/reservation`."
  type        = list(string)
}

variable "event_types" {
  description = "The types of the events to receive: the CloudEvents `type` of each event, such as `reservation.ReservationConfirmed.v1`."
  type        = list(string)
}

variable "max_receive_count" {
  description = "How often the queue shows a message to the consumer before it moves the message to the dead-letter queue."
  type        = number
  default     = 5
}

variable "visibility_timeout_seconds" {
  description = "How long a received message stays hidden from other receives. It must exceed the time that the consumer gives the handling of one event (25 seconds by default, in `backend/internal/platform/awsevents`), or the event comes again while it is still being handled."
  type        = number
  default     = 60
}

variable "retention_days" {
  description = "For how many days the consumer keeps what it receives, such as the number that its AsyncAPI document declares for personal data (TPL-0031). The queue and its dead-letter queue keep a message for that long, and for 14 days at most, the longest that SQS allows."
  type        = number
  default     = 14
  nullable    = false

  validation {
    condition     = var.retention_days >= 1 && floor(var.retention_days) == var.retention_days
    error_message = "The retention is a whole number of days, 1 or more."
  }
}
