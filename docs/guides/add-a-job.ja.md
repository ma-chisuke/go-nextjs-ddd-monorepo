# 定期のジョブを足す

ジョブは、1つの区切られた文脈の仕事のうち、Amazon EventBridge Scheduler のスケジュールが始めるものである（TPL-0036）。まもなく始まる予約のリマインダーがその例である。
ジョブがスケジュールから受け取るのは、名前と時刻だけである。何を相手に仕事をするかは文脈のデータベースから読むので、`contracts/` に契約を持たない。
Scheduler は少なくとも1回届けるので、どのジョブも2回動いて安全なように作る。また、動くあいだは文脈のデータベースでロックを持つ。そのため、1つのジョブの2つの実行が同時に仕事をすることはない。

1つ目の方式の手本は、Reservation のジョブ `remind-organizers` である。`infra/live/_units/contexts/reservation.jobs.json` にはその行がある。`backend/cmd/reservation/main.go` の一覧 `jobs` にはその要素がある。`backend/internal/reservation/module.go` には `NewReminder` がある。ほかに、`internal/adapter/jobs/` のハンドラー、`internal/app/remind_organizers.go` のユースケース `RemindOrganizers`、それらのテストがある。
2つ目の方式の手本は、Reservation のジョブ `summarize-usage` である。同じファイルにはその行がある。`backend/cmd/reservation/main.go` には、一覧 `jobs` の要素とモード `job`（`runJob`）がある。`module.go` には `NewUsageSummary` がある。`internal/adapter/jobs/` にはハンドラー `NewSummarizeUsage` があり、`internal/app/summarize_usage.go` にはユースケース `SummarizeUsage` がある。ほかに、テーブル `room_usage` のストアと、それらのテストがある。
ここで手本に挙げるものは、テンプレートの見本の文脈にある。`make init` が見本を取り除いたリポジトリでは、見本を読める場所をルートの `README.md` が示す。

## 方式を選ぶ

| | 方式 `queue` | 方式 `task` |
|---|---|---|
| 動き方 | スケジュールが文脈のキューにメッセージを置き、文脈の受け取る側が、イベントのあいまにジョブを動かす | スケジュールがジョブ専用の ECS のタスクを起動する。タスクは文脈のコマンドのモード `job <job>` を動かして終わる |
| 1回の実行にかかる時間 | 数秒。受け取る側がメッセージ1つに与える25秒と、キューの可視性タイムアウトの60秒に、十分収まる | 数分から数時間。タスクは自分の CPU とメモリーを持ち、時間の上限もない |
| 頻度 | 数分ごとから1時間ごとまで | 1時間ごとか、それより少なく。毎晩1回などである |
| 遅れた実行や失われた実行の損失 | 小さい。ジョブは時計を見て決めるので、数分後の次の呼び出しが、遅れた呼び出しや届かなかった呼び出しの仕事を済ませる | 大きい。次の実行は、次の夜などのジョブの次の時刻まで来ない。Scheduler は1時間タスクの起動を再試行し、そのあと呼び出しをデッドレターキューに残す。ジョブは自分のデータを見て決めるので、次の実行が失われた実行の仕事を済ませる |
| 稼働時間（TPL-0034） | 稼働時間の外では、受け取る側がタスクを動かさない。夜の呼び出しはキューで待ち、朝の最初の実行が仕事をする。残りの呼び出しには、もう仕事が残っていない | 稼働時間の外でも、その時刻に動く。実行のためにデータベースを再開させる |
| ほかの文脈の API の呼び出し | できる。受け取る側はサービスのタスクなので、サービスのどのプロセスとも同じく、ECS Service Connect を通して `http://<context>:8080` を解決する | できない。ジョブのタスクはどのサービスにも属さず、ECS Service Connect が扱うのはサービスが作るタスクだけである（「Service Connect doesn't support the following: … Standalone tasks」、[Amazon ECS Service Connect components](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-connect-concepts-deploy.html)、2026-12-23 に読んだ） |
| 足されるもの | 受け取る側を持つ文脈なら、一覧の1行。持たない文脈には、先に受け取る側が要る | タスク定義、それを起動するスケジュール、失敗したジョブのルールでの自分の分、実行ごとの Fargate のタスク |

