# context-service

1 つの区切られた文脈を ECS で動かすためのものをすべて作るモジュールである（TPL-0014）。API があればその API のサービス、ワーカーごとのサービス、専用のタスクで動くジョブごとのタスク定義、タスクのロール、ログ、セキュリティグループ、イベントの購読（TPL-0013）、ジョブのスケジュール（TPL-0036）を作る。
動かすプロセスは `compose.yaml` のものと同じで、同じイメージを同じコマンドで動かす。AWS では、各プロセスの隣で OpenTelemetry のコレクターが動く（[コレクター](#コレクター)）。

| プロセス | ECS のサービス | コマンド | 呼ぶときのアドレス |
|---|---|---|---|
| API（`api`） | `<name>` | イメージをそのまま動かす | `http://<name>:8080`。ECS Service Connect を通じて呼ぶ |
| ワーカー（`workers`） | `<name>-<key>` | `command`（`["relay"]` など）。空のリストなら、イメージをそのまま動かす | なし |
| 方式 `task` のジョブ（`jobs`） | なし。タスク定義 `<environment>-<name>-job-<job>` のタスクを、スケジュールが毎回起動する | `["job", "<job>"]`。コマンドのモード job である | なし |

テンプレートの 3 つの文脈では、次のようになる。

| 文脈 | `api` | `workers` | `publishes_events` | `subscription` | `calls` | `jobs` |
|---|---|---|---|---|---|---|
| Facility | `{ secrets = <web と Reservation の公開鍵> }` | `{ relay = { command = ["relay"] } }` | `true` | | | |
| Reservation | `{ secrets = <自身の秘密鍵と web の公開鍵> }` | `{ relay = { command = ["relay"] }, consumer = { command = ["consumer"] } }` | `true` | `/contexts/facility` の、部屋の廃止 | `facility` | `remind-organizers`。5分ごとに、自身のキューを通して動く。`summarize-usage`。毎晩、東京の 03:00 に、専用のタスクとして動く |
| Notification | | `{ worker = { command = [] } }` | | `/contexts/reservation` の、予約の確定・変更・取り消しとリマインダー | | |

## 外から届かない作り

このモジュールが作るものには、VPC の外から届かない。どの変数を変えても、それは変わらない。タスクはパブリック IP アドレスを持たず、どのサービスもロードバランサーの後ろに置かず、セキュリティグループはアドレス範囲を指定しない。
`tests/` のテストがこれを確かめる。公開の入口を作るのが Web フロントエンドのモジュールだけであることは、レビューで確かめる。

- すべてのタスクは非公開サブネットで動き、2 つのセキュリティグループに加わる。1 つはモジュール [platform](../platform/README.md) が作るサービスのグループで、VPC のエンドポイントを通じて AWS に届く。もう 1 つは文脈のグループ `<environment>-<name>` で、文脈の API とワーカーが共有する。文脈のグループからは、データベースのセキュリティグループの PostgreSQL（5432）に届く。モジュールは、その接続を受け入れるルールもデータベースのグループに足す。
- すべてのサービスで ECS Service Connect を有効にする。そのため、サービスのどのプロセスも、別の文脈の API の名前を `http://facility:8080` のように解決できる。Docker Compose の中でも同じアドレスである。API のサービスは、文脈の名前とポート `http`（8080）で、呼ばれる側にもなる。方式 `task` のジョブのタスクはどのサービスにも属さず、この名前を解決しない（[ジョブ](#ジョブ)）。
- プロセスが届くのは、`calls` の API だけである（TPL-0033）。モジュールは、`calls` の API ごとに、文脈のグループからその API のグループの 8080 への送信を許す。その API のグループには、この送信を受け入れるルールを足す。文脈のユニットは、`infra/callers/<name>.gen.json` が挙げる API を渡す。このファイルは、`make gen` が API の文書の `x-callers` から書く。ある API がここに載るのは、その API の文書がこの文脈を名指すときである。
- モジュールのどのルールも、自身の文脈のグループに何も入れない。文脈の API が 8080 で受け入れるのは、呼び出し元のグループだけである。呼び出し元ごとのルールは、その呼び出し元のユニットが足すからである。API のない文脈は、8080 で何も受け入れない。
- これより多くの通信（AWS の外のサービスの呼び出しなど）が要る文脈は、自身のグループ（`security_group_id`）にルールを足す。

## 設定とシークレット

プロセスは設定を環境変数から読む（TPL-0014）。文脈のすべてのプロセスが、次の環境変数を受け取る。

- `environment_variables`。たとえば `FACILITY_API_URL = "http://facility:8080"`。
- `AWS_REGION`。provider のリージョンである。
- `DATABASE_URL`。シークレット `database.secret_arn` のキー `url` から取る。ECS はタスクの起動時に Secrets Manager からこれを読む。そのため、コードはこれを読むために AWS の API を呼ばず、タスク定義が持つのも値ではなくシークレットの ARN である。モジュールは、`environment_variables` に `DATABASE_URL` があると拒否する。
- `DATABASE_READ_URL`。`database.has_reader` が true のときに、同じシークレットのキー `read_url` から取る。値はデータベースのリーダーエンドポイントで、ユースケースが古くてもよいとした読み取りに使う（TPL-0032）。false なら、タスク定義はこのキーを名指さず、サービスは `DATABASE_URL` だけでライターから読む。リーダーがなければリーダーエンドポイントはライターにつながり、2 つ目のプールはライターへの接続を増やすだけだからである。文脈のユニットは、モジュール [database](../database/README.md) の `has_reader` を渡す。これは、インスタンスが 2 つ以上なら true である。モジュールは、`environment_variables` に `DATABASE_READ_URL` があるときも拒否する。
- `EVENT_BUS_NAME`。`publishes_events` が true のときに渡す。
- `EVENTS_QUEUE_URL`。`subscription` があるときに渡す。モジュールが [event-subscription](../event-subscription/README.md) で作るキューの URL である。
- `OTEL_EXPORTER_OTLP_ENDPOINT`。値は `http://127.0.0.1:4318` で、同じタスクのコレクターを指す（[コレクター](#コレクター)）。
- `OTEL_TRACES_SAMPLER` と `OTEL_TRACES_SAMPLER_ARG`。値は `parentbased_traceidratio` と `trace_sampling_ratio` である。プロセスは、自分で始まるトレースをこの割合で残し、それ以外は呼び出し元に従う。そのため、トレースは全部残るか、まったく残らないかのどちらかになる。ユニットは、`env.hcl` の `trace_sampling_ratio` を渡す。モジュールは、`environment_variables` に OpenTelemetry のこの 3 つの変数があると拒否する。

各プロセスは、自分だけのシークレットも受け取る。API は `api.secrets` を、ワーカーはそれぞれの `secrets` を受け取る。どちらも、変数の名前から Secrets Manager のシークレットの ARN への対応である。JSON のシークレットの 1 つのキーなら、`<ARN>:<key>::` と書く。
ユニットは、ここにトークンの鍵を渡す。鍵はモジュール [keys](../keys/README.ja.md) から受け取る（TPL-0030）。API には、文書が名指す呼び出し元ごとの公開鍵 `API_TOKEN_PUBLIC_KEY_1_<CALLER>` と `API_TOKEN_PUBLIC_KEY_2_<CALLER>` を渡す。API がほかの API を呼ぶなら、文脈の秘密鍵 `API_TOKEN_SIGNING_KEY` も渡す。API を呼ぶワーカーには、秘密鍵を渡す。
トークンに署名も検証もしないプロセス（中継など）は、鍵を受け取らない。
モジュールは、モジュール自身が設定する変数や `environment_variables` にある変数と同じ名前のシークレットを拒否する。Secrets Manager にないシークレットも拒否する。

## ロール

- タスク実行ロール。ECS がタスクを起動するときに使う。プルできるのはリポジトリ `repository_arn` と `collector.repository_arn` だけ、書き込めるのは文脈のロググループだけである。読めるシークレットは、データベースのシークレットと、各プロセスのシークレットだけである。データベースのシークレットをカスタマーマネージドキーで暗号化している場合は、`database.kms_key_arn` への `kms:Decrypt` も持つ。プロセスのシークレットは、モジュール keys のものと同じく、AWS が Secrets Manager のために管理するキーを使う。1 つの実行ロールが文脈のすべてのプロセスを起動するので、このロールはどのプロセスのシークレットも読む。ただし、ほかの署名する側の秘密鍵は読まない。プロセスがこのロールの権限を得ることはない。
- タスクロール。プロセスとコレクターが AWS を呼ぶときに使う。権限は、文脈が呼ぶものだけである。`publishes_events` が true なら、バスへの `events:DescribeEventBus` と `events:PutEvents` を持つ。購読があれば、文脈のキューへの `sqs:ReceiveMessage` と `sqs:DeleteMessage` を持つ。ほかに `iam_statements` の各ステートメント（Amazon SES でメールを送る文脈の `ses:SendEmail` など）を持つ。このロールを引き受けられるのは、同じアカウントと同じリージョンの ECS だけである。
- どの文脈のタスクロールも、コレクターのための 3 つのステートメントを持つ。X-Ray と CloudWatch の権限は、これ以外に持たない。
  - `xray:PutTraceSegments`。X-Ray は、OTLP のエンドポイントでスパンをこのアクションとして受け取る。
  - 文脈のロググループのストリーム `spans/*` への `logs:PutLogEvents`。X-Ray はスパンをここに書く。
  - 名前空間を名指さない要求に限った `cloudwatch:PutMetricData`。CloudWatch の OTLP のエンドポイントへの要求は、名前空間を名指さない。

  X-Ray と CloudWatch の 2 つのアクションは、どちらもリソースを名指さない。

2 つのロールは文脈ごとにあるので、1 つの文脈の API とワーカーはこれを共有する。

## タスク

- Fargate で動き、ネットワークモードは `awsvpc`、CPU アーキテクチャは `cpu_architecture`（既定は `X86_64`）である。
- ヘルスチェックには、API とワーカーのどちらでもイメージのもの（`/service healthcheck`）を使い、間隔などは `backend/Dockerfile` に合わせる。
- `compose.yaml` と同じく、ルートファイルシステムは読み取り専用で、Linux ケーパビリティは 1 つも持たない。イメージは root 以外のユーザーでプロセスを動かす。
- すべてのプロセスとそのプロキシのログは、ロググループ `/<environment>/<name>` に送る。ストリームの名前は、`api/` や `relay/` のようにプロセスの名前で始まる。コレクターのログのストリームは、`api-collector/` や `relay-collector/` で始まる。
- タスクが正常にならないデプロイは止まり、ロールバックする（デプロイのサーキットブレーカー）。ECS Exec は使えない。
- Service Connect のプロキシは、各タスクの中でプロセスと並んで動き、CPU とメモリをプロセスと分け合う。AWS は、プロキシのために CPU を 256 ユニット、メモリを 64 MiB 以上足すよう勧めている。既定の 256 CPU ユニットと 512 MiB では、プロキシは小さなタスクの一部を分けてもらうだけになる。

## ジョブ

入力 `jobs` は、文脈の定期の処理（TPL-0036）を、ジョブの名前ごとに示す。中身は、`schedule`（`rate(...)` か `cron(...)`）、cron の式のための `time_zone`、`way` である。
ユニットは、これを `infra/live/_units/contexts/<name>.jobs.json` から読む。lint-arch は、このファイルを文脈のコマンドが持つジョブの一覧と比べる（ルール `arch/job-list`）。そのため、片方にしかないジョブがあると `make check` が失敗する。

- 方式 `queue` は、TPL-0036 の1つ目の方式である。このジョブについて、モジュール [job-schedules](../job-schedules/README.ja.md) が、スケジュールグループ `<environment>-<name>` に EventBridge Scheduler のスケジュールを作る。スケジュールは購読のキューにメッセージを置き、文脈の受け取る側がジョブを動かす。スケジュールは、再試行のポリシーを自分で決め、Scheduler が渡せなかったものを `<name>-jobs-undelivered` に残す。このキューは、モジュール [monitoring](../monitoring/README.ja.md) が見張る。送るときのロールは `<environment>-<name>-scheduler` で、文脈のキューとこのデッドレターキューにだけ送れる。購読かワーカーのない文脈では、モジュールがこの方式のジョブを拒む。
- 方式 `task` は、2つ目の方式である。このジョブについて、モジュールはタスク定義 `<environment>-<name>-job-<job>` を作る。イメージは文脈のもので、コマンドは `["job", "<job>"]` である。これは文脈のコマンドのモード job で、ジョブをそのロックの下で1回動かして終わる。タスクの大きさはジョブの `cpu` と `memory` で、既定は 256 CPU ユニットと 512 MiB である。ロール、ログ、コレクターはサービスと同じものを使う。行はストリーム `job-<job>/` に、スパンは `spans/job-<job>` に書く。ヘルスチェックとポートは持たない。受け取るシークレットは `DATABASE_URL` だけで、API は呼ばない。Scheduler が起動したタスクは、`http://<context>:8080` を解決できないからである。ECS Service Connect が扱うのは、サービスが作るタスクだけである。その文書は、Service Connect が扱わないものとして「Standalone tasks」を挙げる（[Amazon ECS Service Connect components](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-connect-concepts-deploy.html)、2026-12-23 に読んだ）。ほかの文脈の API を呼ぶジョブは、方式 `queue` を使う。ジョブのスケジュールはモジュール [job-schedules](../job-schedules/README.ja.md) が作り、このタスク定義のタスクをクラスターで起動する。起動先は Fargate で、文脈のサービスと同じプライベートサブネットとセキュリティグループを使う。再試行のポリシーとデッドレターキューは、ほかのスケジュールと同じである。Scheduler のロールが起動できるのは、このクラスターでのこのタスク定義だけである。ECS に渡せるのも、文脈の2つのロールだけである。この方式のジョブには、購読もワーカーも要らない。API もワーカーもなく、この方式のジョブだけを持つ文脈も受け付ける。ジョブのタスクが失敗すると、モジュール [monitoring](../monitoring/README.ja.md) の失敗したジョブのルールが、それをアラームのトピックへ送る。このルールは、ファミリーを出力 `jobs` から読む。

ジョブは、タスクのロールに何も足さない。方式 `queue` のジョブの呼び出しは、受け取る側がイベントと同じように受け取る。ジョブのタスクは、ほかのプロセスと同じロールで AWS を呼ぶ。ジョブのない文脈には、スケジュール、スケジュールのデッドレターキュー、Scheduler のロール、ジョブのタスク定義のどれもない。

## 稼働時間

環境は、`env.hcl` に稼働時間を書ける（TPL-0034）。ユニットはそれを `working_hours` として渡し、`null` のときはサービスが常に動く。
稼働時間があると、モジュールが作るすべてのサービスに、Application Auto Scaling のスケーラブルターゲットが 1 つと、スケジュールされたアクションが 2 つ付く。対象は API と各ワーカーである。そのため、新しい文脈のためにここを書き換える必要はない。方式 `task` のジョブはサービスではない。スケジュールがその時刻に起動するので、稼働時間の外でも動く。データベースは、ジョブが接続すると起きる。

| スケジュールされたアクション | 時刻（`time_zone` で） | 設定する値 |
|---|---|---|
| `<service>-stop` | 毎日の `end` | 最小と最大のキャパシティを 0 にする。サービスはタスクを動かさない |
| `<service>-start` | `days` の各曜日の `start` | 両方をサービスが求めるタスク数にする。サービスはタスクを再び動かす |

- 求めるタスク数を持つのは、引き続き Terraform である。ターゲットは、その数を最小と最大のキャパシティに持つ。稼働時間の外で plan すると、各サービスとそのターゲットが 0 から元の数へ戻る差分が出る。適用は両方を設定するので、稼働時間の外のデプロイはタスクを起動する。タスクは、次の稼働時間の終わりにまた止まる。
- 終わりのアクションは毎日動く。そのため、稼働時間の外でデプロイや `make infra-start` が起動したタスクも、長くて次の終わりまでしか動かない。`make infra-stop` は、それより早く止める。
- アカウントで ECS サービスのターゲットを初めて作ると、サービスにリンクされたロール `AWSServiceRoleForApplicationAutoScaling_ECSService` ができる。作るには `iam:CreateServiceLinkedRole` が要り、デプロイするロールはそれを持つ。
- 夏時間のあるタイムゾーンでは、AWS がアクションを時計に合わせて動かす。切り替えで飛ぶ時刻や繰り返す時刻にアクションが何をするかは、文書に書かれていない。

稼働時間の外で見えるものは、[AWS にデプロイする](../../../docs/guides/deploy.ja.md)が示す。

## コレクター

どのタスクも、OpenTelemetry のコレクター（`infra/collector`、TPL-0035）を 2 つ目のコンテナ `collector` として動かす。イメージは `collector.image` で、ユニットがモジュール [registry](../registry/README.md) のリポジトリ `collector` から取る。

- プロセスは、スパンとメトリクスを OTLP/HTTP でコレクターに送る。宛先は、タスクのループバックアドレス `http://127.0.0.1:4318` である。コレクターは、これらをタスクロールで署名し、タスクのリージョンの AWS X-Ray と Amazon CloudWatch に送る。経路は、モジュール [network](../network/README.ja.md) のインターフェイスエンドポイント `xray` と `monitoring` である。文脈には、インターネットへの経路がない（TPL-0014）。データの送り先を決めるのは、`infra/collector/config.yaml` だけである（[バックエンドと Web サーバーを観測する](../../../docs/guides/observe.ja.md)）。
- X-Ray は、スパンをログイベントとして文脈のロググループに保存する。ストリームはモジュールが作る `spans/<process>`（`spans/api` など）であり、アカウントのロググループ `aws/spans` は使わない。そのため、スパンは文脈のログと一緒に期限を迎え、タスクロールが書けるのはこのストリームだけになる。また、CloudWatch Logs Insights は、1 つのロググループの中でトレースの行とスパンを一緒に見つけられる。
- プロセスは、コレクターの起動を待つ（`dependsOn` の `START`）。そのため、ECS はコレクターを先に起動し、最後に止める。コレクターが止まるのは、プロセスが手元のデータを送ったあとになる。コレクターにはヘルスチェックがない。そのイメージには、コレクターに問い合わせるプログラムがないからである。
- コレクターは、プロセスと同じく必須のコンテナである。コレクターが止まるとタスクも止まり、コレクターが起動できないデプロイはサーキットブレーカーで止まる。コレクターのないプロセスは動き続け、テレメトリーを人知れず失うことになる。その代わり、コレクターが落ちると、隣のプロセスも止まる。
- コレクターはイメージのユーザーで動き、ルートファイルシステムは読み取り専用で、Linux ケーパビリティは 1 つも持たない。正常なコレクターは、ログを 1 行も書かない。自分のテレメトリーは、どこにも送らない。
- コレクターは、メモリを `collector.memory_reservation` MiB（既定は 64）予約し、`collector.memory` MiB（既定は 128）まで使える。メモリリミッターは、上限の 60 % を超えるとデータを拒む。`GOMEMLIMIT` によって、Go は 80 % へ届く前にガベージコレクションをする。そのため、コレクターは、ECS が止める上限より下にとどまる。CPU は、コレクター用には予約しない。タスクの大きさは変えない。コレクターは、タスクの CPU とメモリを、プロセスや Service Connect のプロキシと分け合う。Docker の中でイメージを測ると、待機中はネイティブで約 40 MiB、amd64 のエミュレーションで約 60 MiB だった。毎秒約 1,900 スパンを送っても、128 MiB を下回った。

AWS にはまだ適用していない。AWS Emulator は、モジュール network、registry、platform と組み合わせた 3 つの文脈分のこのモジュールを受け付けたが、タスクを 1 つも起動しない。リハーサルは、サービスのタスク定義とスケジュールが起動するジョブのタスク定義のすべてで、コレクターが動き、プロセスがそこへ送ることを確かめる（`tools/scripts/infra-collector.sh`）。タスクがイメージをプルできること、シークレットを読めること、別の文脈に名前で届くこと、スパンとメトリクスが X-Ray と CloudWatch に届くことは、初めて AWS で動かすときに確かめる。

`tests/` のテストは、AWS provider のモックに対してモジュールを plan する。そのため、`make check-all` は AWS のアカウントなしでテストを実行する（`validate-terraform`）。テストは、稼働時間があればすべてのサービスにターゲットと 2 つのアクションがあり、その時刻とタイムゾーンが稼働時間のものであることも確かめる。稼働時間がなければ、どのサービスにもないことも確かめる。方式 `queue` のジョブには、スケジュール、再試行のポリシー、デッドレターキュー、文脈のキューにだけ送れるロールがあることも確かめる。方式 `task` のジョブには、どのサービスも動かさないタスク定義と、それを起動するスケジュールがあることも確かめる。そのロールが起動できるのはこのタスク定義だけで、渡せるのは文脈のロールだけであることも確かめる。ジョブのない文脈には、そのどれもないことも確かめる。

入力、出力、リソースの一覧は、terraform-docs がコードから[英語版](README.md)に書き出す。コードの中の説明は英語なので、一覧は英語版だけにある。

<!-- i18n-source: README.md sha256:04201ea164d70fbbd956b25e592246717aac3a5f3cd7e3eedae0507dfe60bf69 -->
