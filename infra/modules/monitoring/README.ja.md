# monitoring

1 つの環境のアラームと、CloudWatch のダッシュボード 1 つと、アラームが通知する SNS のトピックを作るモジュールである（TPL-0035）。
監視のうち、データの送り先に依存する部分がこのモジュールである。メトリクスをほかへ送る利用者は、このモジュールを置き換える。リポジトリのほかの部分は、このモジュールを読まない（[アラーム](../../../docs/guides/alarms.ja.md#アラームをほかへ送る)）。
このモジュールは、ほかのモジュールのリソースを持たない。各アラームが見るものの名前は、ユニット `monitoring` がほかのユニットの出力から読む。

## トピック

どのアラームも、`ALARM` になったときと `OK` に戻ったときの両方で、トピック `<environment>-alarms` へ通知する。デプロイの失敗のルールと、失敗したジョブのルールも、同じトピックに通知する。
各ルールのターゲットは、`retry_maximum_event_age_seconds`（既定で 1 日）のあいだ再試行する。それでもトピックが拒む通知は、ルールごとのキュー `<environment>-deployment-failed-undelivered` か `<environment>-job-failed-undelivered` に残す。そのキューに送れるのは、そのルールだけである。どのルールのターゲットも、届けられなかったものを同じように残す（TPL-0035）。
誰が通知を受け取るかは、`env.hcl` のキー `subscribers` が示す。空のリストなら、トピックに購読者はいない。

トピックは、AWS KMS のカスタマーマネージドキーで暗号化する。このキーはローテーションする。
AWS のサービスは、そのようなキーで暗号化され、キーのポリシーがそのサービスに使用を許すトピックにだけ発行できる。出典は Amazon SNS の「Enable compatibility between event sources from AWS services and encrypted topics」である（2026-12-21 に読んだ）。
そのため、キーのポリシーは CloudWatch と EventBridge にキーの使用を許し、トピックのポリシーは両者に発行を許す。
CloudWatch に両方を許すのは、名前が環境で始まる、このアカウントのアラームについてだけである。EventBridge に発行を許すのは、デプロイの失敗のルールと、失敗したジョブのルールについてだけである。
SNS は、キーのポリシーの中で、EventBridge の送り元を条件とする書き方に対応していない。そのため、EventBridge の文には条件がない。

## アラーム

| アラーム | 見るもの | 鳴るとき | データがないとき |
|---|---|---|---|
| `<env>-deployment-failed`。EventBridge のルール | クラスターのサービスについての、ECS のイベント `SERVICE_DEPLOYMENT_FAILED` | サービスのサーキットブレーカーがデプロイを止め、ロールバックしたとき | 該当しない |
| `<env>-job-failed`。EventBridge のルールで、方式 `task` のジョブがあるときだけ作る（`jobs`、TPL-0036） | クラスターでの ECS のタスクの状態変化のうち、そのジョブのタスク定義のファミリーのもの。止まったタスクのどれを失敗とするかは `job-failed.json` が決める | そのジョブのタスクが `TaskFailedToStart` で止まったか、そのコンテナが 0 以外の状態で終わったとき | 該当しない |
| `<env>-web-server-errors` | ロードバランサーの `HTTPCode_Target_5XX_Count`、`HTTPCode_ELB_5XX_Count`、`RequestCount` と、Web のタスクのサービスの `DesiredTaskCount` のメトリクス計算 | サービスがタスクを求めている間に、5 分続けて、毎分、要求の `server_errors_percent` を超える割合が 5xx を受けたとき | 違反でない。要求がなければエラーもない |
| `<env>-web-unhealthy-targets` | ターゲットグループの `UnHealthyHostCount`。ノードの最小値 | ターゲットが 5 分続けて正常でないとき | 違反でない。ターゲットが登録されている間だけ報告される |
| `<env>-service-<service>-tasks` | Container Insights の `DesiredTaskCount - RunningTaskCount` | サービスが `missing_tasks_minutes` の間、求める数より少ないタスクしか動かさないとき | 違反。サービスがある間、Container Insights は両方の数を報告する |
| `<env>-queue-<queue>-age` | 受け取る側のキューの `ApproximateAgeOfOldestMessage`。`tasks_stop_outside_working_hours` のときは、ジョブが送る先のキューを除く | 最も古いメッセージが、5 分続けて `queue_age_seconds` より古いとき | 違反でない。キューにメッセージがある間だけ報告される |
| `<env>-queue-<queue>-dlq-messages` | デッドレターキューの `ApproximateNumberOfMessagesVisible` | メッセージが待っているとき | 違反でない。使われていないキューは何も報告しない |
| `<env>-queue-<queue>-dlq-age` | デッドレターキューの `ApproximateAgeOfOldestMessage`。メッセージが移ってきたときから数える | メッセージが `dead_letter_age_seconds` の間そこで待ったとき | 違反でない。キューにメッセージがある間だけ報告される |
| `<env>-queue-<queue>-undelivered-messages` | ルールのターゲットのデッドレターキューの `ApproximateNumberOfMessagesVisible`。各購読の `<context>-events-undelivered`、`<env>-deployment-failed-undelivered`、`<env>-job-failed-undelivered` である | メッセージが待っているとき | 違反でない。使われていないキューは何も報告しない |
| `<env>-queue-<queue>-undelivered-age` | 同じキューの `ApproximateAgeOfOldestMessage`。メッセージがそこに入ったときから数える | メッセージが `dead_letter_age_seconds` の間そこで待ったとき | 違反でない。キューにメッセージがある間だけ報告される |
| `<env>-queue-<context>-jobs-undelivered-messages` | 文脈のジョブのスケジュールのデッドレターキュー（`jobs`、TPL-0036）の `ApproximateNumberOfMessagesVisible` | メッセージが待っているとき。Scheduler が呼び出しを文脈のキューに渡せなかった | 違反でない。使われていないキューは何も報告しない |
| `<env>-queue-<context>-jobs-undelivered-age` | 同じキューの `ApproximateAgeOfOldestMessage` | メッセージが `dead_letter_age_seconds` の間そこで待ったとき | 違反でない。キューにメッセージがある間だけ報告される |
| `<env>-rule-<rule>-lost-events` | 各購読のルール、デプロイの失敗のルール、失敗したジョブのルールの `InvocationsFailedToBeSentToDlq`。購読のルールでは、バスとルールのディメンションで読んだ値と、ルールだけのディメンションで読んだ値を足す | 5 分のうちに、ターゲットにもそのデッドレターキューにも届かないイベントがあったとき | 違反でない。0 でないときだけ送られる |
| `<env>-outbox-<relay>-age`。PromQL | 中継のゲージ `outbox.oldest_event.age` の `max(...)` | 送信箱の最も古いイベントが、5 分続けて `outbox_age_seconds` より古いとき | 該当しない |
| `<env>-outbox-<relay>-silent`。PromQL | 同じゲージの `absent(...)` | 中継が `outbox_silent_seconds` の間、何も報告しないとき | 該当しない |
| `<env>-database-<n>-cpu` | インスタンスの `CPUUtilization` | 5 分続けて `database_cpu_percent` を超えたとき | 違反でない。一時停止したインスタンスは 0 を報告する |
| `<env>-database-<n>-connections` | インスタンスの `DatabaseConnections` | 5 分続けて `database_connections` を超えたとき | 違反でない。一時停止したインスタンスに接続はない |
| `<env>-database-<n>-capacity`。Serverless v2 だけ | インスタンスの `ACUUtilization` | 15 分続けて `database_capacity_percent` を超えたとき | 違反でない。一時停止したインスタンスは 0 を報告する |

ルールの `FailedInvocations` を見るアラームはない。ルールが届けられなかったイベントは、ターゲットのデッドレターキューに入るか、どのキューにも入らないかのどちらかだからである。キューに入ったイベントは、そのキューのメッセージのアラームが、イベントそのものと一緒に知らせる。`InvocationsFailedToBeSentToDlq` は、どのキューにもないイベントを数える。そのイベントを返せるのは、バスのアーカイブだけである（[アラーム](../../../docs/guides/alarms.ja.md#events-that-a-rule-lost)）。

タスクのアラームは Container Insights を読む。モジュール [platform](../platform/README.ja.md) は、既定で Container Insights を有効にする。`container_insights = "disabled"` なら、このアラームはすべてのサービスについて鳴る。

各アラームの説明は、人が次に何をするかを、そのアラームを説明する[ガイド](../../../docs/guides/alarms.ja.md)の見出しとともに示す。
しきい値は 1 つの入力 `thresholds` にまとまっており、各既定値の理由はその入力の説明にある。
どの既定値も、環境をその負荷で動かすまでは推測である。

PromQL のアラームは、しきい値をクエリの中に持ち、クエリが返す系列はどれも違反とみなされる。
届かなくなった系列は違反とみなされない。そのため、中継ごとに `absent(...)` の 2 つ目のアラームがある。
欠損データの扱いは、PromQL のアラームには当てはまらない。

## 稼働時間

TPL-0034 は、環境が稼働時間の外でタスクを動かさないことを認める。
サービスのタスクのアラームは、それだけで稼働時間に従う。タスクを求めないサービスは、求める数だけタスクを動かしているからである。
正常でないターゲットのアラームも同じである。タスクのないターゲットグループは、それを報告しない。送信箱の経過時間も同じで、動いていない中継はそれを報告しない。
サイトの 5xx の割合は、そのままでは従わない。ターゲットがなければ、ロードバランサーはすべての要求に 503 を返すからである。
そこで、Web のタスクのサービスがタスクを求めない間、この割合は何も数えない。求める数は Container Insights の `DesiredTaskCount` で読む。Container Insights がその数を報告しない分は、これまでどおり数える。
中継の不在からは、スケジュールが止めた中継と、報告をやめた中継を見分けられない。`tasks_stop_outside_working_hours = true` なら、モジュールはそのアラームを作らない。
ジョブが送る先のキューの古さからも、同じように見分けられない（TPL-0036）。キューを読むワーカーがタスクを動かさない夜の間も、スケジュールは呼び出しをキューに置く。そのため、朝には最も古いメッセージが何時間も前のものになる。同じ入力のとき、モジュールはこのキューの古さのアラームを作らない。このキューのデッドレターキューと、スケジュールのデッドレターキューのアラームは残る。
この入力は、ユニットが `env.hcl` の `working_hours` から設定する。stg では true、prd では false になる。

## ダッシュボード

ダッシュボード `<environment>` は、次のものを示す。すべてのアラームの状態、サイトの要求と 5xx、各サービスの動いているタスクと求めるタスク、文脈のキューと 2 つのデッドレターキューである。ジョブを持つ文脈のスケジュールのデッドレターキュー、各送信箱の経過時間、データベースの CPU とキャパシティと接続数、各サービスの要求の所要時間も示す。
送信箱と所要時間は、種類 `chart` のウィジェットである。このウィジェットは、OTLP で届くメトリクスに PromQL を実行する。

## テスト

`tests/` のテストは、AWS provider のモックに対してモジュールを plan する。そのため、`make check-all` は AWS アカウントなしでこれを実行する（`validate-terraform`）。
テストは次のことを確かめる。どのアラームも `ALARM` と `OK` でトピックに通知すること。両方のポリシーが、アラームとルールに発行を許すこと。各サービス、キュー、デッドレターキュー、ルール、中継、インスタンスにアラームがあること。ジョブを持つ文脈のスケジュールのデッドレターキューに 2 つのアラームがあること。稼働時間の外でタスクが止まるとき、そうした文脈のキューに古さのアラームがないこと。デプロイの失敗のルールのターゲットが、再試行のポリシーとデッドレターキューを持ち、そのキューに送れるのがそのルールだけであること。失敗したジョブのルールが、クラスターで止まった方式 `task` のジョブのタスクを、そのファミリーについて選ぶこと。そのターゲット、デッドレターキュー、アラームが、もう一方のルールと同じようにあること。方式 `task` のジョブのない環境には、このルールがないこと。購読者のいない環境も正しい入力であること。
`backend/internal/platform/job` のテストは、`job-failed.json` のパターンを AWS Emulator で試す。選ぶのは、0 以外の状態で終わったジョブのタスクと、コンテナを起動できなかったタスクである。0 で終わったタスク、まだ動いているタスク、別のファミリー、別のクラスターは選ばない。どのコンテナがその状態を返したかは、パターンでは見分けられない。そのため、ジョブがうまくいったあとにコレクターが 0 以外の状態で終わっても、そのタスクは送られる。
リハーサルは、stg が AWS Emulator に適用したものを確かめる（`rehearse/alarms`、[AWS にデプロイする](../../../docs/guides/deploy.ja.md#aws-アカウントなしで確かめる)）。確かめるのは次のことである。各サービス、デッドレターキュー、ルールにアラームがあること。どのルールのターゲットも、再試行のポリシーと、EventBridge が送れるデッドレターキューを持つこと。ジョブのどのスケジュールも、再試行のポリシーと、アラームの付いたデッドレターキューを持つこと。ECS のタスクを起動するスケジュールがあれば、ECS のタスクの状態変化をトピックへ送るルールがデフォルトのバスにあること。どのアラームもトピックに通知すること。トピックが暗号化されていること。両方のポリシーが CloudWatch と EventBridge を通すこと。

入力、出力、リソースの一覧は、terraform-docs がコードから[英語版](README.md)に書き出す。コードの中の説明は英語なので、一覧は英語版だけにある。

<!-- i18n-source: README.md sha256:0292fd316d252c031fad339bcd192658b9c1ed21338ba4fb1b5b4495a074d000 -->