実行が数秒で終わり、遅れても害がないなら、方式 `queue` を選ぶ。ほかの文脈の API を呼ぶジョブも、すべてこの方式にする。
実行が長いとき、専用のメモリーが要るとき、稼働時間の外でもその時刻に動く必要があるときは、方式 `task` を選ぶ。文脈が受け取る側を持たず、それが要らないときも同じである。ただし、どれもジョブが API を呼ばない場合に限る。そのジョブが相手にするものは、文脈のデータベースにある。

## 両方の方式に共通の手順

1. ジョブに名前を付ける。小文字、数字、1つずつのハイフンで書く。`close-the-day` などである。この名前は、スケジュールグループ `<environment>-<context>` の中のスケジュールの名前にもなる。方式 `task` では、タスク定義の名前 `<environment>-<context>-job-<job>` の一部にもなる。
2. `infra/live/_units/contexts/<context>.jobs.json` にジョブの行を足す。中身は、`schedule`（`rate(...)` か `cron(...)`）、cron の式のための `time_zone`、`way` である。`time_zone` は IANA のデータベースの名前で、省くと UTC になる。方式 `task` のジョブは、ワーカーと同じく `cpu` と `memory` も取れる。既定は 256 CPU ユニットと 512 MiB である。

   ```json
   "close-the-day": {
     "schedule": "cron(0 3 * * ? *)",
     "time_zone": "Asia/Tokyo",
     "way": "task"
   }
   ```

   ジョブのない文脈には、このファイルがない。`reservation.jobs.json` の形で、`$comment` とともに書く。そして、`infra/live/_units/contexts/reservation.hcl` と同じように、文脈のユニットにそれを入力 `jobs` として読ませる。

   確認：コマンドのジョブの一覧が同じ方式でジョブを挙げるまで、`make check` は `lint-arch`（`arch/job-list`）で失敗する。一覧には後の手順で足す。ユニットがファイルを読まないときも失敗する。そのため、この行は後の手順と一緒にコミットする。

そのあとは、選んだ方式の手順に従う。

## 方式 queue

1. `internal/app/` にユースケースを書く。形は `RemindOrganizers` にならう。入力は、`Actor`（文脈のプロセス）と `Invocation job.Invocation` を持つ。ユースケースは、仕事のすべてを、トランザクションのポートの `RunJob` に渡す関数の中で行う。`RunJob` は、1つのトランザクションで、呼び出しの事実を文脈の受信箱に記録し、ジョブのロックを取る（`platform/postgres.RunJob`）。そのため、同じ呼び出しの2回目の配信も、ほかの実行がロックを持つあいだの実行も、何も変えない。ユースケースの結果は、`RunJob` が報告する `job.Outcome` を持つ。
   呼び出しの `ScheduledTime` ではなく、時計を見て決める。キューで待った呼び出しは、今の時点で期限の来た仕事をする。`RemindersPerRun` のように1回の実行の仕事に上限を設ける。そうすれば、実行はキューの可視性タイムアウトのうちに十分終わる。残りは次の実行がする。
   トランザクションのポートにまだ `RunJob` のない文脈は、それを Reservation から取る。取るものは、`internal/app/ports.go` のメソッドと、`internal/app/apptest/` の偽物である。もう1つは `internal/adapter/postgres/store.go` のアダプターで、`platform/postgres.RunJob` の上にある。

   確認：入力に型 `job.Invocation` のフィールドを持ち、自分の本体で `RunJob` を呼ばないユースケースがあると、`make check` が `lint-arch`（`arch/job-lock`）で失敗する。

