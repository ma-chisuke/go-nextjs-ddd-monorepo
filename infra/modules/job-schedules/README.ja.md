# job-schedules

文脈1つのジョブのスケジュールを作るモジュールである（TPL-0036）。
Amazon EventBridge Scheduler は、環境と文脈の名前を付けたスケジュールグループに、ジョブごとのスケジュールを持つ。
方式 `queue`（1つ目の方式）のジョブでは、呼び出しのたびに、文脈の受け取る側がイベントを読むキューへメッセージを直接置く。イベントバスは通らない。
方式 `task`（2つ目の方式）のジョブでは、呼び出しのたびに、ジョブのタスク定義から ECS のタスクを1つ起動する。
モジュール [context-service](../context-service/README.ja.md) は、入力 `jobs` のジョブについてこのモジュールを呼び、方式 `task` のジョブごとにタスク定義を作る。

| リソース | 中身 |
|---|---|
| スケジュールグループ `<environment>-<name>` | 文脈のスケジュール。ジョブごとに1つあり、ジョブの名前が付く |
| キュー `<name>-jobs-undelivered` | Scheduler がポリシーどおりに再試行しても、文脈のキューに渡せなかった呼び出しや、起動できなかったタスク。エラーはメッセージの属性になる |
| ロール `<environment>-<name>-scheduler` | Scheduler が動くときに引き受けるロール。許すのは次のものだけである。方式 `queue` のジョブのための、文脈のキューへの `sqs:SendMessage`。方式 `task` のジョブのタスク定義のファミリーへの `ecs:RunTask`（環境のクラスターに限る）、起動したタスクへの `ecs:TagResource`、文脈の実行ロールとタスクのロールへの `iam:PassRole`（渡す先は ECS に限る）。`<name>-jobs-undelivered` への `sqs:SendMessage` |

方式 `queue` のジョブのメッセージは、`message.json.tftpl` が書くイベントの封筒である。`type` は `<context>.job.<job>` で、`time` には、呼び出しが予定された時刻を Scheduler が入れる（`<aws.scheduler.scheduled-time>`）。
受け取る側は、呼び出しの事実の ID と封筒の残りの項目を、ジョブとその時刻から作る（`backend/internal/platform/job`）。そのため、同じ呼び出しが2回届いても、受信箱が2回目を捨てる。
失敗した実行は、受け取る側が処理に失敗したメッセージである。SQS がもう一度届け、それでも失敗すれば、文脈のデッドレターキュー（`<name>-events-dlq`）へ移す。このキューには、もとからアラームがある。

方式 `task` のジョブのスケジュールは、クラスターを対象にする。起動するのは、ジョブのタスク定義のタスク1つである。起動先は Fargate で、文脈のサービスと同じプライベートサブネットとセキュリティグループを使い、パブリックアドレスは持たない。タスクには、タスク定義のタグと ECS が管理するタグが付く。
モジュールは、このスケジュールに入力を与えない。[EcsParameters](https://docs.aws.amazon.com/scheduler/latest/APIReference/API_EcsParameters.html) には、コンテナのコマンドや環境の項目がない。ターゲットの `Input` が ECS に対して何をするかも、読んだどのページにも書かれていない。[Target](https://docs.aws.amazon.com/scheduler/latest/APIReference/API_Target.html) が書くのは「For all other target types, a JSON is not required.」だけである（どちらも 2026-12-23 に読んだ）。そのため、タスク定義のコマンドは文脈のコマンドのモード `job <name>` であり、タスクは予定された時刻を知らない。
Scheduler が再試行するのは `RunTask` の呼び出しだけである。起動してから失敗したタスクや、コンテナを起動できなかったタスクは、モジュール [monitoring](../monitoring/README.ja.md) の失敗したジョブのルールを通して、アラームのトピックに届く。
読んだ範囲の Scheduler の文書には、`RunTask` のためのステートメントが書かれていない。Amazon ECS デベロッパーガイドは、EventBridge のルールがタスクを起動するときのロールについて、ステートメントを挙げている（「Amazon ECS EventBridge IAM Role」）。そこで、このロールにも同じステートメントを持たせた。対象は、文脈のタスク定義、クラスター、ロールに絞った。Scheduler がこれ以上を求めるかどうかは、stg への最初の適用で分かる。

各スケジュールは、式の時刻に、柔軟な時間枠なしで動く。タイムゾーンはジョブのものを使い、ジョブが持たなければ UTC を使う。
再試行のポリシーはモジュールが決める。Scheduler は `retry_maximum_event_age_seconds`（既定で1時間）のあいだ、最大で `retry_maximum_attempts` 回（既定で185回）再試行する。方式 `queue` のジョブは数分から1時間ごとに動き、時計を見て処理を決めるので、遅れた呼び出しの仕事は次の呼び出しが済ませる。1時間遅れた呼び出しは、もう送る意味がない。
ロールの信頼ポリシーは、環境のアカウントで、文脈のスケジュールグループのためにだけ、Scheduler がロールを引き受けることを許す（`aws:SourceAccount`、`aws:SourceArn`）。
デッドレターキューは SQS が管理するキーで暗号化され、メッセージを14日保存する。モジュール [monitoring](../monitoring/README.ja.md) は、メッセージが入ったときのアラームと、その古さのアラームを、このキューに付ける。

`tests/` のテストは、AWS provider のモックに対してモジュールを plan する。そのため、`make check-all` は AWS アカウントなしでこれを実行する（`validate-terraform`）。
手元の環境は、方式 `queue` のジョブについて、このモジュールを AWS Emulator に適用する（`infra/local/`）。エミュレーターは、各スケジュールをその時刻に呼び出す。`make job` は、時刻を待たずに、スケジュールのメッセージをすぐキューに置く。方式 `task` のジョブは、`make job` がそのコンテナで動かす（[サービスを手元で動かす](../../../docs/guides/run-locally.ja.md)）。

入力、出力、リソースの一覧は、terraform-docs がコードから[英語版](README.md)に書き出す。コードの中の説明は英語なので、一覧は英語版だけにある。

<!-- i18n-source: README.md sha256:8e23ffbc7e5256bffc9794b104f319be14b4735090647722e16e26496eb32278 -->
