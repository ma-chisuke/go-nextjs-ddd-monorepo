# What prd is: an AWS account of its own, sized for its load and spread over
# the zones (TPL-0015, TPL-0016). stg/env.hcl has the same keys with other
# values.

locals {
  name = "prd"

  # Replace the placeholders with your account, domain name, and hosted zone
  # before the first apply (docs/guides/deploy.md).
  account_id     = "222222222222"
  region         = "ap-northeast-1"
  domain_name    = "example.com"
  hosted_zone_id = "Z0000000000000PRD000"

  availability_zones = ["ap-northeast-1a", "ap-northeast-1c", "ap-northeast-1d"]

  # One NAT gateway, which every zone shares, for the web tasks: they sign a
  # person in at Amazon Cognito, which the internet alone reaches (TPL-0030).
  # It is charged by the hour, also while no task runs; per-zone keeps the
  # sign-in when the zone of the gateway fails, for a gateway in each zone.
  nat_gateways = "single"

  # An interface of each endpoint in every zone, so the loss of a zone does
  # not cut the tasks of the other zones off from AWS.
  interface_endpoints_in_every_zone = true

  # Provisioned instances for a steady load: a writer and a reader in
  # another zone. Aurora Serverless v2 with a minimum above zero is the
  # other choice; the module takes either (infra/modules/database).
  database_capacity = {
    provisioned = {
      instance_class = "db.r8g.large"
    }
  }
  database_instance_count = 2

  # Whether the database, the load balancer, and the user pool refuse to be
  # deleted.
  deletion_protection = true

  # Whether the workflow runs a smoke test in this environment after a
  # deployment (TPL-0035): never in prd. The test makes a user, and its
  # scenarios make what a person makes; `make smoke-deployed` refuses prd
  # whatever this says, and without it no role of the test exists here.
  smoke_test = false

  # How many tasks each service runs.
  desired_count = 2

  # No working hours: the services run all the time (TPL-0034).
  working_hours = null

  # The share of the traces that the processes keep, from 0 to 1 (TPL-0035):
  # a tenth. X-Ray stores the spans as log events in the log group of each
  # service, charged as logs by the GB (0.76 USD in Asia Pacific (Tokyo) in
  # December 2026). A request of a page makes a trace of ten spans or so, of
  # about 1 KB each, so all the traces of a million requests cost about 8 USD,
  # and a tenth of them 0.8. A tenth still shows the latency of each route
  # and the shape of its errors, and the metrics count every request. Every
  # line of the log carries its trace_id whether the trace was kept or not,
  # so the lines of an id that a person quotes are always there, and its
  # spans in one case of ten. Raise it while the traffic is small, or for a
  # while to look into a fault (docs/guides/observe.md). A process keeps a
  # trace that starts in it at this ratio, and follows its caller for the
  # others, so a trace is whole or absent.
  trace_sampling_ratio = 0.1

  # For how many days the archive of the event bus keeps each event, for a
  # replay (docs/guides/redeliver-events.md): seven. EventBridge tries to
  # deliver an event for a day before a rule loses it, and the alarm on a
  # lost event fires within minutes; a week leaves the rest of the week to
  # replay it. It stays below the 14 days for which Notification keeps the
  # address of an organizer and the record of each event that it handled
  # (contracts/events/notification.asyncapi.yaml), for two reasons: the
  # events carry that address, and an event older than the record of it
  # would send its mail again when replayed.
  event_archive_retention_days = 7

  # For how many days the bucket keeps the access log of the load balancer
  # (docs/guides/observe.md): 30, as long as CloudWatch Logs keeps the log of
  # the web server, so that a request in the one is in the other. The log
  # holds the address of every client, and the code of each sign-in in the
  # URL of /auth/callback, so it is kept no longer than it is used.
  access_log_retention_days = 30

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
  mail_from     = "Room booking <rooms@example.com>"
  mail_identity = "example.com"
  # init:remove:end
}
