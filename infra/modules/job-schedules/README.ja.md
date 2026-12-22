# job-schedules

文脈1つのジョブのうち、その文脈のキューを通して動くもののスケジュールを作るモジュールである。TPL-0036 の1つ目の方式にあたる。
Amazon EventBridge Scheduler は、環境と文脈の名前を付けたスケジュールグループに、ジョブごとのスケジュールを持つ。呼び出しのたびに、文脈の受け取る側がイベントを読むキューへ、メッセージを直接置く。イベントバスは通らない。
モジュール [context-service](../context-service/README.ja.md) は、入力 `jobs` のうち方式が `queue` のジョブについて、このモジュールを呼ぶ。

| リソース | 中身 |
|---|---|
| スケジュールグループ `<environment>-<name>` | 文脈のスケジュール。ジョブごとに1つあり、ジョブの名前が付く |
| キュー `<name>-jobs-undelivered` | Scheduler がポリシーどおりに再試行しても文脈のキューに渡せなかった呼び出し。エラーはメッセージの属性になる |
| ロール `<environment>-<name>-scheduler` | Scheduler が送るときに引き受けるロール。文脈のキューと `<name>-jobs-undelivered` への `sqs:SendMessage` だけを許す |

ジョブのメッセージは、`message.json.tftpl` が書くイベントの封筒である。`type` は `<context>.job.<job>` で、`time` には、呼び出しが予定された時刻を Scheduler が入れる（`<aws.scheduler.scheduled-time>`）。
受け取る側は、呼び出しの事実の ID と封筒の残りの項目を、ジョブとその時刻から作る（`backend/internal/platform/job`）。そのため、同じ呼び出しが2回届いても、受信箱が2回目を捨てる。

各スケジュールは、式の時刻に、柔軟な時間枠なしで動く。タイムゾーンはジョブのものを使い、ジョブが持たなければ UTC を使う。
再試行のポリシーはモジュールが決める。Scheduler は `retry_maximum_event_age_seconds`（既定で1時間）のあいだ、最大で `retry_maximum_attempts` 回（既定で185回）再試行する。この方式のジョブは数分から1時間ごとに動き、時計を見て処理を決めるので、遅れた呼び出しの仕事は次の呼び出しが済ませる。1時間遅れた呼び出しは、もう送る意味がない。
ロールの信頼ポリシーは、環境のアカウントで、文脈のスケジュールグループのためにだけ、Scheduler がロールを引き受けることを許す（`aws:SourceAccount`、`aws:SourceArn`）。
デッドレターキューは SQS が管理するキーで暗号化され、メッセージを14日保存する。モジュール [monitoring](../monitoring/README.ja.md) は、メッセージが入ったときのアラームと、その古さのアラームを、このキューに付ける。

失敗した実行は、受け取る側が処理に失敗したメッセージである。SQS がもう一度届け、それでも失敗すれば、文脈のデッドレターキュー（`<name>-events-dlq`）へ移す。このキューには、もとからアラームがある。

`tests/` のテストは、AWS provider のモックに対してモジュールを plan する。そのため、`make check-all` は AWS アカウントなしでこれを実行する（`validate-terraform`）。
手元の環境は、このモジュールを AWS Emulator に適用する（`infra/local/`）。エミュレーターは、各スケジュールをその時刻に呼び出す。`make job` は、時刻を待たずに、スケジュールのメッセージをすぐキューに置く（[サービスを手元で動かす](../../../docs/guides/run-locally.ja.md)）。

入力、出力、リソースの一覧は、terraform-docs がコードから[英語版](README.md)に書き出す。コードの中の説明は英語なので、一覧は英語版だけにある。

<!-- i18n-source: README.md sha256:6ed862f1157b8d946bd0d5b0e78ba232733700f33cdcf9d309f2fee0d895a40b -->
