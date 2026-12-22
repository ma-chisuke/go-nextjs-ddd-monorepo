# イベントを送り直す

イベントが効かずに終わる場所は 2 つあり、どちらの場所もイベントを専用のキューに残す（TPL-0013、TPL-0035）。

| キュー | 中身 | 誰が入れたか |
|---|---|---|
| `<context>-events-dlq` | 文脈のワーカーが受け取り、`max_receive_count` 回（既定で 5 回）処理に失敗したイベント | SQS。文脈のキューの再処理ポリシー（redrive policy）による |
| `<context>-events-undelivered` | バスが文脈のキューに届けられなかったイベント。ターゲットの再試行のあとか、再試行で直らないエラーならすぐに入る | EventBridge。ルールのターゲットのデッドレターキューとして |

3 つ目のキュー `<environment>-deployment-failed-undelivered` は、アラームのトピックが拒んだ、デプロイの失敗の通知を持つ。
バスのアーカイブ `contexts` は、バスのすべてのイベントを `env.hcl` の `event_archive_retention_days` のあいだ持つ。stg では 3 日、prd では 7 日である。
ルールが届けることも残すこともできなかったイベントは、アーカイブにしかない。

各キューのアラームは、このガイドへ導いた [アラーム](alarms.ja.md)の見出しを示す。
このガイドは、メッセージがそこにある理由を読み、それを戻し、アーカイブから再生する手順を示す。
先に原因を直す。原因が残ったまま戻したメッセージは、同じキューに戻ってくる。

## もう一度来たイベントを受け取る側はどう扱うか

受け取る側は、処理した各イベントの事実の ID を、ユースケースのトランザクションの中で受信箱に記録する。事実の ID がすでにあるイベントは飛ばす（TPL-0031）。
そのため、もう一度来たイベントは、受信箱に記録が残っている限り安全である。ワーカーはメッセージを削除し、ほかには何もしない。
下のどの方法でもこれが成り立つ。どの方法も、発行側が書いた封筒を事実の ID ごと受け取る側に渡すからである。

受信箱が守らないものは次のとおりである。

- **消えた記録。** 受け取る側は、しばらくすると記録を消すことがある。Notification は、主催者のアドレスの保持期間である 14 日を過ぎたメールの記録を消す（`contracts/events/notification.asyncapi.yaml`）。それより古いイベントは、メールをもう一度送る。prd のアーカイブはイベントを 7 日持つので、そこからの再生は記録の残る範囲に収まる。デッドレターキューで待つメッセージは、イベントが最初に送られてから 14 日以内に SQS が削除する。
- **一度も効かなかったイベント。** 受け取る側が一度も処理しなかったイベントは、どれほど遅れても、来たときに効く。Notification は、その後に変わった予約のメールも送る。状態を持つ受け取る側は、持っている値より `sequence` が小さいイベントを捨てる（TPL-0031）。Notification は状態を持たないので、イベントを送る前に、その中身を読む。Reservation は、部屋の廃止を `sequence` なしで持つ。部屋の廃止は 1 回だけだからである。遅れて来た `RoomRetired` は、廃止の後に終わる、確定したその部屋の予約をすべて取り消す。時計が何を示していても取り消すので、その間に終わった予約も対象になる。Notification は、それぞれの主催者にメールを送る。
- **データベースの外の効果。** メールを送ってからコミットするまでのあいだにタスクが止まると、イベントがもう一度来たときに、メールをもう一度送る。これは修復のときに限らず、どの配信にも当てはまる。

受け取る側は、もう一度来たイベントを最初の配信と見分けられない。キューが受け取るのは封筒だけであり、EventBridge が再生したイベントに足すフィールド `replay-name` は封筒の外にあるからである。

## メッセージがそこにある理由を読む

次に読む人から隠さないように、可視性タイムアウトを 0 にしてメッセージを読む。

```sh
aws sqs receive-message --queue-url <url of the queue> \
  --visibility-timeout 0 --max-number-of-messages 10 \
  --attribute-names All --message-attribute-names All
```

キューの URL は、名前から `aws sqs get-queue-url --queue-name <name>` で得られる。

