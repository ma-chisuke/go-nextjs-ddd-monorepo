# バックエンドと Web サーバーを観測する

バックエンドのどのプロセスも Web サーバーも、ログを JSON の行として書き、トレースとメトリクスを OpenTelemetry で送る（TPL-0035）。
このガイドは、行のフィールドとメトリクスを並べ、1つのトレース・1人の操作者・1つの集約の行を探す方法を示す。
続いて、誰が何をしたかの記録が何に対して無防備かを述べる。
Web サーバーについての部分では、人が画面で読んだ ID から、その操作の行とトレースまでをたどる。
最後の部分は、AWS の中でトレースとメトリクスがどこへ行くか、どの名前で探すか、ほかへどう送るかを述べる。

## ログのフィールド

`platform/logging` は、どの行にも `time`・`level`・`msg` と、次のフィールドを書く。
TPL-0035 の表の名前は、`logging.ActorIDKey` のような `platform/logging` の定数である。文字列ではなく定数を使う。
`lint-go`（sloglint）は、スネークケースでないキーと、表のフィールドの既知の別名（`user_id`・`actor`・`usecase` など）で失敗する。

| フィールド | 中身 | このフィールドを持つ行 |
|---|---|---|
| `trace_id`、`span_id` | 行を書いたトレースとスパン | スパンのコンテキストで書いたすべての行 |
| `service` | プロセス。`reservation`・`reservation-relay`・`notification` など。コマンドのモード `job` では `<context>-job` である | すべての行 |
| `event_id`、`event_type`、`fact_id` | 発行する封筒、または処理する封筒（TPL-0031）。ジョブの呼び出しでは、`event_type` は `<context>.job.<job>` である（TPL-0036） | イベントについての中継と受け取る側の行、イベントを処理するか方式 `queue` のジョブを動かすユースケースの行、そのジョブの実行の行、メールについての Notification の行 |
| `job`、`scheduled_time` | ジョブと、その呼び出しが予定された時刻（TPL-0036）。方式 `task` のジョブでは、実行が始まった時刻である。このジョブのスケジュールは、タスクに入力を与えないからである | ジョブの実行の行。受け取る側では、`the job ran` か、呼び出しを処理済みだったことを示す行か、ほかの実行がジョブのロックを持っていたことを示す行である。モード `job` では、`the job ran` か `the job failed` か、ロックについての行である。この実行は受信箱に呼び出しを残さないので、行は `fact_id` を持たない |
| `actor_kind`、`actor_id` | 誰が操作したか。`person` とサインインのプロバイダーが与える ID、または `process` と文脈の名前（TPL-0030） | ユースケースの行と、有効なトークンを持つリクエストの行 `request` |
| `use_case`、`outcome` | ユースケース（メソッドか関数の名前）と、その結果。結果は `succeeded`・`refused`・`failed` のどれかである | ユースケースの行 |
| `aggregate_id` | ユースケースが変えたものの ID。拒否された予約のように、ID を持つものを何も変えなかったときは書かない | ユースケースの行 |
| `method`、`path`、`status`、`duration` | リクエストのメソッド、クエリを除いたパス、ステータス、応答までのナノ秒 | 行 `request` |
| `error` | エラー。その文字列は、トークンも鍵もリクエストの本文も含まない | 失敗についての各行 |
| `panic`、`stack` | パニックの値とスタック | 行 `panic in a handler` |
| `reason` | トークンを拒んだ理由 | 行 `the request has no valid token` |
| `message_id`、`queue` | SQS のメッセージと、キューの URL | 受け取る側の行 |
| `interval`、`batch`、`events` | 中継のペース（間隔と1回の件数）と、中継が消したイベントの数 | 中継の行 |
| `retention`、`rows` | 文脈がデータを保持する期間と、古いデータの削除で消した行の数 | 古いデータの削除の行。受け取る側がキューと並べて動かす |
| `addr`、`endpoint`、`variables`、`mailer`、`smtp_addr`、`region` | プロセスの設定 | プロセスが起動するときに書く行 |

表の外のフィールドは、TPL-0035 より前の名前のままである。`status` に対する `http.response.status_code` のように、OpenTelemetry のセマンティック規約に別の名前がある場合も変えていない。
プロジェクトの検索が、すでにその名前に頼っている可能性があるからである。

## ユースケースの行

何かを変えるユースケースは、終わるときに、メッセージ `use case` の行をレベル info で1つ書く。この行を、誰が何をしたかの記録とする。
文脈の `module.go` は、各ユースケースを `platform/usecase` の `usecase.Change` か `usecase.ChangeWithoutResult` に渡す。そのとき、ユースケースの名前と、変えたものの ID を示す関数も渡す。
何も変えないユースケースは `usecase.Read` を通し、行を書かない。
`lint-arch` は、次の場合に失敗する（`arch/use-case-line`）。`module.go` がユースケースをどれにも渡さない場合、渡した名前がユースケースの名前と違う場合、アダプターが `module.go` を迂回してユースケースに届く場合である。

結果は、ユースケースが返したエラーから決まる。

