# What stg is: an AWS account of its own, small, and cheap while idle: no
# task runs outside its working hours, so the database pauses then, and each
# endpoint has one network interface (TPL-0015, TPL-0016, TPL-0034). The NAT
# gateway, the load balancer, and the endpoints are charged by the hour all
# the same (docs/guides/deploy.md). prd/env.hcl has the same keys with other
# values.

locals {
  name = "stg"

  # Replace the placeholders with your account, domain name, and hosted zone
  # before the first apply (docs/guides/deploy.md).
  account_id     = "111111111111"
  region         = "ap-northeast-1"
  domain_name    = "stg.example.com"
  hosted_zone_id = "Z0000000000000STG000"

  availability_zones = ["ap-northeast-1a", "ap-northeast-1c"]

  # One NAT gateway, which every zone shares, for the web tasks: they sign a
  # person in at Amazon Cognito, which the internet alone reaches (TPL-0030).
  # It is charged by the hour, also while no task runs; per-zone keeps the
  # sign-in when the zone of the gateway fails, for a gateway in each zone.
  nat_gateways = "single"

  # One network interface for each endpoint: cheaper, and gone with its zone.
  interface_endpoints_in_every_zone = false

  # Aurora Serverless v2 that pauses when nobody is connected.
  database_capacity = {
    serverless = {
      min_acu = 0
      max_acu = 2
    }
  }
  database_instance_count = 1

  # Whether the database, the load balancer, and the user pool refuse to be
  # deleted.
  deletion_protection = false

  # Whether the workflow runs a smoke test in this environment after a
  # deployment (TPL-0035, docs/guides/deploy.md). The test makes a user, and
  # its scenarios make what a person makes, so it is for an environment whose
  # data are those of tests. With it, the unit `ci` creates the role
  # `github-smoke` for the jobs of the GitHub Environment `stg-smoke`.
  smoke_test = true

  # How many tasks each service runs.
  desired_count = 1

  # The working hours (TPL-0034): outside them every service runs no task,
  # and the database pauses five minutes after the last connection closed.
  # Twelve hours on the five working days, from before a team in Japan starts
  # to after it stops, are 60 of the 168 hours of a week, so the tasks and the
  # capacity of the database are charged for about a third of the week. The
  # end stops the services every day, also tasks that a deployment or
  # `make infra-start ENV=stg` started outside the hours. Tokyo has no daylight
  # saving time; in a zone that has it, keep the start and the end out of the
  # hours that the change skips or repeats (docs/guides/deploy.md).
  working_hours = {
    days      = ["MON", "TUE", "WED", "THU", "FRI"]
    start     = "08:00"
    end       = "20:00"
    time_zone = "Asia/Tokyo"
  }

  # The share of the traces that the processes keep, from 0 to 1: all of
  # them, so that the trace of every id that a test quotes is there
  # (TPL-0035). A process keeps a trace that starts in it at this ratio, and
  # follows its caller for the others, so a trace is whole or absent.
  trace_sampling_ratio = 1

  # For how many days the archive of the event bus keeps each event, for a
  # replay (docs/guides/redeliver-events.md): three, so that an event that a
  # rule lost on a Friday can still be replayed on the Monday after. The
  # events of stg are those of tests, and the first apply replays one at
  # once (docs/guides/deploy.md).
  event_archive_retention_days = 3

  # For how many days the bucket keeps the access log of the load balancer
  # (docs/guides/observe.md): a week, to look into the requests of a test or
  # of a deployment. The log holds the address of every client, and the code
  # of each sign-in in the URL of /auth/callback, so it is kept no longer
  # than it is used.
  access_log_retention_days = 7

  # Who receives the notifications of the alarms of the environment: a
  # protocol of Amazon SNS and an endpoint each (infra/modules/monitoring).
  # Without any, the topic and the alarms exist, and nobody is told. A
  # subscription by email waits until its address confirms it, from the mail
  # that SNS sends (docs/guides/alarms.md). For example:
  #   alarm_subscribers = [{ protocol = "email", endpoint = "team@example.com" }]
  alarm_subscribers = []

  # The generations of each key, the first in use (docs/guides/replace-a-key.md).
  key_generations = {
    session = ["1"]
    api_token = {
      # init:remove:begin
      web         = ["1"]
      reservation = ["1"]
      # init:remove:end
    }
  }
  # init:remove:begin

  # The address that the mail of Notification comes from, and the identity
  # that covers it: a domain that is verified in Amazon SES in this account.
  mail_from     = "Room booking <rooms@stg.example.com>"
  mail_identity = "stg.example.com"
  # init:remove:end
}
