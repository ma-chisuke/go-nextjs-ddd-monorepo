# バックエンドと Web サーバーを観測する

バックエンドのどのプロセスも Web サーバーも、ログを JSON の行として書き、トレースとメトリクスを OpenTelemetry で送る（TPL-0035）。
このガイドは、行のフィールドとメトリクスを並べ、1つのトレース・1人の操作者・1つの集約の行を探す方法を示す。
続いて、誰が何をしたかの記録が何に対して無防備かを述べる。
最後の部分は Web サーバーについてであり、人が画面で読んだ ID から、その操作の行とトレースまでをたどる。

## ログのフィールド

`platform/logging` は、どの行にも `time`・`level`・`msg` と、次のフィールドを書く。
TPL-0035 の表の名前は、`logging.ActorIDKey` のような `platform/logging` の定数である。文字列ではなく定数を使う。
`lint-go`（sloglint）は、スネークケースでないキーと、表のフィールドの既知の別名（`user_id`・`actor`・`usecase` など）で失敗する。

| フィールド | 中身 | このフィールドを持つ行 |
|---|---|---|
| `trace_id`、`span_id` | 行を書いたトレースとスパン | スパンのコンテキストで書いたすべての行 |
| `service` | プロセス。`reservation`・`reservation-relay`・`notification` など | すべての行 |
| `event_id`、`event_type`、`fact_id` | 発行する封筒、または処理する封筒（TPL-0031） | イベントについての中継と受け取る側の行、イベントを処理するユースケースの行、メールについての Notification の行 |
| `actor_kind`、`actor_id` | 誰が操作したか。`person` とサインインのプロバイダーが与える ID、または `process` と文脈の名前（TPL-0030） | ユースケースの行と、有効なトークンを持つリクエストの行 `request` |
| `use_case`、`outcome` | ユースケース（メソッドか関数の名前）と、その結果。結果は `succeeded`・`refused`・`failed` のどれかである | ユースケースの行 |
| `aggregate_id` | ユースケースが変えたものの ID。拒否された予約のように、ID を持つものを何も変えなかったときは書かない | ユースケースの行 |
| `method`、`path`、`status`、`duration` | リクエストのメソッド、クエリを除いたパス、ステータス、応答までのナノ秒 | 行 `request` |
| `error` | エラー。その文字列は、トークンも鍵もリクエストの本文も含まない | 失敗についての各行 |
| `panic`、`stack` | パニックの値とスタック | 行 `panic in a handler` |
| `reason` | トークンを拒んだ理由 | 行 `the request has no valid token` |
| `message_id`、`queue` | SQS のメッセージと、キューの URL | 受け取る側の行 |
| `interval`、`batch`、`events` | 中継のペース（間隔と1回の件数）と、中継が消したイベントの数 | 中継の行 |
| `retention`、`rows` | 文脈がデータを保持する期間と、ジョブが削除した行の数 | 古いデータを削除するジョブの行 |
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
ワーカーがイベントのために実行するユースケースは、文脈のプロセスを操作者とし、封筒の ID を書く。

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
| `messaging.process.duration`（ヒストグラム） | `s` | `messaging.operation.name`（`process`）、`messaging.system.name`（`aws.sqs`）、キューの名前である `messaging.destination.name`、`cloudevents.event_type`、ハンドラーが失敗したときの `error.type` | `notification` のように、キューを受け取る各ワーカー |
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
  クエリは、`/auth/callback` のコードと state のような、人やプロバイダーが入れた値を持つ。プロジェクトはトレースをほかの送り先へ送ることがあるので、Web サーバーはコレクターがクエリを除くことを当てにできない。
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
  同じ ID でトレースも開ける。ページのリクエストから、API の呼び出しと、それぞれの API がしたことまでが入っている。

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

<!-- i18n-source: observe.md sha256:0f2c52df36e3db0334a39cee58ff59ea8b7ab0da674ddaf31ab1bfeddea8a707 -->
