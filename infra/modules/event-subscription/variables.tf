variable "name" {
  description = "The name of the consuming context, such as `notification`. The queue is named after it with the suffix `-events`, its dead-letter queue with the suffix `-events-dlq`, and the queue of the events that the bus could not deliver with the suffix `-events-undelivered`."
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

variable "retry_maximum_event_age_seconds" {
  description = "For how long, in seconds, the bus tries again to deliver an event to the queue before it gives up and keeps the event in the queue of the undelivered events: from 60 to 86400. The default is the longest that EventBridge allows, a day. The errors that a retry cures are those of SQS itself, such as throttling or a fault of the service, and the queue of the undelivered events is in SQS too, so a shorter time would give up during an outage in which that queue refuses the event as well. An error that no retry cures, such as a policy of the queue that refuses the rule, or a queue that is gone, skips the retries, and the event goes to that queue at once."
  type        = number
  default     = 86400
  nullable    = false

  validation {
    condition     = var.retry_maximum_event_age_seconds >= 60 && var.retry_maximum_event_age_seconds <= 86400 && floor(var.retry_maximum_event_age_seconds) == var.retry_maximum_event_age_seconds
    error_message = "EventBridge tries again for a whole number of seconds, from 60 to 86400."
  }
}

variable "retry_maximum_attempts" {
  description = "How often, at most, the bus tries again to deliver an event to the queue, from 0 to 185: it stops at this number or at `retry_maximum_event_age_seconds`, whichever comes first. The default is the most that EventBridge allows. With the default age, the policy is the one that EventBridge applies to a target that names none: tries for a day, 185 at most, with an exponential back-off and jitter (EventBridge, \"How EventBridge retries delivering events\", read on 2026-12-21). It is spelled out, so that a change of the defaults of AWS changes nothing here."
  type        = number
  default     = 185
  nullable    = false

  validation {
    condition     = var.retry_maximum_attempts >= 0 && var.retry_maximum_attempts <= 185 && floor(var.retry_maximum_attempts) == var.retry_maximum_attempts
    error_message = "EventBridge tries again a whole number of times, from 0 to 185."
  }
}

variable "retention_days" {
  description = "For how many days the consumer keeps what it receives, such as the number that its AsyncAPI document declares for personal data (TPL-0031). The queue and both dead-letter queues keep a message for that long, and for 14 days at most, the longest that SQS allows."
  type        = number
  default     = 14
  nullable    = false

  validation {
    condition     = var.retention_days >= 1 && floor(var.retention_days) == var.retention_days
    error_message = "The retention is a whole number of days, 1 or more."
  }
}
