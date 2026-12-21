# The event bus that carries the integration events of every bounded context
# (TPL-0013). A publishing context puts its events on the bus, and each
# consuming context adds a rule of its own (the module event-subscription), so
# the publisher does not know its consumers.
#
# The archive keeps every event on the bus for archive_retention_days, so
# that a person can send the events again: those that a rule lost, or those
# that a consumer needs once more (docs/guides/redeliver-events.md,
# TPL-0035). A replay goes back to this bus alone, to every rule or to the
# rules that the person names, and a consumer handles a replayed event as
# any other: its inbox skips an event that it has handled already (TPL-0031).

resource "aws_cloudwatch_event_bus" "this" {
  name = var.name
}

# No pattern: every event of the bus. EventBridge adds a rule of its own to
# the bus, Events-Archive-<name>, that leaves out the replayed events, so a
# replay does not archive an event twice (EventBridge, "Archiving and
# replaying events", read on 2026-12-21). The archive is encrypted with a key
# that AWS owns, as the bus is, and the queues with keys of SQS: a key of the
# account would cost a monthly fee and its requests, and need a policy that
# lets EventBridge use it, for no reader that the policies of EventBridge do
# not already keep out (EventBridge, "Encrypting archives", read on
# 2026-12-21).
resource "aws_cloudwatch_event_archive" "this" {
  count = var.archive_retention_days == null ? 0 : 1

  name             = var.name
  description      = "Every event of the bus ${var.name}, for a replay (docs/guides/redeliver-events.md)."
  event_source_arn = aws_cloudwatch_event_bus.this.arn
  retention_days   = var.archive_retention_days
}