2. `internal/adapter/jobs/` にハンドラーを書く。形は `NewRemindOrganizers` にならう。ハンドラーは、文脈のプロセスとして、呼び出しを渡してユースケースを呼び、ユースケースの結果の outcome を返す。実行について人が知りたいことはログに書く。実行がどう終わったかを示す行は、`platform/job` が書く。
3. ハンドラーを作る関数を `module.go` に足す。形は `NewReminder` にならう。この関数は文脈の `ConsumerDeps` を受け取り、ユースケースをその名前で `usecase.Change` に渡す。変えたものとしては、呼び出しの事実を渡す（`usecase.Changed{Fact: in.Invocation.Fact}`）。これでユースケースの行が呼び出しを示す（TPL-0035）。

   確認：`usecase.Change` を通らずにアダプターへ届くユースケースがあると、`make check` が `lint-arch`（`arch/use-case-line`）で失敗する。

4. `backend/cmd/<context>/main.go` の一覧 `jobs`（`job.List`）にジョブを挙げる。`{Name: "<job>", Way: job.Queue, New: <context>.New<Job>}` である。文脈の受け取る側は、Reservation の `runConsumer` と同じように、イベントのハンドラーと並べて `jobs.Handlers(job.Queue, deps)` を `job.Dispatch` に渡す。
   文脈で最初の方式 `queue` のジョブなら、受け取る側にタイマーも足す。タイマーは、配信がもう届きえない古い呼び出しの事実を、受信箱から消す（`job.InvocationRetention`、29日）。足すものの1つは、`internal/adapter/postgres/queries/inbox.sql` のクエリ `DeleteJobInvocations` である。残りは、`store.go` の `ForgetInvocations` と、`module.go` の `NewInvocationPruner` である。`httpserver.RunWorker` では、受け取る側と並べて `pruner.Run` を渡す。どれも Reservation の形にならう。受け取る側のない文脈には、先にそれを足す。[イベントを変更する](event-changes.ja.md#イベントを購読する)が示すとおり、購読とモード `consumer` である。

   確認：`make check` が `arch/job-list` を通る。クエリを足したら `make gen` を実行し、`make validate-live` も実行する。購読かワーカーのない文脈の方式 `queue` のジョブは、ユニットが拒む。

5. ジョブをテストする。形は `remind-organizers` のテストにならう。`app/apptest` の偽物の上のユースケースのテストは、呼び出しを2回動かし、1回分の効果と `job.HandledBefore` を期待する。ほかの実行がロックを持つあいだにも動かし、効果のないことと `job.LockTaken` を期待する（`remind_organizers_test.go`）。ハンドラーのテストは、ハンドラーが渡すものと書くログを確かめる（`adapter/jobs/jobs_test.go`）。ストアの統合テストは、2つの呼び出しを同時に動かして1回の実行を期待し、1つの呼び出しを2回届ける（`adapter/postgres/remind_integration_test.go`）。中核の文脈なら、`make test-mutation` がユースケースのミュータントを殺す（[ミューテーションテスト](mutation-tests.ja.md)）。

   確認：`make test-integration`。

6. アラームには何も足さない。Scheduler がキューに置けなかった呼び出しは、スケジュールのデッドレターキュー `<context>-jobs-undelivered` に入る。失敗し続ける実行は、文脈のデッドレターキュー `<context>-events-dlq` に入る。どちらにもアラームがある（[アラーム](alarms.ja.md#an-invocation-that-a-schedule-could-not-hand-over)）。
7. 手元のシステムでジョブを動かす。`make up`（動いているあいだなら `make aws-apply`）が、AWS Emulator にジョブのスケジュールを作る。エミュレーターはそれをその時刻に呼び出す。`make job CONTEXT=<context> JOB=<job>` は、ジョブのメッセージをすぐキューに置く（[サービスを手元で動かす](run-locally.ja.md#ジョブを動かす)）。`docker compose logs <context>-consumer` では、ユースケースの行が呼び出しを示す。行 `the job ran` は、`job`、`scheduled_time`、`fact_id` を示す。
8. ジョブを含む最初のデプロイのあと、stg で次のことを確かめる。スケジュール `<job>` がグループ `stg-<context>` にあること。ジョブの行 `the job ran` が、その時刻にロググループ `/stg/<context>` へ出ること。`<context>-jobs-undelivered` が空のままであること。

## 方式 task

1. `internal/app/` にユースケースを書く。形は `SummarizeUsage` にならう。入力は、`Actor`（文脈のプロセス）と、実行が始まった時刻を持つ。`StartedAt time.Time` などで、`job.Invocation` は持たない。モードが実行のあいだずっとジョブのロックを持つので、ユースケースはトランザクションのポートの `Run` を通して仕事をする。トランザクションは1つでも複数でもよい。`RunJob` は通さない。そのロックは、実行がすでに持っているからである。2回動いても安全なことは、ユースケース自身のデータで保つ。締めた日のように、したことを記録し、まだしていないことをする。あるいは、十分な過去にわたって、書くものを毎回計算し直す。そうすれば、次の実行が失われた実行の仕事も済ませる。`SummarizeUsage` は、実行の前の7日の利用実績を毎回書き、数が違う行だけを変える。
   したことを専用のテーブルに残すジョブには、次のものが要る。1つ目は、文脈の `schema.sql` のテーブルとそのクエリーである（[スキーマを変える](change-a-schema.ja.md)）。2つ目は、`internal/app/ports.go` のポート `Stores` にある専用のストアである。3つ目は、`internal/adapter/postgres/store.go` のそのアダプターと、`internal/app/apptest/` のその偽物である。Reservation の `UsageStore` がその形である。ドメインがジョブのために公開する型は、文脈の両方の用語集に行を持つ（`arch/glossary`）。

   確認：`arch/job-lock` が読むのは、入力に型 `job.Invocation` のフィールドを持つユースケースなので、このユースケースは読まない。それでも `RunJob` を通すユースケースは、最初の実行で失敗する。`RunJob` は事実のない呼び出しを拒み、`job.RunTask` は、ハンドラーが `job.Ran` 以外を報告した実行を失敗させるからである。

2. `internal/adapter/jobs/` にハンドラーを書く。形は `NewSummarizeUsage` にならう。ハンドラーは、文脈のプロセスとして、`inv.ScheduledTime` を渡してユースケースを呼ぶ。この値は、実行が始まった時刻である。実行について人が知りたいことはログに書く。ユースケースがエラーを返さなければ、`job.Ran` を返す。
3. ハンドラーを作る関数を `module.go` に足す。形は `NewUsageSummary` にならう。この関数は、コマンドのジョブの一覧の依存（`ConsumerDeps` など）を受け取り、ユースケースをその名前で `usecase.Change` に渡す。変えたものとしては、その ID を渡す。ID を持つものを何も変えないなら、`usecase.Changed{}` を渡す。
4. `backend/cmd/<context>/main.go` の一覧 `jobs` にジョブを挙げる。`{Name: "<job>", Way: job.Task, New: <context>.New<Job>}` である。コマンドにまだモード `job` がなければ、Reservation の `runJob` のように、それを足す。このモードは、後ろにジョブの名前を取る。モードの関数は、方式 `task` のハンドラーを、データベースのロック `postgres.JobLock` とともに `job.RunTask` に渡す。`postgres.JobLock` は、実行のあいだずっとジョブのロックを持つ。`RunTask` は、仕事を終えたときと、ほかの実行がロックを持っていたときは、プロセスを状態 0 で終える。失敗したときは、ほかの状態で終える。コマンドのパッケージのコメントに、このモードとその設定を書く。

   ```go
   // jobService is the name of the process of the mode job in its log and
   // in its traces.
   const jobService = "<context>-job"

   func main() {
       httpserver.Main("<context>", run,
           // The other modes of the command, such as relay and consumer.
           httpserver.Mode{Name: "job", Arg: "<job>", RunArg: runJob})
   }

   // runJob runs the job name of the way task once, under its lock, and
   // ends: the task definition of the job runs it as `job <name>`
   // (TPL-0036).
   func runJob(ctx context.Context, name string, getenv func(string) string, stdout io.Writer) error {
       env := config.NewReader(getenv)
       databaseURL := env.Required("DATABASE_URL")
       logLevel := env.Default("LOG_LEVEL", "info")
       if err := env.Err(); err != nil {
           return err
       }
       logger, err := logging.New(stdout, logLevel, jobService)
       if err != nil {
           return err
       }
       stopTelemetry, err := telemetry.Start(ctx, getenv, jobService, logger)
       if err != nil {
           return err
       }
       defer stopTelemetry()
       pool, err := postgres.Open(ctx, databaseURL)
       if err != nil {
           return err
       }
       defer pool.Close()

       db := postgres.NewDB(pool)
       handlers, err := jobs.Handlers(job.Task, <context>.ConsumerDeps{DB: db, Logger: logger, Now: time.Now})
       if err != nil {
           return err
       }
       return job.RunTask(ctx, "<context>", name, handlers, postgres.JobLock(db), logger)
   }
   ```

   `ConsumerDeps` のない文脈は、ジョブの依存の型を Reservation から取る。1つのジョブの一覧は、1つの依存の型を持つ。この方式のジョブは API を呼ばないので、モードは API のトークンの鍵を読まない。

   確認：`make check` が `arch/job-list` を通る。方式 `task` のジョブを挙げ、`platform/job` の `RunTask` を呼ばないコマンドがあると、`lint-arch`（`arch/job-lock`）で失敗する。

5. ユニットには、`<context>.jobs.json` のジョブの行のほかに何も要らない。モジュール `context-service` が、ジョブのタスク定義とスケジュールを作る。タスク定義は文脈のイメージを使い、コマンドは `job <job>` である。スケジュールはそのタスクをクラスターで起動し、起動先は文脈のサービスと同じサブネットとセキュリティグループである（[context-service の README](../../infra/modules/context-service/README.ja.md#ジョブ)）。タスクが受け取るシークレットは、データベースのものだけである。

   確認：`make validate-live`。モジュールを変えたら `make validate-terraform` も実行する。

6. ジョブをテストする。形は `summarize-usage` のテストにならう。`app/apptest` の偽物の上のユースケースのテストは、ユースケースを2回動かし、1回分の効果を期待する。失われた実行の後の実行も確かめる（`summarize_usage_test.go`）。データベースに対するストアの統合テストも同じことを確かめる（`adapter/postgres/usage_integration_test.go`）。ハンドラーのテストは、ハンドラーが実行の時刻を渡し、ログを書き、`job.Ran` を報告することを確かめる（`adapter/jobs/jobs_test.go`）。統合テストでは、ほかの実行がジョブのロックを持つあいだに、`module.go` のハンドラーと `postgres.JobLock` とともに `job.RunTask` を動かす。2つの実行が同時に動くときと同じ状況である。そして、仕事をする実行が1つと、`nil` で終わって何もしない実行が1つあることを期待する。その後の実行は、また仕事をする（`module_integration_test.go` の `TestTwoRunsOfTheSummaryOfTheUsageWorkOnce`）。中核の文脈なら、`make test-mutation` がユースケースのミュータントを殺す（[ミューテーションテスト](mutation-tests.ja.md)）。
   実行は文脈のすべてのデータを相手に仕事をする。そして、マシンのすべてのチェックアウトの統合テストは、データベース `app_test` を共有する。そのため、統合テストは、ほかのテストが書かない時刻にデータを置く。`summarize-usage` のテストは 2032年3月に置く。また、ロックは専用の名前で取る。別のチェックアウトで動く同じジョブの実行は、同じロックを取るからである。

   確認：`make test-integration`。

7. アラームには何も足さない。モジュール `monitoring` のルール `<environment>-job-failed` は、ジョブのタスク定義のファミリーを文脈のユニットから読む。そして、そのタスクのうち、0 以外の状態で止まったものと、コンテナを起動できなかったものを、アラームのトピックへ送る（[アラーム](alarms.ja.md#a-job-failed)）。Scheduler が起動できなかった呼び出しは `<context>-jobs-undelivered` で待ち、そこにはアラームがある。
8. システムが動いているあいだに（`make up`）、`make job CONTEXT=<context> JOB=<job>` でジョブを手元のシステムで動かす。たとえば `make job CONTEXT=reservation JOB=summarize-usage` である。AWS Emulator は ECS のタスクを動かさないので、手元のシステムにはジョブのスケジュールがない。ターゲットは、`compose.yaml` のサービス `<context>` のコンテナで、その環境とともにモード `job <job>` を動かす。そして、実行の行とジョブの終了状態を表示し、状態が 0 でなければ失敗する（[サービスを手元で動かす](run-locally.ja.md#ジョブを動かす)）。すぐ後の2回目の実行も、また仕事をする。前の実行がロックを手放しているからである。ほかの実行がロックを持つあいだの実行は、ほかの実行がロックを持っていたことを書き、状態 0 で終わる。
9. ジョブを含む最初のデプロイのあと、AWS なしのどの確認も示さないことを stg で確かめる（[AWS にデプロイする](deploy.ja.md#最初の適用で確かめること)）。`summarize-usage` では、スケジュールはグループ `stg-reservation` の `summarize-usage` である。タスク定義は `stg-reservation-job-summarize-usage`、ストリームは `/stg/reservation` の `job-summarize-usage/` である。キューは `reservation-jobs-undelivered`、ロールは `stg-reservation-scheduler` である。
    - グループ `stg-<context>` のスケジュール `<job>` が、その時刻に `stg-<context>-job-<job>` のタスクを起動すること。タスクは状態 0 で終わり、ロググループ `/stg/<context>` の `job-<job>/` で始まるストリームに `the job ran` を書く。
    - `<context>-jobs-undelivered` が空のままであること。そこに入った呼び出しの属性がアクセスのエラーなら、ロール `stg-<context>-scheduler` に足りないステートメントを示す。Scheduler からの `RunTask` について、文書はステートメントを示さないからである。
    - 失敗したタスクがアラームのトピックに届くこと。次のコマンドは、スケジュールと同じように、ジョブのタスクを手で起動する。上書きを付けると、タスクは `job no-such-job` を動かして状態 1 で終わり、ルール `stg-job-failed` がトピックに通知する。上書きを付けなければ、タスクはジョブを動かす。

      ```sh
      aws ecs run-task --cluster stg --launch-type FARGATE --task-definition stg-<context>-job-<job> \
        --network-configuration 'awsvpcConfiguration={subnets=[<a private subnet>],securityGroups=[<the group of the context>,<the group of the services>]}' \
        --overrides '{"containerOverrides":[{"name":"<context>","command":["job","no-such-job"]}]}'
      ```

## 確かめる

- `<context>.jobs.json` の行と一覧の要素が、同じジョブを同じ方式で挙げていること（`make check`）。
- テストが、ジョブを2回動かし、ロックが取られているあいだにも動かすこと（`make test-integration`）。
- `docs/contexts/<context>/` の文脈の README とその翻訳が、Reservation と同じように節「ジョブ」を持つこと。その節は、ジョブ、そのスケジュールと方式、することを示す。
- `make job` で、ジョブが手元のシステムで動くこと。

<!-- i18n-source: add-a-job.md sha256:33076ee5c59a2072eb6df8d09dca2b51b93a3a79cc12590bcb1cff8c5b85b870 -->