- `succeeded`：エラーがない。
- `refused`：メソッド `Refused` が true を返す業務エラー。ドメインの決まりや役割による決まりが拒んだ場合と、古いバージョンのように呼び出し元が直すべきリクエストの場合である。
- `failed`：それ以外のエラー。ほかの文脈が応答しないといったシステムの失敗を表す業務エラー、取り消されたリクエスト、パニックがこれにあたる。

行のレベルは、3つの結果のどれでも info である。失敗には、`error` を持つレベル error の行が別にある。
ワーカーがイベントのために実行するユースケースは、文脈のプロセスを操作者とし、封筒の ID を書く。ジョブを動かすユースケースも同じで、呼び出しの封筒の ID を書く。

```json
{"time":"2026-12-19T09:03:31.213599+09:00","level":"INFO","msg":"use case","service":"reservation","trace_id":"2fe2b672737043b4839b529ea5d6426b","span_id":"d5f4650f5602c4b9","use_case":"BookRoom","actor_kind":"person","actor_id":"0199a3e4-5f1c-7d2e-9a7b-3c4d5e6f7a8b","aggregate_id":"0199a3e5-1111-7222-8333-444455556666","outcome":"succeeded"}
{"time":"2026-12-19T09:04:02.020311+09:00","level":"INFO","msg":"use case","service":"reservation","trace_id":"8c1d0f3a52e94b7e9d2c6a4f1b3e5d70","span_id":"4a6b8c0d2e4f6a8b","use_case":"CancelReservation","actor_kind":"person","actor_id":"0199a3e4-9b2d-7e3f-8a4b-5c6d7e8f9a0b","aggregate_id":"0199a3e5-1111-7222-8333-444455556666","outcome":"refused"}
{"time":"2026-12-19T09:05:17.441873+09:00","level":"INFO","msg":"use case","service":"reservation","trace_id":"b7e2c94d1f0a4e6b8c3d5f7a9e1b2c4d","span_id":"9e8d7c6b5a4f3e2d","use_case":"BookRoom","actor_kind":"person","actor_id":"0199a3e4-5f1c-7d2e-9a7b-3c4d5e6f7a8b","outcome":"failed"}
{"time":"2026-12-19T09:03:33.087412+09:00","level":"INFO","msg":"use case","service":"notification","trace_id":"2fe2b672737043b4839b529ea5d6426b","span_id":"6f1e2d3c4b5a6978","use_case":"NotifyConfirmation","actor_kind":"process","actor_id":"notification","aggregate_id":"0199a3e5-1111-7222-8333-444455556666","event_id":"0199a3e5-3333-7444-8555-666677778888","event_type":"reservation.ReservationConfirmed.v1","fact_id":"0199a3e5-2222-7333-8444-555566667777","outcome":"succeeded"}
```

`platform/httpserver` の行 `request` は、同じトレースの中で、ユースケースの行のあとに来る。

```json
{"time":"2026-12-19T09:03:31.214022+09:00","level":"INFO","msg":"request","service":"reservation","trace_id":"2fe2b672737043b4839b529ea5d6426b","span_id":"d5f4650f5602c4b9","method":"POST","path":"/reservations","status":201,"duration":4127000,"actor_kind":"person","actor_id":"0199a3e4-5f1c-7d2e-9a7b-3c4d5e6f7a8b"}
```

## 行の探し方

AWS では、文脈のロググループは `/stg/reservation` のような `/<environment>/<context>` であり、文脈の各プロセスの行を持つ。
CloudWatch Logs Insights は、JSON の行のフィールドを名前で読む。文脈のロググループを選び、次のクエリのどれかを実行する。

```text
fields @timestamp, service, msg, use_case, outcome | filter trace_id = "2fe2b672737043b4839b529ea5d6426b" | sort @timestamp asc
fields @timestamp, service, use_case, aggregate_id, outcome | filter actor_kind = "person" and actor_id = "0199a3e4-5f1c-7d2e-9a7b-3c4d5e6f7a8b" | sort @timestamp asc
fields @timestamp, service, use_case, actor_kind, actor_id, outcome | filter aggregate_id = "0199a3e5-1111-7222-8333-444455556666" | sort @timestamp asc
```

1つ目は、1つのリクエストか1つのイベントが引き起こしたことを、すべてのプロセスにわたって探す。探す ID は、人が problem の `trace_id` から書き写して伝える。
2つ目は1人がしたことを、3つ目は予約のような1つの集約に起きたことを探す。

手元のシステムでは、コンテナの行に対して `jq` で同じことをする。

```sh
docker compose logs --no-log-prefix reservation notification | jq -c 'select(.aggregate_id == "0199a3e5-1111-7222-8333-444455556666")'
```

## 記録が守らないもの

誰が何をしたかの記録はログであり、テンプレートはそれを変更から守らない（TPL-0035）。
ロググループに書き込める者は、ユースケースの行に見える行を足せる。アカウントの中でそのロググループへの `logs:PutLogEvents` を持つ者がそうである。たとえば文脈の実行ロールであり、ECS はこのロールでタスクの出力を送る。そのため、タスクの中で動くどのコードも行を足せる。
ロググループやそのストリームを削除できる者、保持期間を縮められる者は、行を消せる。

