# Send events again

An event can fail to take effect in two places, and each place keeps it in a queue of its own (TPL-0013, TPL-0035):

| Queue | What it holds | Who put it there |
|---|---|---|
| `<context>-events-dlq` | An event that the worker of the context received and failed to handle `max_receive_count` times, five by default | SQS, by the redrive policy of the queue of the context |
| `<context>-events-undelivered` | An event that the bus could not deliver to the queue of the context: after the retries of the target, or at once for an error that no retry cures | EventBridge, as the dead-letter queue of the target of the rule |

A third queue, `<environment>-deployment-failed-undelivered`, holds the notifications of a failed deployment that the topic of the alarms refused.
The archive of the bus, `contexts`, holds every event of the bus for `event_archive_retention_days` of `env.hcl`: 3 days in stg, 7 in prd.
An event that a rule could neither deliver nor keep is in the archive alone.

The alarms of each queue name the heading of [Alarms](alarms.md) that sent you here.
This guide repairs: it reads why a message is there, sends it back, and replays from the archive.
Fix the cause first: a message that goes back before the cause is gone comes back to the same queue.

## What a consumer does with an event that comes again

A consumer records the fact id of every event that it handles in its inbox, in the transaction of its use case, and skips an event whose fact id is there already (TPL-0031).
An event that comes again is therefore safe while its record is in the inbox: the worker deletes the message and does nothing else.
That holds for every way below, because each one hands the consumer the envelope that the publisher wrote, with its fact id.

What the inbox does not cover:

- **A record that is gone.** A consumer may delete its records after a while. Notification deletes the record of a mail after 14 days, the retention of the address of the organizer (`contracts/events/notification.asyncapi.yaml`), so an event older than that sends its mail again. The archive of prd keeps an event for 7 days, so a replay from it stays within the records; a message that waits in a dead-letter queue is deleted by SQS before 14 days, counted from when the event was first sent.
- **An event that never took effect.** An event that its consumer never handled takes effect when it comes, however late: Notification sends a mail of a reservation that has changed since. A consumer that keeps state drops an event whose sequence is lower than the one that it holds (TPL-0031); Notification keeps none, so read what the events say before you send them. Reservation keeps the retirements of rooms without a sequence, because a room is retired once: a `RoomRetired` that comes late cancels every confirmed reservation of the room that ends after the retirement, whatever the clock says, also one that has ended since, and Notification mails the organizer of each.
- **An effect outside the database.** A task that stops between its mail and its commit sends the mail again when the event comes again. This holds for every delivery, not only for a repair.

A consumer cannot tell an event that comes again from the first delivery: the queue receives the envelope alone, and the field `replay-name` that EventBridge adds to a replayed event stays outside it.

## Read why a message is there

Read the messages without hiding them from the next reader, with a visibility timeout of 0:

```sh
aws sqs receive-message --queue-url <url of the queue> \
  --visibility-timeout 0 --max-number-of-messages 10 \
  --attribute-names All --message-attribute-names All
```

`aws sqs get-queue-url --queue-name <name>` gives the URL of a queue from its name.

