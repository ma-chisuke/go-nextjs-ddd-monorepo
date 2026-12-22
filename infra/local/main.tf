# The AWS resources of the local environment (TPL-0017): the event bus, the
# queue of each context that consumes events, and the schedules of the jobs
# that run through such a queue (TPL-0036), in AWS Emulator. They come
# from the modules that the environments in AWS use, so the local queues and
# rules cannot drift from the real ones. `make up` applies this configuration
# every time, because the emulator keeps its state in memory
# (tools/scripts/aws.sh).

provider "aws" {
  region           = "us-east-1"
  custom_ca_bundle = var.ca_bundle

  # The emulator checks no signature and has no account to look up. The
  # credentials are placeholders from the environment (tools/scripts/aws.sh).
  skip_credentials_validation = true
  skip_metadata_api_check     = true

  endpoints {
    eventbridge = var.endpoint
    iam         = var.endpoint
    scheduler   = var.endpoint
    sqs         = var.endpoint
    sts         = var.endpoint
  }
}

module "event_bus" {
  source = "../modules/event-bus"

  name = "contexts"
}
# init:remove:begin

# Notification sends mail to the organizer when a reservation is confirmed,
# rescheduled, or cancelled. `make gen` writes what it subscribes to from
# contracts/events/notification.asyncapi.yaml (TPL-0031), and its unit
# infra/live/_units/contexts/notification.hcl reads the same file.
locals {
  notification = jsondecode(file("${path.module}/../subscriptions/notification.gen.json"))
}

module "notification_events" {
  source = "../modules/event-subscription"

  name           = "notification"
  event_bus_name = module.event_bus.name
  sources        = local.notification.sources
  event_types    = local.notification.event_types
  retention_days = local.notification.retention_days
}

# Reservation cancels the reservations of a room that Facility retires. `make
# gen` writes what it subscribes to from
# contracts/events/reservation.asyncapi.yaml, and its unit
# infra/live/_units/contexts/reservation.hcl reads the same file. The events
# hold no personal data, so the document declares no retention, and the queues
# keep a message for the default of the module.
locals {
  reservation = jsondecode(file("${path.module}/../subscriptions/reservation.gen.json"))
}

module "reservation_events" {
  source = "../modules/event-subscription"

  name           = "reservation"
  event_bus_name = module.event_bus.name
  sources        = local.reservation.sources
  event_types    = local.reservation.event_types
  retention_days = local.reservation.retention_days
}

# The jobs of Reservation of the way queue, from the file that its unit reads
# too. The emulator invokes each schedule at its time, and `make job` puts on
# the queue the message that a schedule holds at once, without waiting for
# its time (docs/guides/run-locally.md). A job of the way task has no
# schedule here, since the emulator runs no task of ECS: `make job` runs the
# mode job of the command in a container of the context instead. The module
# needs one job at least: a context whose jobs all run as tasks has no
# module here.
locals {
  reservation_jobs = {
    for name, job in jsondecode(file("${path.module}/../live/_units/contexts/reservation.jobs.json")).jobs :
    name => { schedule = job.schedule, time_zone = try(job.time_zone, null) }
    if job.way == "queue"
  }
}

module "reservation_jobs" {
  source = "../modules/job-schedules"

  environment = "local"
  name        = "reservation"
  jobs        = local.reservation_jobs
  queue_arn   = module.reservation_events.queue_arn
}
# init:remove:end