行は、誰も手を加えなくても欠けることがある。
行は、ユースケースが戻ったあとに書かれる。そのため、変更のコミットと行のあいだでプロセスが止まると、その変更の行は残らない。

変更されない記録が要る製品は、次の AWS の仕組みを足せる。テンプレートはどれも作らない。文書は 2026-12-19 に読んだ。

- [ロググループの削除保護](https://docs.aws.amazon.com/AmazonCloudWatch/latest/logs/protecting-log-groups-from-deletion.html)：有効なあいだ、CloudWatch Logs は、誰かが無効にするまでロググループとそのログストリームの削除を拒む。既定では無効であり、行を足すことは防がない。
- [サブスクリプションフィルター](https://docs.aws.amazon.com/AmazonCloudWatch/latest/logs/SubscriptionFilters.html)は、ロググループの行を、届くたびに Amazon Data Firehose へ送る。Firehose はそれを Amazon S3 のバケットに書く。
  [S3 Object Lock](https://docs.aws.amazon.com/AmazonS3/latest/userguide/object-lock.html) のコンプライアンスモードでは、保持期間が終わるまで、ルートユーザーを含めて誰もオブジェクトのバージョンを上書きも削除もできない。この写しは、行が届いたときにロググループが持っていたものを保つ。
- AWS CloudTrail の証跡は、既定でアカウントの[管理イベントを記録する](https://docs.aws.amazon.com/awscloudtrail/latest/userguide/logging-management-events-with-cloudtrail.html)。管理イベントは、リソースの設定を変える操作である。
  [ログファイルの整合性検証](https://docs.aws.amazon.com/awscloudtrail/latest/userguide/cloudtrail-log-file-validation-intro.html)を使うと、証跡のログファイルが CloudTrail の配信後に変えられたか消されたかを確かめられる。

## メトリクス

`telemetry.Start` は、プロセスのメトリクスを protobuf の OTLP over HTTP で送る。
送り先は、`OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` が指すエンドポイントか、`OTEL_EXPORTER_OTLP_ENDPOINT` の下の `/v1/metrics` である。
送る間隔は1分であり、`OTEL_METRIC_EXPORT_INTERVAL` があればそのミリ秒になる。ヘッダーやタイムアウトのような、OpenTelemetry のエクスポーターのほかの変数は、仕様のとおりに働く。
送り先がなければ、プロセスはメトリクスを記録せず、何も送らない。手元のシステムとテストはこの状態である。

| メトリクス | 単位 | 属性 | プロセス |
|---|---|---|---|
| `http.server.request.duration`（ヒストグラム） | `s` | `http.request.method`、`http.response.status_code`、API の文書にルートがあるときの `http.route`、`url.scheme`、`network.protocol.name`、`network.protocol.version` | 各 API |
| `http.client.request.duration`（ヒストグラム） | `s` | `http.request.method`、`http.response.status_code`、`server.address`、`server.port`、呼び出しが失敗したときの `error.type` | Reservation の API のように、`telemetry.Client` を通してほかの API を呼ぶ各プロセス |
| `messaging.process.duration`（ヒストグラム） | `s` | `messaging.operation.name`（`process`）、`messaging.system.name`（`aws.sqs`）、キューの名前である `messaging.destination.name`、`cloudevents.event_type`、ハンドラーが失敗したときの `error.type` | `notification` や `reservation-consumer` のように、キューを受け取る各ワーカー |
| `outbox.oldest_event.age`（ゲージ） | `s` | なし | `reservation-relay` のような各中継 |

どのメトリクスも、人・集約・イベントの ID やパスを持たない。値ごとに別の系列ができてしまうからである。
API の文書にないパスへのリクエストは、`http.route` を持たない。
ゲージ `outbox.oldest_event.age` は、送信箱で待っているいちばん古いイベントの経過時間であり、待っているものがなければ 0 である。収集のたびに、インデックスへのクエリを1回実行して求める。
この値は、ブローカーがイベントを拒むあいだと、あるイベントがその集約の後続のイベントを止めているあいだに増える（TPL-0031）。
クエリが失敗すると、中継はそれをログに書き、その収集では値を報告しない。

## Web サーバー

Next.js のサーバー（プロセス `web`）も、バックエンドと同じ形の JSON の行でログを書き、サービス名 `web` でトレースとメトリクスを OpenTelemetry で送る（TPL-0035）。
そのテレメトリーは `frontend/src/lib/telemetry/` にある。`frontend/src/instrumentation.ts` の `register` が、サーバーがリクエストを受け付ける前にそれを始める。
ブラウザーからはテレメトリーを送らない。人がブラウザーでしたことは、サーバーが受け取るリクエストから分かる。

### 送るもの

Web サーバーは、バックエンドが読む次の変数を、同じ意味で読む。

- `OTEL_EXPORTER_OTLP_ENDPOINT`。1つのシグナルだけなら `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` と `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT`
- ヘッダーやタイムアウトのような、OpenTelemetry のエクスポーターのほかの変数
- `OTEL_TRACES_SAMPLER` と `OTEL_TRACES_SAMPLER_ARG`。既定は `parentbased_always_on` である
- `OTEL_METRIC_EXPORT_INTERVAL` と `OTEL_METRIC_EXPORT_TIMEOUT`
- `OTEL_RESOURCE_ATTRIBUTES`

サービスの名前は、`OTEL_SERVICE_NAME` の値にかかわらず `web` である。
送るのは protobuf の OTLP over HTTP である。
送り先がなければ、エクスポーターを作らず、接続を開かず、そのことをログにも書かない。手元のシステムとテストはこの状態である。
それでもスパンとその ID はあり、ログ、problem、`traceparent` に現れる。
送り先が HTTP の絶対 URL でなければ、起動が止まる（[起動](#起動)）。

- Next.js は、リクエストごとにスパンを始める。名前は `GET /rooms/[roomId]` のようにメソッドとルートからなり、リクエストの `traceparent` が指すトレースを続ける。ルートの描画のような、Next.js 自身の処理のスパンも足す。
  プロキシが通したリクエストには、リクエストのスパンが2つある。1つめは `next.bubble` の印を持ち、リクエストをルートへ渡す。ルートのスパンはその子である。
  Next.js のスパンは、`http.method` や `http.target` のように、セマンティック規約の古い版の名前で属性を書く。`http.target` はリクエストのパスを持つ。
- API の呼び出しのたびに、クライアントのスパンを1つ足し、`traceparent` を送る。API のスパンは、この呼び出しのスパンの子になる。
  スパンの名前はメソッドである。属性は `http.request.method`、`server.address`、`server.port`、クエリを除いた `url.full`、`http.response.status_code` と `error.type` である。`error.type` は、呼び出しが失敗したときと、API が 400 以上を返したときだけ付く。
  イメージは、Next.js が `fetch` ごとに足すスパンを止めている（`frontend/Dockerfile` の `NEXT_OTEL_FETCH_DISABLED=1`）。クライアントのスパンがその代わりである。
- スパンはパスを持つが、クエリもフラグメントも持たない。Web サーバーは、各スパンが終わるときに、その名前と各属性からそれらを除く（`queryless.ts`）。
  クエリは、`/auth/callback` のコードと state のような、人やプロバイダーが入れた値を持つ。利用者はトレースをほかの送り先へ送ることがあるので、Web サーバーはコレクターがクエリを除くことを当てにできない。
- ヘルスチェックのリクエスト `GET /healthz` は、バックエンドと同じく、スパンもデータポイントも作らない（`health.ts`）。ロードバランサーと ECS は、数秒おきにすべてのタスクへ問い合わせるからである。Next.js がそのリクエストの中で始めるスパンは、サンプラーに従う。親の決定に従うサンプラーは、それらも落とす。既定のサンプラーもそうである。Next.js がルートのモジュールを読み込むときのスパンも、親がなければ落とす。ヘルスチェックのようにビルド時に描画したルートでは、Next.js はこのスパンをリクエストの外で始める。それは、スパン1つだけのトレースになる。
- Web サーバーは、手元に残ったものを送らずに終わる。タスクが止まると、最後の数秒のスパンと、最後に送ってからのメトリクスは失われる。

| メトリクス | 単位 | 属性 |
|---|---|---|
| `http.server.request.duration`（ヒストグラム） | `s` | `http.request.method`、`http.response.status_code`、リクエストにルートがあるときの `http.route`、`url.scheme`、Next.js がリクエストを失敗とした印を付けたときの `error.type` |
| `http.client.request.duration`（ヒストグラム） | `s` | `http.request.method`、`http.response.status_code`、`server.address`、`server.port`、呼び出しが失敗したときの `error.type` |

リクエストのメトリクスは、各リクエストのスパンが終わるときに、リクエストごとに1回記録する。
そのため、メトリクスを送るあいだは、サンプリングされたかどうかにかかわらずすべてのスパンが記録し、エクスポーターはサンプリングされたものだけを送る。

### ログ

どの行も、`time`、`level`、`msg`、`service`（`web`）、スパンの中で書いたときの `trace_id` と `span_id`、その行のフィールドを持つ。
コンソールと標準出力に書くのは `frontend/src/lib/telemetry/log.ts` だけであり、`lint-frontend` がこれを守らせる。
どの行も、トークン、鍵、クッキー、クエリ、リクエストの本文を含まない。テストが行ごとにこれを確かめる。
Web サーバーは、リクエストごとの行を書かない。リクエストのスパンとメトリクスが、アクセスログの代わりである。

| `msg` | レベル | フィールド | 書くとき |
|---|---|---|---|
| `unexpected error` | `ERROR` | 画面が示す ID である `digest`、`error`、`method`、クエリを除いた `path`、`/rooms/[roomId]` のようなファイルのルートである `route` | バグのように、どの画面も想定しないエラー。Next.js が `onRequestError` に渡す |
| `a call of an API failed` | `ERROR` | `Facility` のように画面が API に付ける名前である `api`、応答が来たときの `status`、`error` | API が時間内に応えなかったか、problem でないものを返した |
| `sign-in failed` | `WARN` | `error` | サインインへのプロバイダーの応答を使えなかった |
| `the server cannot start` | `ERROR` | 設定のメッセージである `error` | 設定が欠けているか誤っていて、プロセスが終わる |

```json
{"time":"2026-12-20T11:47:43.513Z","level":"ERROR","msg":"a call of an API failed","service":"web","trace_id":"8c909d287f34678168037fa46ad8a26d","span_id":"3d1b2c5cd568476d","api":"Facility","error":"The operation was aborted due to timeout"}
{"time":"2026-12-20T11:47:43.536Z","level":"ERROR","msg":"unexpected error","service":"web","trace_id":"70b5e1a23e57c0114969d22b536717a8","span_id":"8377b732a0a5e3b9","digest":"469337623","error":"Cannot read properties of undefined (reading 'name')","method":"GET","path":"/rooms/new","route":"/rooms/new"}
```

`error` は、エラーとその原因のメッセージであり、エラーのほかのプロパティは含まない。
Next.js は、JSON でない自身の行も書く。起動するときの行と、捕まえたエラーごとに標準エラー出力へ書く `⨯` で始まる行である。後者は、エラーのメッセージとダイジェストを含む。これらはその文字列で探す。

### 画面から操作をたどる

失敗を示す画面はどれも、「If you ask for help, quote this id:」という言葉のあとに ID を示す（`frontend/src/lib/components/` の `IdToQuote`）。

- problem は、その `trace_id`（16進数32文字）を示す。API が返した problem でも、API が応えなかったために Web サーバーが作った problem でも同じである。
  この ID で、Web サーバーと、それが呼んだ各 API にあるそのリクエストの行がすべて見つかる。Web サーバーのロググループ `/<environment>/web` と文脈のロググループを選び、次のクエリを実行する。
  同じ ID でトレースも開ける。ページのリクエストから、API の呼び出しと、それぞれの API がしたことまでが入っている（[ID からトレースを探す](#id-からトレースを探す)）。

  ```text
  fields @timestamp, service, msg, error | filter trace_id = "<id>" | sort @timestamp asc
  ```

- どの画面も想定しないエラーの画面は、エラーのダイジェストを示す。ダイジェストは、Next.js がエラーから計算する数字である。ブラウザーはエラーのほかの ID を受け取らず、メッセージも受け取らない。
  行 `unexpected error` は、ダイジェストとトレースの ID を並べて持つ。`/<environment>/web` で次のクエリを実行し、その `trace_id` を上のとおりにたどる。
  コードの中の1つのエラーは、何度起きても同じダイジェストを持つ。そのため、人が伝えた時刻で行を選ぶ。

  ```text
  fields @timestamp, trace_id, error, path | filter msg = "unexpected error" and digest = "<digest>"
  ```

ID を示さない失敗が2つある。
problem の不正な部分がすべて項目に対応するとき、フォームは項目ごとのメッセージだけを示し、ID は示さない。人が自分で入力を直せるからである。
ブラウザーの中のコンポーネントで起きたエラーは、想定しないエラーの画面を ID なしで示し、行も書かない。Next.js はこのエラーにダイジェストを付けず、ブラウザーからはテレメトリーを送らないからである。

手元のシステムでは、`jq` で同じことができる。

```sh
docker compose logs --no-log-prefix web facility reservation | jq -c 'select(.trace_id == "<id>")'
```

### 起動

`register` は、サーバーがリクエストを受け付ける前に、サインインした人のどのリクエストでも要る次の設定を確かめ、続いて OpenTelemetry の送り先を確かめる。

- `SESSION_KEY_1` と `SESSION_KEY_2`
- `WEB_ORIGIN`
- `OIDC_ISSUER_URL`、`OIDC_CLIENT_ID`、`OIDC_ROLES_CLAIM`
- `OIDC_CLIENT_SECRET` と `OIDC_SIGN_OUT_URL`。未設定はよいが、空は許さない
- `API_TOKEN_SIGNING_KEY`

設定が欠けているか誤っていれば、その設定のメッセージを持つ行 `the server cannot start` を書いて、プロセスを状態 1 で終える。
そのため ECS には終了コード 1 で止まったタスクが表れ、そのロググループに理由が残る。
`register` が失敗しても、Next.js 16 はサーバーを生かしたまま、どのリクエストにも 500 を返してしまう。そのため `register` が自分でプロセスを終える。
`next build` は `register` を呼ばないので、設定を必要としない。

## AWS の中

AWS では、どのタスクも、プロセスの隣で OpenTelemetry のコレクターを 2 つ目のコンテナとして動かす。Web サーバーのタスクも同じである（`infra/collector`、TPL-0035）。
モジュール `context-service` と `web` は、コレクターへ送るための次の変数を各プロセスに渡す。

| 変数 | 値 |
|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://127.0.0.1:4318`。タスクのループバックアドレスにいるコレクターである |
| `OTEL_TRACES_SAMPLER` | `parentbased_traceidratio` |
| `OTEL_TRACES_SAMPLER_ARG` | `infra/live/<environment>/env.hcl` の `trace_sampling_ratio`。stg では `1`、prd では `0.1` である |

コレクターは、スパンを AWS X-Ray の `https://xray.<region>.amazonaws.com/v1/traces` に送る。メトリクスは、Amazon CloudWatch の `https://monitoring.<region>.amazonaws.com/v1/metrics` に送る。どちらも gzip で圧縮した protobuf である。
コレクターは、各要求に Signature Version 4 で署名する。署名にはタスクロールの認証情報を使い、署名の対象はタスクのリージョンである。
要求は VPC のインターフェイスエンドポイント `xray` と `monitoring` を通るので、どのタスクもインターネット越しにはどちらのサービスにも届かない。
ログの行はコレクターを通らない。これまでどおり、ECS が各コンテナの出力を CloudWatch Logs に送る。
コレクター自身が行を書くのは、何かが失敗したときだけである。たとえば、X-Ray や CloudWatch が要求を拒んだときである。その行は、サービスのロググループの `<process>-collector/` のストリームに入る。

X-Ray は、プロセスのスパンを 1 つずつログイベントとして、サービスのロググループに書く。ストリームは、モジュールが作る次のものである。`/<environment>/<context>` では `spans/api` か、ユニットでのワーカーのキーを付けた `spans/<worker>` である。後者は `spans/relay`・`spans/consumer`・`spans/worker` などである。`/<environment>/web` では `spans/web` である。
スパンはロググループの保持期間に従う。CloudWatch Logs Insights では、1 つのリクエストの行とスパンが並んで見つかる。

### トレースを残す割合

プロセスは、自分で始まるトレースを `trace_sampling_ratio` の割合で残す。残すかどうかは、トレースの ID から決める。それ以外のトレースでは、`traceparent` が運ぶ呼び出し元の判断に従う。
そのため、トレースはすべてのプロセスで残るか、どのプロセスでも残らないかのどちらかになる。
stg はすべてのトレースを残す。prd は 10 分の 1 を残す。X-Ray は各スパンをログイベントとして保存し、その料金は GB 単位でかかるからである。計算は `infra/live/prd/env.hcl` にある。
メトリクスと行は間引かない。トレースを残したかどうかによらず、どの行も `trace_id` を持ち、メトリクスはすべてのリクエストを数える。
割合は `env.hcl` で変える。両方の環境が同じキーを持つことは、`lint-infra-live` が保つ。

### 探すときの名前

アラーム、ダッシュボード、人は、次の名前でデータを指す。

| 対象 | 名前 |
|---|---|
| スパンのプロセス（`resource.attributes.service.name`） | プロセスの名前。`reservation`・`reservation-relay`・`web` など。同じプロセスの行のフィールド `service` と同じである |
| スパンのロググループとストリーム | `/<environment>/<context>` と `spans/<process>`（`/stg/reservation` の `spans/relay` など）。方式 `task` のジョブは `spans/job-<job>` である。Web サーバーは `/<environment>/web` と `spans/web` である |
| メトリクスの名前空間 | ない。CloudWatch は、OTLP で届いたメトリクスを名前空間なしで保存する。PromQL は、名前とラベルでメトリクスを選ぶ |
| メトリクスの名前 | [メトリクス](#メトリクス)と[送るもの](#送るもの)の表にある名前（`outbox.oldest_event.age` など）。ドットを含む名前は、波かっこの中で `{"outbox.oldest_event.age"}` のように引用符で囲む |
| メトリクスのプロセス | ラベル `@resource.service.name`。値は、上のプロセスの名前である |
| データポイントの属性 | 同じ名前のラベル（`http.route` など）。`@datapoint.` を前に付けてもよい |
| アカウントとリージョン | ラベル `@aws.account` と `@aws.region` |

CloudWatch のコンソールの Query Studio で次の PromQL を実行すると、2 つのことが分かる。1 つ目は、Reservation の outbox で待つ最も古いイベントの経過時間である。2 つ目は、5 分間に各 API のリクエストの 99 % が終わるまでの時間である。
SDK は累積のヒストグラムを送るので、期間を区切るには `rate` が要る。

```text
{"outbox.oldest_event.age", "@resource.service.name"="reservation-relay"}
histogram_quantile(0.99, sum by ("@resource.service.name") (rate({"http.server.request.duration"}[5m])))
```

これらのメトリクスのアラームは、PromQL のアラームである。しきい値はクエリの一部であり、クエリが返す系列はどれも違反とみなされる。どれかの系列が保留期間のあいだ違反を続けると、アラームは `ALARM` になる（[PromQL alarms](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/alarm-promql.html)、[Create an alarm using a PromQL query](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/Create_PromQL_Alarm.html)、2026-12-20 に読んだ）。
OTLP のメトリクス、PromQL、このアラームは、アジアパシフィック（東京）で使える。`infra/live/providers.hcl` が固定する AWS provider 6.74.0 は、`aws_cloudwatch_metric_alarm` でこのアラームを作れる。
モジュール `monitoring` は、各中継の送信箱にこのアラームを作る（[アラーム](alarms.ja.md#old-events-in-an-outbox)）。アラームが名指すのは、次のとおりメトリクスとプロセスだけである。

```hcl
resource "aws_cloudwatch_metric_alarm" "outbox" {
  alarm_name          = "stg-outbox-reservation-relay-age"
  evaluation_interval = 60

  evaluation_criteria {
    promql_criteria {
      query           = "max({\"outbox.oldest_event.age\", \"@resource.service.name\"=\"reservation-relay\"}) > 300"
      pending_period  = 300
      recovery_period = 300
    }
  }
}
```

届かなくなった系列は、違反とみなされない。何も報告しない中継があっても、このアラームは `OK` のままである。そのため、サービスが常に動く環境では、モジュールは各中継に、`absent(...)` を使う 2 つ目のアラームを与える（[アラーム](alarms.ja.md#a-silent-relay)）。
PromQL のアラームの料金は、アジアパシフィック（東京）の 2026 年 12 月の価格で、1 つあたり月 0.10 USD である。

### ID からトレースを探す

画面が示す ID、つまり行の `trace_id` は、そのリクエストの各スパンの `traceId` である。
Web サーバーと文脈のロググループ（`/<environment>/web` と `/<environment>/<context>`）を選び、CloudWatch Logs Insights で次のクエリを実行する。
トレースのスパンが始まった順に並び、各スパンのプロセス、名前、ミリ秒単位の所要時間が分かる。

```text
fields @timestamp, @log, resource.attributes.service.name as process, name, durationNano / 1000000 as ms
| filter traceId in ["<id>", "1-<the first 8 characters of the id>-<the other 24>"]
| sort @timestamp asc
```

X-Ray がトレースの ID を書く形は、2 つのどちらかである。1 つは届いたままの 16 進数 32 文字である。もう 1 つは X-Ray 自身の形で、`1-` のあとに ID の最初の 8 文字、ハイフン、残りの 24 文字が続く。
どちらの形かは最初の適用で分かる（[最初の適用で確かめること](deploy.ja.md#最初の適用で確かめること)）。それまでは、クエリで両方を照合する。
トレースを残さなかったときはスパンがない。それでも、行は残っている。

X-Ray のコンソールのトレースマップとトレースの検索は、トレースの要約を読む。
X-Ray が自分のロググループのスパンからトレースの要約を作るのは、次のどちらかがあるときだけである。1 つは Transaction Search である。もう 1 つは、CloudWatch Logs にスパンの索引付けを許す X-Ray のリソースポリシーである（[Sending spans to your own log group](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/CloudWatch-Transaction-Search-custom-log-group.html)、2026-12-20 に読んだ）。
テンプレートはどちらも作らないので、確実に使えるのは Logs Insights である。これらがなくてもコンソールが ID からトレースのタイムラインを開けるかは、最初の適用で確かめる。

### ロードバランサーのアクセスログ

サイトのロードバランサーは、届いたリクエストごとに 1 行を書く。この行の中身を全部見ているプロセスはない（TPL-0035）。
行は、クライアントのアドレス、クエリ付きの URL、ロードバランサーとターゲットのステータス、時間、TLS、ユーザーエージェント、エラーの理由を含む。
CloudWatch Logs は、この行を、ロードバランサーの提供ログ（vended log）`ALB_ACCESS_LOGS` として、モジュール `web` のバケットへ届ける（[モジュールの README](../../infra/modules/web/README.ja.md)）。

| 何か | どこか |
|---|---|
| バケット | `<environment>-web-access-logs-<account>`。ユニット `web` の出力 `access_log_bucket_name` |
| 1 日分のオブジェクト | `AWSLogs/<account>/elasticloadbalancing/<region>/<yyyy>/<mm>/<dd>/`。それぞれ gzip で圧縮され、1 行が 1 つの JSON オブジェクトである |
| 保持期間 | `infra/live/<environment>/env.hcl` の `access_log_retention_days`。stg では 7 日、prd では 30 日である。誰かが削除または上書きしたバージョンは、その 1 日後に消える |

配信はどのフィールドも省かないので、行はリクエストの URL を全部含む。`/auth/callback` のクエリと、そこにあるサインインのコードも含む。フィールドを省けるかどうかを、AWS の文書は示していない。
そのコードだけでは誰もサインインできない。Web サーバーはコードをすぐに 1 回だけ交換し、その交換にはサーバーの外に出ない PKCE の検証子が要るからである（TPL-0030）。
ログはすべてのクライアントのアドレスも含み、これは個人データである。そのため、バケットは、最近の障害や攻撃を調べるのに要るあいだだけログを持つ。prd では、CloudWatch Logs が Web サーバーのログを持つ期間と同じにして、一方にあるリクエストが他方にもあるようにしている。

**誰が読めるか。** バケットはアカウントのキー `alias/<environment>-web-access-logs` で暗号化される。ロールがログを読めるのは、そのポリシーがバケットの `s3:GetObject` とキーの `kms:Decrypt` の両方を許すときだけである。
デプロイするロールは、`AdministratorAccess` によって両方を持つ。プルリクエストを plan するロールは `ReadOnlyAccess` を持ち、オブジェクトの一覧も取得もできるが、何も復号できない。そのため、プルリクエストのジョブはログを読めない。
両方を持つロールを人に与えるのは、障害を調べるときに限る。ダウンロードした写しは、調べ終えたら消す。

**問い合わせる。** Amazon S3 Select は、もう新しい顧客に開かれていない（Amazon S3、"Querying data in place with Amazon S3 Select"、2026-12-21 に読んだ）。テンプレートは Amazon Athena を用意しない。そのため、1 日分のオブジェクトをダウンロードし、`jq` で読む。

```sh
bucket=<environment>-web-access-logs-<account>
prefix=AWSLogs/<account>/elasticloadbalancing/ap-northeast-1/2026/12/21/
aws s3 cp --recursive "s3://$bucket/$prefix" access-log/
gzip -dc access-log/*.gz | jq -c 'select(.elb_status_code | tostring | startswith("5"))
  | {time, client_ip, request_verb, request_url, elb_status_code, target_status_code, error_reason}'
```

AWS が書くフィールドの名前と型は、stg の最初の適用で確かめる（[AWS にデプロイする](deploy.ja.md#最初の適用で確かめること)）。AWS Emulator はログを届けないので、まだどのチェックもログを読んでいない。上のクエリの名前は、AWS Emulator がこのログについて示すものである。AWS の外のページは、メソッドと URL を持つ `request_line` のように、別の名前を挙げている。そのため、クエリは最初のオブジェクトが示す名前に合わせて直す。
届けることの料金は、まだ確かめられていない。2026-12-17 に公開された、アジアパシフィック（東京）の Amazon CloudWatch の料金表では、AWS のサービスが S3 に届けるログは 1 GB あたり 0.38 USD である。ロードバランサーの例外は、料金表にない。一方、この機能の発表は、S3 に届けることは無料だと述べている（[Amazon CloudWatch Logs now supports Application Load Balancer logs](https://aws.amazon.com/about-aws/whats-new/2026/07/amazon-cloudwatch-logs/)、2026-07-23）。発表は、リージョンを示していない。stg の最初の請求でどちらが正しいか分かるまでは、料金表のほうで見積もる。使用タイプは `APN1-S3-Egress-Bytes` である。バケットには、保存する量と、書き込みと読み出しのリクエストに料金がかかる。キーは月に 1 USD である。

### データをほかへ送る

スパンとメトリクスの送り先を決めるのは、`infra/collector/config.yaml` だけである。
どの場合も、プロセスはコレクターに OTLP を送る。そのため、`backend/` と `frontend/` は何も変わらない。
データをほかのバックエンドに送るには、次のようにする。

1. `infra/collector/config.yaml` で、エクスポーター `otlp_http/xray` と `otlp_http/monitoring` を、新しい送り先のものに置き換える。拡張機能 `sigv4auth/xray` と `sigv4auth/monitoring` も同じように置き換える。レシーバー、メモリリミッター、コレクター自身のテレメトリーの設定は残す。`tools/scripts/images.sh` は、イメージのビルド時に `validate` を実行する。そのため、コレクターが受け付けない設定は、イメージをプッシュする前にデプロイを止める。
2. `tools/scripts/collector-image.sh` と、その代役 `tools/tests/otlp-standin` を変える。どちらも、X-Ray と CloudWatch が受け取るパス、ヘッダー、署名を確かめているので、新しい送り先のものを確かめるようにする（`make test-collector-image`）。
3. AWS の外の送り先はインターネットの上にあり、文脈のタスクはそこに届かない（TPL-0014）。それを変える決定記録か、ベンダーが提供する AWS PrivateLink のエンドポイントが要る。送り先の認証情報は、Secrets Manager のシークレットとしてコレクターのコンテナに渡す。これはモジュール `context-service` と `web` で行う。
4. X-Ray と CloudWatch のためにあったものを、モジュール `network`、`context-service`、`web` から取り除く。
   - `interface_endpoints` のエンドポイント `xray` と `monitoring`。それぞれ、ゾーンごとに時間単位の料金がかかる。
   - タスクロールのステートメント `SendSpans`、`WriteSpans`、`SendMetrics`。
   - ストリーム `spans/<process>`。
   - コレクターの変数 `SPANS_LOG_GROUP` と `SPANS_LOG_STREAM`。
5. メトリクスをほかへ送ると、モジュール `monitoring` の PromQL のアラームと種類 `chart` のウィジェットは、データを見られなくなる。モジュールを新しいバックエンドのアラームで置き換えるか、メトリクスのパイプラインに CloudWatch へのエクスポーターを 2 つ目として残す（[アラームをほかへ送る](alarms.ja.md#アラームをほかへ送る)）。

<!-- i18n-source: observe.md sha256:69380bc99bb87735a8a78e16f5dbe7d6be2d415b33d5fb89a65b5030e8489967 -->