- **`<context>-events-dlq` では、**本文は封筒であり、属性 `ApproximateReceiveCount` はワーカーが受け取った回数を示す。文脈のロググループ `/<environment>/<context>` には、各試行のエラーを含む行 `an event was not handled and comes again` がある。封筒の `id` をフィールド `event_id` で、`factid` を `fact_id` で探す。
- **`<context>-events-undelivered` では、**EventBridge がメッセージ属性を足す。一覧は EventBridge の文書が示す（"Using dead-letter queues to process undelivered events"、2026-12-21 に読んだ）。常に足す属性は `RULE_ARN`、`TARGET_ARN`、`ERROR_CODE`、`ERROR_MESSAGE` の 4 つである。再試行したあとなら、`EXHAUSTED_RETRY_CONDITION` と `RETRY_ATTEMPTS` も足す。`NO_PERMISSIONS` はキューのポリシーがルールを拒んだこと、`NO_RESOURCE` はキューがないことを示し、どちらも再試行しない。`THROTTLING` と `INTERNAL_ERROR` は、1 日の再試行のあとに入ったものである。本文が何かは、AWS の文書に書かれていない。AWS Emulator は、ターゲットが受け取るはずだったもの、つまり入力パス `$.detail` を通した封筒を入れる。AWS が何を入れるかは、stg の最初の適用で確かめる（[AWS にデプロイする](deploy.ja.md#最初の適用で確かめること)）。

## メッセージを戻す

### 受け取る側のデッドレターキューから

SQS は、デッドレターキューのメッセージを元のキューへ戻す。ワーカーはそれをもう一度処理する。

```sh
aws sqs start-message-move-task --source-arn <arn of <context>-events-dlq>
aws sqs list-message-move-tasks --source-arn <arn of <context>-events-dlq>
```

2 つ目のコマンドは進み具合を示し、終われば `ApproximateNumberOfMessagesMoved` を示す。
メッセージは本文を保ち、SQS は保持期間を数え直す。
イベントをもう効かせないなら、戻さずに削除する。受信で得た受信ハンドルを `aws sqs delete-message` に渡す。

### 届かなかったイベントのキューから

SQS がメッセージを戻せるのは、ほかの SQS のキューのデッドレターキューからだけである（SQS、"StartMessageMoveTask"、2026-12-21 に読んだ）。`<context>-events-undelivered` は、ルールのデッドレターキューである。
そのイベントを送り直す方法は 2 つある。

- **アーカイブから、そのルールだけへ再生する。** キューの最も古いメッセージと最も新しいメッセージの時刻（属性 `SentTimestamp`、ミリ秒）を取る。その時間帯を購読のルールへ再生する。手順は[アーカイブから再生する](#アーカイブから再生する)が示す。アーカイブは発行側がバスに載せたままのイベントを持つので、メッセージの本文が何でもかまわない。時間帯には、ルールが届けたイベントも含まれるが、受信箱がそれを飛ばす。そのあと、`aws sqs purge-queue --queue-url <url>` でキューを空にする。
- **本文を手作業で文脈のキューへ送る。** アーカイブにその時間帯が残っていないときの方法である。先に本文を確かめる。封筒にはフィールド `specversion` があり、EventBridge のイベントにはフィールド `detail-type` があって、封筒は `detail` にある。次のループは、各メッセージの封筒をキューへ送り、SQS が受け取ったらメッセージを削除する。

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

### デプロイの失敗の通知のキューから

`<environment>-deployment-failed-undelivered` のメッセージは、失敗したデプロイについての ECS のイベントである。[A deployment failed](alarms.ja.md#a-deployment-failed) が通知を読むのと同じように読む。トピックかそのキーのポリシーを直してから、キューを空にする。それを読み直すものはないので、送り直すものもない。

## アーカイブから再生する

再生は、アーカイブのイベントのうち、時刻がある時間帯に入るものをバスに送り直す。送り先は、バスのすべてのルールか、指定したルールである（EventBridge、"Archiving and replaying events" と "StartReplay"、2026-12-21 に読んだ）。

- 送り先は、アーカイブのバス `contexts` だけである。
- EventBridge は、時間帯のイベントを時刻に沿って 1 分ずつ送り、1 分の中では順序を決めない。
- イベントは、バスに届いてから数分遅れてアーカイブに入ることがある。そのため、時間帯の終わりを再生の開始より 10 分以上前にする。
- 再生したイベントはフィールド `replay-name` を持ち、アーカイブのルールはそれを除く。そのため、再生でイベントが二度アーカイブされることはない。
- 1 つのアカウントで同時に動かせる再生は 10 までである。EventBridge は、再生の記録を 90 日後に消す。
- 再生したイベントは、バスの新しいイベントと同じ料金がかかる。2026 年 12 月のアジアパシフィック（東京）では、100 万イベントあたり 1 USD である（[Amazon EventBridge pricing](https://aws.amazon.com/eventbridge/pricing/)）。

ほかの受け取る側にもう一度届かないように、イベントを必要とする購読のルールを指定する。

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

`describe-replay` は再生の状態を示す。状態は `STARTING` と `RUNNING` から `COMPLETED` に進むか、理由を添えて `FAILED` になる。
`FilterArns` がなければ、バスのすべてのルールがイベントをもう一度受け取る。

再生する前に時間帯のイベントを見るには、発行側のログを読む。中継は、各イベントについて行 `an event was published` を書き、その `event_id`、`event_type`、`fact_id` を含める。アーカイブ自体は、持っているイベントの一覧を示さない。

## 直したあとに確かめること

- 空にしたキューが空のままで、そのアラームが `OK` に戻る。次のコマンドで確かめる。

  ```sh
  aws sqs get-queue-attributes --queue-url <url> \
    --attribute-names ApproximateNumberOfMessages ApproximateNumberOfMessagesNotVisible
  ```

- 送ったイベントが、受け取る側のデッドレターキューに入っていない。そこに戻ったイベントは、原因がまだ残っていることを示す。
- ワーカーのログに、送った各イベントの行 `an event was handled` がある。受信箱が飛ばしたイベントの行もある。
- 効果は 1 回だけ起きた。サンプルでは、メールのなかったイベントごとに主催者がメールを 1 通受け取り、メールのあったイベントでは 2 通目を受け取っていない。`RoomRetired` を送った部屋の予約は 1 回だけ取り消され、それぞれについてメールが 1 通届いた。
- 再生のあとは、`describe-replay` が `COMPLETED` を示す。CloudWatch で、ルールの `MatchedEvents` と `Invocations` が時間帯のイベントの数だけ増えている。

<!-- i18n-source: redeliver-events.md sha256:d2be3165e15114d645ffe9dce819d3dcd32b97f3bc2ab5d7828115cd1a75b08e -->