- **In `<context>-events-dlq`**, the body is the envelope, and the attribute `ApproximateReceiveCount` says how often the worker received it. The log group of the context, `/<environment>/<context>`, holds the line `an event was not handled and comes again` with the error of each attempt: search it for the `id` of the envelope in the field `event_id`, or for its `factid` in `fact_id`.
- **In `<context>-events-undelivered`**, EventBridge adds the message attributes `RULE_ARN`, `TARGET_ARN`, `ERROR_CODE`, `ERROR_MESSAGE`, and, after retries, `EXHAUSTED_RETRY_CONDITION` and `RETRY_ATTEMPTS` (EventBridge, "Using dead-letter queues to process undelivered events", read on 2026-12-21). `NO_PERMISSIONS` means that the policy of the queue refuses the rule, and `NO_RESOURCE` that the queue is gone; neither is retried. `THROTTLING` and `INTERNAL_ERROR` came after a day of retries. AWS does not document the body. AWS Emulator puts there what the target would have received, the envelope after the input path `$.detail`; the first apply of stg shows what AWS puts there ([Deploy](deploy.md#what-the-first-apply-must-confirm)).

## Move the messages back

### From the dead-letter queue of a consumer

SQS moves the messages of a dead-letter queue back to the queue that they came from, and the worker handles them again:

```sh
aws sqs start-message-move-task --source-arn <arn of <context>-events-dlq>
aws sqs list-message-move-tasks --source-arn <arn of <context>-events-dlq>
```

The second command shows the progress, and `ApproximateNumberOfMessagesMoved` once it has finished.
A message keeps its body, and SQS counts its retention anew.
To drop a message instead, because its event is no longer to take effect, delete it with `aws sqs delete-message` and the receipt handle of a receive.

### From the queue of the undelivered events

SQS moves messages back only from the dead-letter queue of another queue of SQS (SQS, "StartMessageMoveTask", read on 2026-12-21), and `<context>-events-undelivered` is the dead-letter queue of a rule.
Two ways send its events again.

- **Replay them from the archive, to the one rule.** Take the time of the oldest and of the newest message in the queue, the attribute `SentTimestamp` in milliseconds, and replay that window to the rule of the subscription, as [Replay from the archive](#replay-from-the-archive) shows. The archive holds the events as the publisher put them on the bus, so the body of a message does not matter. The window also holds the events that the rule did deliver, and the inbox skips those. Then purge the queue: `aws sqs purge-queue --queue-url <url>`.
- **Send the bodies to the queue of the context by hand**, when the archive no longer holds the window. Check the body first: an envelope has a field `specversion`, an event of EventBridge a field `detail-type` and the envelope in `detail`. This loop sends the envelope of each message to the queue, and deletes the message once SQS has taken it:

  ```sh
  from=<url of <context>-events-undelivered>
  to=<url of <context>-events>
  while message=$(aws sqs receive-message --queue-url "$from" --visibility-timeout 60 \
    --output json | jq -ce '.Messages[0]'); do
    aws sqs send-message --queue-url "$to" \
      --message-body "$(jq -r '.Body | fromjson | if has("detail-type") then .detail else . end | tojson' <<< "$message")" \
      > /dev/null
    aws sqs delete-message --queue-url "$from" --receipt-handle "$(jq -r .ReceiptHandle <<< "$message")"
  done
  ```

### From the queue of the notifications of a failed deployment

A message in `<environment>-deployment-failed-undelivered` is the event of ECS about a deployment that failed. Read it, as [A deployment failed](alarms.md#a-deployment-failed) does with a notification, fix the policy of the topic or of its key, then purge the queue. Nothing reads it again, so there is nothing to send back.

## Replay from the archive

A replay sends the events of the archive whose time falls in a window back to the bus, to every rule of the bus or to the rules that you name (EventBridge, "Archiving and replaying events" and "StartReplay", read on 2026-12-21).

- It sends them to the bus of the archive, `contexts`, and nowhere else.
- EventBridge sends the events of the window minute by minute, by their time, and in no set order within a minute.
- An event can reach the archive some minutes after it reached the bus, so let a window end ten minutes or more before the replay starts.
- A replayed event carries the field `replay-name`, and the rule of the archive leaves it out, so a replay does not archive an event twice.
- An account runs ten replays at once at most, and EventBridge deletes the record of a replay after 90 days.
- A replayed event costs what a new event of the bus costs, 1 USD for each million events in Asia Pacific (Tokyo) in December 2026 ([Amazon EventBridge pricing](https://aws.amazon.com/eventbridge/pricing/)).

Name the rule of the subscription that needs the events, so that the other consumers do not receive them again:

```sh
region=ap-northeast-1
archive=$(aws events describe-archive --region "$region" --archive-name contexts --query ArchiveArn --output text)
bus=$(aws events describe-event-bus --region "$region" --name contexts --query Arn --output text)
rule=$(aws events describe-rule --region "$region" --event-bus-name contexts --name <context>-events --query Arn --output text)
aws events start-replay --region "$region" --replay-name <context>-$(date -u +%Y%m%d%H%M) \
  --event-source-arn "$archive" \
  --event-start-time 2026-12-21T09:00:00Z --event-end-time 2026-12-21T10:00:00Z \
  --destination "{\"Arn\": \"$bus\", \"FilterArns\": [\"$rule\"]}"
aws events describe-replay --region "$region" --replay-name <the name above>
```

`describe-replay` shows the state of the replay, from `STARTING` and `RUNNING` to `COMPLETED`, or `FAILED` with a reason.
Without `FilterArns`, every rule of the bus receives the events again.

To look at the events of a window before you replay them, read the log of the publisher: the relay writes the line `an event was published` for every event, with its `event_id`, `event_type`, and `fact_id`. The archive itself gives no list of its events.

## After a repair

- The queue that you emptied stays empty, and its alarms go back to `OK`:

  ```sh
  aws sqs get-queue-attributes --queue-url <url> \
    --attribute-names ApproximateNumberOfMessages ApproximateNumberOfMessagesNotVisible
  ```

- The dead-letter queue of the consumer takes none of the events that you sent: an event that comes back there means that its cause is still there.
- The log of the worker shows the line `an event was handled` for each event that you sent, also for one that its inbox skipped.
- The effect happened once: in the samples, the organizer got one mail for each event that had none, and no second mail for an event that had one, and the reservations of a room whose `RoomRetired` you sent were cancelled once, each with one mail.
- After a replay, `describe-replay` says `COMPLETED`, and `MatchedEvents` and `Invocations` of the rule in CloudWatch rose by the number of events of the window.
