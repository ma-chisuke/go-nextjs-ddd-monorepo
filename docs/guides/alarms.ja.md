# アラーム

モジュール [monitoring](../../infra/modules/monitoring/README.ja.md) は、環境のアラームと、ダッシュボード 1 つと、アラームが通知するトピックを作る（TPL-0035）。
各アラームの説明は、人が次に何をするかを示し、このガイドの見出しで終わる。その見出しの下に、アラームの意味、最初に見る場所、よくある原因がある。
どのしきい値も、環境をその負荷で動かすまでは推測である。しきい値を変えるには、[しきい値を調整する](#しきい値を調整する)に従う。

## 通知を受け取る

どのアラームも、`ALARM` になったときと `OK` に戻ったときの両方で、トピック `<environment>-alarms` へ通知する。デプロイの失敗のルールとジョブの失敗のルールも、同じトピックに通知する。
これらのルールの通知をトピックが拒むと、通知はキュー `<environment>-deployment-failed-undelivered` か `<environment>-job-failed-undelivered` で待つ。このキューのアラームも同じトピックに通知する（[A message in the queue of the undelivered events](#a-message-in-the-queue-of-the-undelivered-events)）。
誰が通知を受け取るかは、`infra/live/<environment>/env.hcl` の `alarm_subscribers` が示す。各要素は、Amazon SNS のプロトコルとエンドポイントの組である。
どちらの環境も空のリストで始まる。そのため、アラームとダッシュボードはあるが、誰にも通知が届かない。

```hcl
alarm_subscribers = [{ protocol = "email", endpoint = "team@example.com" }]
```

1. 環境の `env.hcl` に購読者を足し、デプロイする。
2. SNS がそのアドレスにメールを送る。購読は、誰かがメールのリンクを開くまで待つ。それまで、SNS はそのアドレスへほかに何も送らない。`aws sns list-subscriptions-by-topic` は、その購読を `PendingConfirmation` と示す。
3. アラームを 1 つわざと鳴らし、通知が届くのを確かめる。手順は [AWS にデプロイする](deploy.ja.md#最初の適用で確かめること)が示す。

1 人のアドレスではなく、チームが読むアドレスを書く。このリストはリポジトリの一部だからである。
アラームの通知は、アラームの JSON である。アラームの名前、説明、状態が変わった理由を含む。PromQL のアラームは、違反した系列ごとに通知し、理由を含まない。デプロイの失敗のルールは、独自の JSON を送る。サービス、ECS が示した理由、時刻、次にすることである。ジョブの失敗のルールが送るのは、タスク、そのタスク定義、ECS が示したコードと理由、時刻、次にすることである。

テンプレートのトピックは 1 つで、重要度も、呼び出し（ページング）も、チャットもない。
一部のアラームで誰かを呼び出すには、モジュールに 2 つ目のトピックを足し、その購読者を `env.hcl` に書く。そして、そのアラームの `alarm_actions` に両方のトピックを渡す。新しいトピックとそのキーのポリシーも、最初のトピックと同じく、CloudWatch に発行を許さなければならない。
SNS の通知を受け取れるチャットのサービス（Amazon Q Developer in chat applications など）は、同じトピックを購読する。

## アラームの一覧

アラームの名前は、`stg-service-web-tasks` のように環境で始まる。下の各見出しは、アラームの説明が示す見出しである。説明は英語版の見出しを示すので、見出しは英語のままにする。

### A deployment failed

既定のバスにあるルール `<environment>-deployment-failed` は、ECS のイベント `SERVICE_DEPLOYMENT_FAILED` をトピックに送る。このイベントは、サービスのサーキットブレーカーがデプロイを止め、ECS がサービスを前のタスク定義に戻したことを示す。
古いバージョンが動き、新しいバージョンは動いていない。
デプロイも失敗する。デプロイの最後の手順は、すべてのサービスが安定するまで待ち、安定しないサービスがあればワークフロー `Deploy` のジョブを失敗させる。15 分たってもまだ進行中のサービスも、ジョブを失敗させる。ECS はこれについてイベントを送らない（[AWS にデプロイする](deploy.ja.md#サービスが安定するのを待つ)）。
この通知はアラームではないので、状態を持たない。ワークフローの次の実行がその手順を通れば、すべてのサービスがまた安定したと分かる。

- **最初に見る**のは、ジョブのログのステップ `make deploy` である。安定しないサービスごとに、`infra: <service>:` で始まる行がある。その行が示すのは、理由とデプロイの一覧、最後のイベント、最後に止まったタスクの止まった理由である。次に、サービスのロググループ `/<environment>/<context>` か `/<environment>/web` を見る。ジョブのログが手元にないときは、次のコマンドで同じことを ECS に問い合わせる。

  ```sh
  aws ecs describe-services --cluster stg --services web --query 'services[0].events[:10]'
  aws ecs list-tasks --cluster stg --service-name web --desired-status STOPPED
  aws ecs describe-tasks --cluster stg --tasks <arn> --query 'tasks[].[stoppedReason,containers[].reason]'
  ```

- **よくある原因：** 新しいプロセスが、読むはずの変数やシークレットを得られず、起動時に止まる。Web のタスクが、ロードバランサーのヘルスチェックに通らない。タスクが、イメージを取得できないか、シークレットを読めない。最後のものは、[AWS にデプロイする](deploy.ja.md#最初の適用で確かめること)の「拒まれた呼び出しの見え方」が説明する。
- **そのあと**、プルリクエストで原因を直すか、サービスを壊した変更を戻す。そして、そのマージでもう一度デプロイする。手で戻すものはない。Terraform の state はまだ新しいタスク定義を持つので、次のデプロイは、デプロイするコードのタスク定義へサービスをもう一度更新する。同じデプロイをもう一度実行すると、壊れたバージョンがまた起動する。

stg では、すべてのサービスが安定していても、デプロイのあとのスモークテストが失敗すると、ワークフロー `Deploy` のジョブも失敗する。失敗する手順は `make smoke-deployed` で、原因は次のどちらかである。ブラウザーのシナリオが、人と同じ操作をサイトでできなかった。あるいは、その操作が起こすメールの送信を、ログが記録しなかった。この失敗には通知が来ず、prd はデプロイされない。何を読めばよいかは、[スモークテスト](deploy.ja.md#スモークテストが失敗したとき)が示す。

### Server errors of the site

ロードバランサーへの要求の `server_errors_percent` を超える割合が、5 分続けて毎分 5xx を受けた。5xx を返したのは、Web サーバー（`HTTPCode_Target_5XX_Count`）か、ロードバランサー自身（`HTTPCode_ELB_5XX_Count`）である。後者には、正常なターゲットがないときの 503 などがある。
Web のタスクのサービスがタスクを求めないあいだ、この割合は何も数えない（Container Insights の `DesiredTaskCount`）。稼働時間の外がそうで、ロードバランサーはすべての要求へ 503 を返す（[稼働時間の外](#稼働時間の外)）。

- **最初に見る**のは、ダッシュボードの要求のウィジェットである。これで両者を見分けられる。Web サーバーなら、`/<environment>/web` のレベル `error` の行を探し、1 つの要求のトレースをたどる（[ID からトレースを探す](observe.ja.md#id-からトレースを探す)）。ロードバランサーなら、Web のタスクとターゲットのアラームを見る。
- **よくある原因：** 文脈の API がエラーで答え、ページがそれを 5xx として示す。データベースが一時停止から再開している（15〜30 秒）。正常な Web のタスクがない。

訪問が少ないと、1 つのエラーが大きな割合になる。また、要求のない 1 分は、しきい値を下回るものとして数える。そのため、このアラームは 5 分続けてエラーがあることを求める。

### Unhealthy targets

Web のタスクが、ロードバランサーのヘルスチェック（`/healthz`）に 5 分続けて通らなかった。ロードバランサーのどのノードから見ても通らなかったということである。

- **最初に見る**のは、ターゲットグループが示す理由である。次に、Web のログを見る。

  ```sh
  aws elbv2 describe-target-health --target-group-arn <arn> \
    --query 'TargetHealthDescriptions[].[Target.Id,TargetHealth.State,TargetHealth.Reason,TargetHealth.Description]'
  ```

- **よくある原因：** プロセスが起動したのに答えないか、答えが遅い。タスクのメモリーか CPU が足りない。

このメトリクスはターゲットが登録されている間だけあるので、タスクのない Web のサービスでは、このアラームは `OK` のままである。それはタスクのアラームが見る。

### Fewer tasks than wanted

サービスが、`missing_tasks_minutes`（既定で 10 分）の間、求める数より少ないタスクしか動かさなかった。数は Container Insights の `DesiredTaskCount - RunningTaskCount` で、5 分の期間ごとに読む。
データのない期間は違反として数える。データがないことは、そのサービスについて何も報告されていないことを意味するからである。これは、Container Insights がクラスターのすべてのサービスについて、0 も含めて両方の数を報告することを前提にしている。その文書はこれを示していないので、stg の最初の適用で確かめる（[AWS にデプロイする](deploy.ja.md#最初の適用で確かめること)）。

- **最初に見る**のは、サービスのイベントと、止まったタスクの理由である。[デプロイの失敗](#a-deployment-failed)と同じである。
- **よくある原因：** プロセスが起動してすぐに止まり、ECS が何度も起動し直す。コンテナの理由に `OutOfMemoryError` がある。タスクが、イメージを取得できないか、シークレットを読めない。
- **ほかに鳴るとき：** Container Insights が無効なとき。モジュール `platform` は既定でこれを有効にし、アラームはこれを必要とする（モジュールの `container_insights`）。

タスクを求めないサービスは、求める数だけタスクを動かしている。そのため、環境の稼働時間がタスクを止めても、このアラームは鳴らない（TPL-0034）。ただし、Container Insights が両方の数を 0 として報告する場合に限る。

### Old messages in a queue

受け取る側のキュー `<context>-events` の最も古いメッセージが、5 分続けて `queue_age_seconds`（既定で 15 分）より古かった。
失敗したメッセージは、可視性タイムアウトの間隔で 5 回戻ってきてから、デッドレターキューに移る。また、SQS は、3 回受け取られたメッセージをこのメトリクスから除く。そのため、ここでの古いメッセージは、失敗したものではなく、誰も受け取っていないものである。

- **最初に見る**のは、受け取る側のサービス（`notification-worker` や `reservation-consumer` など）のタスクと、そのログである。
- **よくある原因：** ワーカーのタスクが動いていない。ワーカーが SQS に届かない。ワーカーが処理できるより多くのイベントが来ている。

稼働時間の外では、終わりの時刻がワーカーを止めたあとに、中継がイベントを発行することがある。そのイベントは始まりの時刻まで待ち、夜のうちにこのアラームを鳴らしうる（[稼働時間の外](#稼働時間の外)）。
稼働時間のある環境では、ジョブが通るキューを持つ文脈に、このアラームはない。ジョブのスケジュールは、夜の間も呼び出しをそのキューに置くからである（TPL-0036）。

### A message in a dead-letter queue

受け取る側のデッドレターキュー `<context>-events-dlq` を、2 つのアラームが見る。`<environment>-queue-<context>-events-dlq-messages` は、そこに最初のメッセージが入ると鳴る。`<environment>-queue-<context>-events-dlq-age` は、メッセージがそこで `dead_letter_age_seconds`（既定で 1 日）待つと、もう一度鳴る。待った時間は、メッセージがそこに移ったときから数える。
このメッセージは、ワーカーが 5 回処理に失敗したイベントである。SQS は、購読の保持期間が終わるとそれを削除する。保持期間は、イベントが最初に送られたときから数え、`infra/subscriptions/<context>.gen.json` の `retention_days` が決める。

- **最初に見る**のは、ワーカーのログである。ログは、各試行のエラーを示す。次に読む人から隠さずに、メッセージを読む。

  ```sh
  aws sqs receive-message --queue-url <url of the dead-letter queue> \
    --visibility-timeout 0 --attribute-names All --max-number-of-messages 10
  ```

- **よくある原因：** 受け取る側のコードが扱わない型のイベントである。そのルールとコードが食い違っている（[イベントを変える](event-changes.ja.md)）。データが契約に反している。ワーカーが呼ぶサービス（メールサーバーなど）が拒否した。ジョブを持つ文脈のキュー（TPL-0036）では、メッセージが型 `<context>.job.<job>` のジョブの呼び出しのこともある。その原因は2つある。1つは、受け取る側のコマンドがそのジョブを一覧に持たないことで、`make check` がこれを防ぐ（ルール `arch/job-list`）。もう1つは、ジョブの実行が5回失敗したことで、そのエラーは受け取る側のログがジョブの名前とともに示す。
- **そのあと**原因を直し、メッセージをキューに戻す。ワーカーはそれをもう一度処理する。イベントをもう効かせないなら、メッセージを削除する。コマンドと、処理済みのイベントを受け取る側の受信箱がどう扱うかは、[イベントを送り直す](redeliver-events.ja.md#受け取る側のデッドレターキューから)が示す。

### A message in the queue of the undelivered events

各ルールのターゲットは、届けられなかったものを専用のデッドレターキューに残す。これは受け取る側のデッドレターキューとは別のキューである。購読のルールでは `<context>-events-undelivered` である。デプロイの失敗のルールでは `<environment>-deployment-failed-undelivered`、ジョブの失敗のルールでは `<environment>-job-failed-undelivered` である。
`<environment>-queue-<queue>-messages` は、そこに最初のメッセージが入ると鳴る。`<environment>-queue-<queue>-age` は、メッセージがそこで `dead_letter_age_seconds` 待つと、もう一度鳴る。
このメッセージは、受け取る側のキューに届かなかったイベントか、トピックに届かなかった通知である。EventBridge は最長で 1 日再試行した（ルールを作ったモジュールの `retry_maximum_event_age_seconds`）。再試行で直らないエラーなら、再試行はしていない。

- **最初に見る**のは、メッセージの属性である。属性は、ルール、ターゲット、エラーコード、エラーメッセージを示す（[イベントを送り直す](redeliver-events.ja.md#メッセージがそこにある理由を読む)）。
- **よくある原因：** `NO_PERMISSIONS` は、誰かが Terraform の外で、キューかトピックのポリシー、またはトピックのキーのポリシーを変えたことを示す。`NO_RESOURCE` は、誰かがキューを削除したか作り直したことを示す。`THROTTLING` か `INTERNAL_ERROR` は、SQS か SNS の障害が、再試行の 1 日のあいだ続いたことを示す。
- **そのあと**原因を直し、イベントを送り直す。送り直す元は、アーカイブか手作業である（[イベントを送り直す](redeliver-events.ja.md#届かなかったイベントのキューから)）。デプロイの失敗とジョブの失敗の通知は送り直さない。読んでから、キューを空にする。

### An invocation that a schedule could not hand over

文脈のジョブのスケジュール（TPL-0036）は、文脈のキューに渡せなかったものを、専用のデッドレターキュー `<context>-jobs-undelivered` に残す。
`<environment>-queue-<context>-jobs-undelivered-messages` は、そこに最初のメッセージが入ると鳴る。`<environment>-queue-<context>-jobs-undelivered-age` は、メッセージがそこで `dead_letter_age_seconds` 待つと、もう一度鳴る。
このメッセージは、キューに届かなかった呼び出しである。Scheduler は1時間再試行した（`infra/modules/job-schedules` の `retry_maximum_event_age_seconds`）。再試行で直らないエラーなら、再試行はしていない。ジョブのその回の実行は起きていない。次の呼び出しはいつもどおりジョブを動かす。この方式のジョブは時計を見て処理を決めるので、失われた回の仕事も済ませる。

- **最初に見る**のは、メッセージの属性である。`ERROR_CODE` と `ERROR_MESSAGE` は SQS の答えを、`SCHEDULE_ARN` はスケジュールを、`SCHEDULED_TIME` は呼び出しの時刻を示す。`EXHAUSTED_RETRY_CONDITION` は、再試行のポリシーのどの上限で試行が終わったかを示す。

  ```sh
  aws sqs receive-message --queue-url <url of the queue> \
    --visibility-timeout 0 --attribute-names All --message-attribute-names All --max-number-of-messages 10
  ```

- **よくある原因：** 誰かが Terraform の外で、ロール `<environment>-<context>-scheduler` のポリシーを変えた。誰かが文脈のキューを削除したか、作り直した。SQS か Scheduler の障害が、再試行の1時間のあいだ続いた。
- **そのあと**原因を直し、メッセージを削除する。呼び出しは送り直さない。次の呼び出しがその仕事を済ませるからである。削除を忘れても、古さのアラームが知らせる。

### A job failed

既定のバスにあるルール `<environment>-job-failed` は、方式 `task` のジョブ（TPL-0036）のタスクのうち、0 以外の状態で止まったものと、コンテナーを起動できなかったものを、トピックに送る。ジョブの実行が失敗したか、始まらなかったことを示す。ジョブのロックがほかの実行に取られていた実行は 0 で終わり、何も送らない。方式 `task` のジョブのない環境には、このルールはない。
この通知はアラームではないので、状態を持たず、失敗した実行ごとに 1 つ届く。このジョブは自分のデータを見て処理を決めるので、次の時刻の実行が、失敗した実行の仕事も済ませる。

- **最初に見る**のは、通知である。`task` はタスクの ARN、`taskDefinition` はジョブのタスク定義 `<environment>-<context>-job-<job>` である。`stopCode` と `reason` は、ECS がタスクを止めた理由を示す。次に、ロググループ `/<environment>/<context>` で、`job-<job>/` で始まるストリームを見る。行 `the job failed` が、`job` と `scheduled_time` とともにエラーを示す（[バックエンドを観測する](observe.ja.md#ログのフィールド)）。止まったタスクを ECS がまだ一覧に含めていれば、各コンテナーの状態と理由を次のコマンドで得られる。

  ```sh
  aws ecs describe-tasks --cluster stg --tasks <arn> \
    --query 'tasks[].[stopCode,stoppedReason,containers[].[name,exitCode,reason]]'
  ```

- **よくある原因：** 仕事そのもののエラーで、行 `the job failed` がそれを示す。データベースが、ロックの 3 回の試行（15 秒おき）のうちに答えなかった。一時停止からの再開に時間がかかった場合などである。モードが読むはずの変数やシークレットを得られなかった。タスクが、イメージを取得できないか、シークレットを読めなかった（`TaskFailedToStart`）。最後のものは、[AWS にデプロイする](deploy.ja.md#最初の適用で確かめること)の「拒まれた呼び出しの見え方」が説明する。ジョブがうまく動いたあとにコレクターが 0 以外の状態で止まった場合も、そのタスクが送られる。同じタスクの行 `the job ran` を見れば、そうだと分かる。
- **そのあと**、プルリクエストで原因を直すか、ジョブを壊した変更を戻す。次の時刻より前に仕事を済ませたいときは、ジョブのタスク定義のタスクを手で起動する。そのコマンド `aws ecs run-task` は、[定期のジョブを足す](add-a-job.ja.md#方式-task)が示す。ほかの実行がロックを持つあいだの実行は、何もしない。

### Events that a rule lost

`<environment>-rule-<rule>-lost-events` は、5 分の期間のうちに、ルールが届けることも残すこともできなかったイベントがあると鳴る。届け先はターゲット、残す先はターゲットのデッドレターキューであり、メトリクスは `InvocationsFailedToBeSentToDlq` である。
そのイベントはどのキューにもない。バスのアーカイブが `event_archive_retention_days` のあいだ持つだけで、ほかには残っていない。デプロイの失敗の通知は、二度と戻らない。アーカイブが持つのは、文脈のバスのイベントだけだからである。
文脈のバスのルールでは、アラームは、このメトリクスを 2 通りのディメンションで読んで足す。`EventBusName` と `RuleName` の組と、`RuleName` だけである。こうしたルールがどちらを持つかを、EventBridge の文書は示していない。違うほうだけを読むアラームには、データが決して届かない。
モジュールは `FailedInvocations` にアラームを置かない。ルールが届けられなかったイベントは、ターゲットのデッドレターキューに入るか、どのキューにも入らないかのどちらかである。前者はそのキューのメッセージのアラームが知らせ、後者はこのアラームが知らせる。

- **最初に見る**のは、受け取る側のキューと届かなかったイベントのキューのポリシーである。どちらのポリシーも、ルールに送信を許す（`infra/modules/event-subscription`）。ポリシーは `aws sqs get-queue-attributes --queue-url <url> --attribute-names Policy` で読める。
- **よくある原因：** 両方のキューがイベントを拒んだ。誰かが Terraform の外で、両方のポリシーを変えたか、両方のキューを削除した。
- **そのあと**ポリシーを直し、失われたイベントの時間帯をアーカイブからルールへ再生する（[イベントを送り直す](redeliver-events.ja.md#アーカイブから再生する)）。

### Old events in an outbox

文脈の送信箱で待つ最も古いイベントが、5 分の間 `outbox_age_seconds`（既定で 5 分）より古かった。中継はこの経過時間をゲージ `outbox.oldest_event.age` として報告する。このアラームは、中継のタスクのうち最大の値についての PromQL のアラームである。
中継は 1 つの集約のイベントを順に発行する。そのため、バスが拒んだイベントは、同じ集約の後続のイベントを止める（TPL-0031）。

- **最初に見る**のは、文脈のロググループにある中継のログのエラーと、ダッシュボードの経過時間である。[探すときの名前](observe.ja.md#探すときの名前)のクエリを Query Studio で実行すると、系列が見える。
- **よくある原因：** 中継がバスに届かない。バスが、大きさか形のためにイベントを拒む。

### A silent relay

中継から `outbox.oldest_event.age` の系列が、`outbox_silent_seconds`（既定で 10 分）の間届かなかった。この時間は、PromQL が最後のサンプルをまだ見ている時間の後から数える。
経過時間のアラームは、これを見られない。届かなくなった系列は違反とみなされないからである。

- **最初に見る**のは、中継のタスク、そのログ、文脈のロググループのストリーム `relay-collector/` である。このストリームには、CloudWatch が拒んだ要求をコレクターが書く。
- **よくある原因：** 中継のタスクが動いていない。コレクターがメトリクスを送れない（[最初の適用で確かめること](deploy.ja.md#最初の適用で確かめること)）。中継が送信箱を問い合わせられず、値を報告しない。データベースがない間などである。

`tasks_stop_outside_working_hours = true` なら、モジュールはこのアラームを作らない。スケジュールが止めた中継と、報告をやめた中継を見分けられないからである。

### Database CPU

データベースのインスタンスが、5 分続けて、平均で CPU の `database_cpu_percent`（既定で 90）を超えて使った。

- **最初に見る**のは、ダッシュボードのインスタンスの CPU とキャパシティ、同じくダッシュボードの各サービスの要求の所要時間、遅い要求のトレースである。
- **よくある原因：** スキーマかユースケースの変更のあとの、インデックスを使わないクエリ。キャパシティが応えられるより多い要求。

テンプレートは、データベースのログを書き出さず、Performance Insights も有効にしない。そのため、遅いユースケースを示すのはトレースである。

### Database connections

データベースのインスタンスが、5 分続けて、平均で `database_connections`（既定で 350）を超える接続を持った。
プロセスは各プールに最大 4 つの接続を開くので、既定値はテンプレートのタスクが開く数よりずっと上にある。

- **最初に見る**のは、ダッシュボードの各サービスの動いているタスクである。接続の数は、タスクの数に従う。
- **よくある原因：** タスクが計画よりずっと多い。プロセスがプールの外で接続を開く。

### Database capacity

Aurora Serverless v2 のインスタンスが、15 分続けて、クラスターの最大キャパシティの `database_capacity_percent`（既定で 90）を超えて動いた（`ACUUtilization`）。プロビジョンドのインスタンスには、このアラームはない。

- **最初に見る**のは、ダッシュボードの CPU とキャパシティ、要求の所要時間である。
- **そのあと**環境の `env.hcl` の `database_capacity` の `max_acu` を上げる。または、それを必要とする負荷を探す。探し方は [CPU](#database-cpu) と同じである。

## 稼働時間の外

稼働時間のある環境では、その外でどのサービスもタスクを動かさず、データベースは一時停止する（[AWS にデプロイする](deploy.ja.md#稼働時間)、TPL-0034）。
このときユニット `monitoring` は、モジュールの `tasks_stop_outside_working_hours` を設定する。モジュールは、止めたサービスと壊れたサービスを区別できないアラームを作らない。
stg には稼働時間があり、prd にはない。stg の夜に、各アラームは次のように見える。

| アラーム | 稼働時間の外 |
|---|---|
| [A deployment failed](#a-deployment-failed) | 昼と同じ。稼働時間の外のデプロイはすべてのサービスを起動し、サービスは次の終わりまで動く（[AWS にデプロイする](deploy.ja.md#稼働時間の外のデプロイ)）。 |
| [Server errors of the site](#server-errors-of-the-site) | 鳴らない。ロードバランサーは 503 を返すが、Web のタスクのサービスがタスクを求めないあいだ、割合は何も数えない。Container Insights が数を報告しない分は、昼と同じに数える。報告が一晩なければ、サイトを 5 分再読み込みした人がアラームを鳴らす。 |
| [Unhealthy targets](#unhealthy-targets) | 鳴らない。ロードバランサーは、ターゲットが登録されているときだけ `UnHealthyHostCount` を報告する。データのない期間は、しきい値より下として数える。 |
| [Fewer tasks than wanted](#fewer-tasks-than-wanted) | Container Insights が、求めるタスクと動くタスクを 0 として報告すれば鳴らない。タスクのないサービスについて何も報告しない場合、データのない期間は違反として数える。Container Insights の文書は、どちらなのかを書いていない。報告しない場合は、各サービスのアラームが毎晩鳴り、始まりの時刻に `OK` へ戻る。どちらかは、stg の最初の適用で分かる（[AWS にデプロイする](deploy.ja.md#最初の適用で確かめること)）。 |
| [Old messages in a queue](#old-messages-in-a-queue) | たいていの夜は鳴らない。終わりのアクションは、サービスのあいだで順序を保たない。そのため、中継が最後のイベントを発行する前に、ワーカーが止まることがある。そのイベントは始まりの時刻までキューで待ち、`queue_age_seconds` のあとでアラームを鳴らす。始まりの時刻にワーカーがそれを受け取ると、アラームは `OK` へ戻る。ジョブが通るキューを持つ文脈では作られない。スケジュールは夜の間も呼び出しをそのキューに置き、受け取る側は始まりの時刻に、夜の呼び出しを1つずつ動かす。 |
| [A message in a dead-letter queue](#a-message-in-a-dead-letter-queue)、[A message in the queue of the undelivered events](#a-message-in-the-queue-of-the-undelivered-events)、[An invocation that a schedule could not hand over](#an-invocation-that-a-schedule-could-not-hand-over)、[Events that a rule lost](#events-that-a-rule-lost) | 昼と同じ。EventBridge と Scheduler は、ワーカーの有無によらず受け取る側のキューへ届ける。タスクのないワーカーは、メッセージをデッドレターキューへ移さない。 |
| [A job failed](#a-job-failed) | 昼と同じ。方式 `task` のジョブは、稼働時間の外でもその時刻に動き、その実行が一時停止したデータベースを再開させる。データベースの答えが遅すぎた実行は失敗し、通知する。 |
| [Old events in an outbox](#old-events-in-an-outbox) | 鳴らない。タスクのない中継は経過時間を報告せず、止まった系列は違反にならない。送信箱で待つイベントは、始まりの時刻に発行される。 |
| [A silent relay](#a-silent-relay) | 作られない。昼のあいだ、タスクのない中継は、中継のタスクのアラームが知らせる。動いているのに経過時間を報告しない中継を知らせるものは、何もない。 |
| [Database CPU](#database-cpu)、[Database connections](#database-connections)、[Database capacity](#database-capacity) | 鳴らない。一時停止したインスタンスは、`CPUUtilization` と `ACUUtilization` を 0 として報告し、接続を報告しない。データのない期間は、しきい値より下として数える。 |

稼働時間の終わりに `ALARM` だったアラームのメトリクスが止まることもある。データのない期間をしきい値より下として数えるアラームは、次の評価で `OK` へ戻る。タスクのアラームは、データのない期間を違反として数えるので、始まりの時刻まで `ALARM` のままである。

## しきい値を調整する

しきい値は、モジュールの 1 つの入力 `thresholds` にまとまっている。各既定値の理由は、[モジュールの README](../../infra/modules/monitoring/README.md) にあるその入力の説明が示す。

- すべての環境で変えるなら、`infra/live/_units/monitoring.hcl` でその入力を設定する。

  ```hcl
  thresholds = { queue_age_seconds = 1800 }
  ```

- 1 つの環境だけで変えるなら、`lint-infra-live` が求めるとおり、すべての `env.hcl` にキーを足し、ユニットでそれを入力に渡す。

入力が省いたキーは、既定値のままである。

## 新しいメトリクスにアラームを足す

1. `infra/modules/monitoring/main.tf` で、マップの 1 つにアラームを足す。AWS のメトリクス 1 つなら `metric_alarms`、式なら `math_alarms`、プロセスが OTLP で送るメトリクスなら `promql_alarms` である。名前は環境で始める。説明には、次にすることを書き、このガイドの見出しで終える。データのない期間を何として数えるかを選び、その理由をコメントに書く。しきい値は、既定値の理由とともに `thresholds` に置く。
2. PromQL のアラームは、しきい値をクエリの中に持つ。また、届かなくなった系列は違反とみなされない。系列の `max(...)` を取る。系列の欠如を障害とみなすなら、`absent(...)` の 2 つ目のアラームを足す。
3. このガイドに見出しを足し、`tests/monitoring.tftest.hcl` のアラームの一覧に名前を足す。キューやサービスのように、ある種類のリソースの 1 つずつを見るアラームなら、リハーサルにもそれを確かめさせる（`tools/scripts/infra-alarms.sh`）。
4. `make gen` と `make validate-terraform` を実行する。

モジュールは、見るものをほかのユニットの出力から読み、ほかのモジュールのものを作らない。新しい種類のリソースを見るには、そのモジュールの出力が要る。`infra/live/_units/monitoring.hcl` がそれを渡し、`infra/live/mocks.hcl` がそのモックを持つ。

## アラームをほかへ送る

モジュール `monitoring` は、データの送り先に依存する部分である（TPL-0035）。
メトリクスを別のバックエンドに送る利用者（[データをほかへ送る](observe.ja.md#データをほかへ送る)）は、次のものを置き換える。

- モジュール `infra/modules/monitoring`。新しいバックエンドのアラーム、ダッシュボード、通知の手段で置き換える。または、AWS のメトリクスのアラームはここに残し、PromQL のアラームだけを移す。
- ユニット `infra/live/_units/monitoring.hcl` と、各 `env.hcl` の `alarm_subscribers`。新しいモジュールが別の入力を必要とするときである。
- アラームのリハーサル。`tools/scripts/infra-alarms.sh` と、`tools/scripts/infra.sh` の中のその呼び出しである。これは CloudWatch のアラームを読む。
- このガイド。

アラームが見るものを名指す、ほかのモジュールの出力は残る。新しいモジュールもそれを読める。

<!-- i18n-source: alarms.md sha256:352bfccb98c5e757691d16b8c9bd4b44144f755037b74f9ea1a5abe7363ddc09 -->
