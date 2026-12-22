# 文脈を足す

区切られた文脈は、コード・契約・データベース・文書のどこでも同じ名前を持つ（TPL-0003）。契約とは、API を持つ文脈の API の文書と、イベントを発行するか受け取る文脈の AsyncAPI 文書である。
まず、その名前を小文字の1語に決める。支払いを受け持つ文脈なら `payment` である。名前が Go のパッケージ、スキーマ、2つのロールの接頭辞になるからである。
次に、業務領域の種類と、文脈がリクエストに答えるのか、イベントを受け取るだけなのかを決める。これらによって、何をコピーするかが決まる（[ARCHITECTURE.ja.md](../../ARCHITECTURE.ja.md)）。

- API を持つ補完の文脈なら、Facility をコピーする。トランザクションスクリプトである。Facility は、ドメイン層なしでイベントも発行する。部屋を廃止するユースケースが事実を名指し、部屋の行が、その部屋のイベントの順序を決めるバージョンを持つ。
- 中核の文脈なら、Reservation をコピーする。ポートとアダプターを備えたドメインモデルである。Reservation は、文脈が持ちうるプロセスをすべて持つ。API と、発行するイベントの中継と、Facility のイベントを受け取る側である。後の2つは、コマンドのモードとして動く。
- API を持たない文脈なら、Notification をコピーする。ほかの文脈のイベントを受け取るワーカーで、トランザクションスクリプトで書く。

ここで手本に挙げるものは、テンプレートの見本の文脈である Facility・Reservation・Notification にある。`make init` が見本を取り除いたリポジトリでは、見本を読める場所をルートの `README.md` が示す。

## 手順

1. 文脈の契約を書く。

   API を持つ文脈では、API の文書 `contracts/http/<context>.openapi.yaml` を書く。`facility.openapi.yaml` から、すべての API に共通する部分をコピーする。`info`・`servers`・コメント付きの `security`・セキュリティスキーム `bearer`・2つの応答（`Problem`、`Unauthenticated`）・スキーマ `Problem` と `InvalidParam` である。セキュリティスキームの説明には、宛先として新しい文脈の名前を書く（TPL-0030）。そのうえで操作を書き、どの操作にも 401 の応答を持たせる。

   API の呼び出し元を、文書のルートの `security` の後に `x-callers` で名指す。Facility と同じく、誰であるかを述べるコメントを付ける。フロントエンドが API を呼ぶなら `web` を、API を呼ぶ文脈ならその文脈を挙げる。種類は名前から決まる（TPL-0033）。API が信頼するのは、これらの呼び出し元のトークンだけであり、ほかの発行者のトークンは信頼しない。AWS では、API のセキュリティグループが 8080 で受け入れるのも、これらの呼び出し元のグループだけである（手順6）。名前は `web` か、このリポジトリにあるこの文脈以外の文脈であり、API のクライアントを持つ。フロントエンドなら API の型を import し（[画面を足す](add-a-screen.ja.md)の手順1）、文脈なら文書からクライアントを生成する（手順2）。そのため、呼び出し元はクライアントと同じコミットで名指す。まだ誰も呼ばない API は、最初のクライアントになる呼び出し元を名指し、そのクライアントを同じコミットで足す。

   イベントを受け取る文脈では、`notification.asyncapi.yaml` の形で `contracts/events/<context>.asyncapi.yaml` を書く。受け取るイベントごとに `receive` の操作を置き、発行側の文書のチャネルとメッセージを参照する。イベントを発行もする文脈は、両方を1つの文書に書く。`reservation.asyncapi.yaml` が、Reservation のイベントを送り、`facility.RoomRetired.v1` を受け取るのと同じである。API を持たない文脈には、API の文書がない。文脈の購読は、`make gen` がこの文書から、インフラとハンドラーのそれぞれに向けて書く。ほかに要るものは、[イベントを変更する](event-changes.ja.md#イベントを購読する)にある。

   イベントを発行する文脈では、AsyncAPI 文書を書く。1つのイベントを送るなら `facility.asyncapi.yaml` の形で、いくつも送るなら `reservation.asyncapi.yaml` の形で書く。そして、各イベントの JSON Schema を `contracts/events/<context>/` に書く。書き方は[イベントを足す](event-changes.ja.md#イベントを足す)にある。

   確認：`make check` が、どちらの文書にも `lint-contracts` を実行し、イベントのスキーマに `lint-events` を実行する。`lint-contracts` は、`x-callers` のない API の文書と、規則を破る一覧で失敗する（`callers/*`）。`lint-callers` は、クライアントを持たない名前で失敗する（`callers/no-client`）。

2. 手本の文脈のコードを `backend/internal/<context>/` にコピーし、古い名前を含むものの名前を変える。

   - `module.go`。`Deps` と `NewHandler` を持つ。API の `NewHandler` は `http.Handler` を返し、ワーカーの `NewHandler` は、Notification と同じく `event.Handler`（`platform/event`）を返す。
     各ユースケースは、`platform/usecase` の `usecase.Change`・`usecase.ChangeWithoutResult`・`usecase.Read` のどれかを通して、アダプターの構造体 `UseCases` に入れて渡す。これで、何かを変えるユースケースは誰が何をしたかの行を書く（TPL-0035、[エンドポイントを足す](add-an-endpoint.ja.md)の手順6）。
   - `internal/app/`。ユースケースと業務エラーである。業務エラーのメソッド `Refused` は、拒否とシステムの失敗を区別する。中核の文脈と、ポートを持つ補完の文脈（Notification の `Mailer` など）では、ポートと、`app/apptest/` のメモリ上の偽物も含む。
   - `internal/domain/`。中核の文脈だけに置く。
   - 文脈の型 `Actor`。`domain/actor.go` に置き、ドメイン層のない文脈では `app/actor.go` に置く。操作者はユースケースを実行する者であり、ID と役割を持つ人か、文脈のプロセスである（TPL-0030）。どのユースケースも、操作者を入力のフィールド `Actor` として受け取る。
   - `internal/adapter/http/`。API を持つ文脈だけに置く。変えずに使う `oapi-codegen.yaml` と、`handler.go`・`problems.go`・`problems_test.go` である。`handler.go` の関数 `actor` は、リクエストの呼び出し元からユースケースの操作者を作る。
   - `internal/adapter/postgres/`。`schema.sql`・`queries/`・`sqlc.yaml` である。`sqlc.yaml` の設定 `database`・`analyzer`・`rules` と、末尾のルール `no-unfiltered-write` は、`lint-sqlc` が頼るので変えない。
   - イベントを発行する文脈では、Reservation がイベントのために持つ次のもの。ドメイン層のない文脈では、Facility が持つもの（TPL-0013）。
     - イベントが伝える事実。集約が記録するドメインイベント（`domain/events.go`）か、ドメイン層がなければ、ユースケースが名指す事実である。Facility は、`app/events.go` で `RoomRetired` を名指す。ユースケースは、変更の文が返したバージョンとともに、事実を詰め替えに渡す。どの封筒も、そのバージョンをシーケンスとして運ぶ（TPL-0031）。Facility は、そのバージョンを部屋の行の列 `version` に持つ。
     - `module.go` の `RelayDeps` と `NewRelay`。文脈の送信箱の上に `platform/outbox` の中継を組み立てる。
     - `internal/adapter/event/` の `events.go` と、そのテスト `events_test.go`。`events.go` は `app` のポート `EventMapping` を実装する詰め替えであり、それらの事実をそれぞれ統合イベントに詰め替える（TPL-0031）。`module.go` がこれをユースケースに渡す。
     - `internal/adapter/postgres/` の次のもの。変更の封筒を、その変更と同じトランザクションで送信箱に書くストア `events.go` である。次に、中継がイベントと、待っているいちばん古いイベントの経過時間を取り出す `outbox.go` と `queries/outbox.sql`、インデックス・`GRANT`・コメントを含む `schema.sql` のテーブル `outbox` である。
     - 送信箱の結合テスト `outbox_integration_test.go` と、`store_integration_test.go` のうち各変更のイベントを確かめるテスト。

   生成された `*.gen.go` のファイルはコピーせず、`make gen` を実行する。API を持つ文脈では、`gen-backend.sh` が、ディレクトリ `adapter/http/` と文脈の名前から API の文書を見つける。そして、`x-callers` の呼び出し元を `adapter/http/callers.gen.go` に書く。`NewHandler` は、そこから `apitoken.Trust` で API のトークンの検証器を作る。フロントエンドが API の操作を並べる一覧は、`frontend/src/lib/api/<context>.operations.yaml` である。一覧があれば、`gen-frontend.sh` が一覧の操作の TypeScript の型を `frontend/src/lib/api/<context>.gen.ts` に書く。文脈に画面を持たせるには、[画面を足す](add-a-screen.ja.md)に従う。
   別の文脈への依存を足す前に、相手の API を呼ぶか、相手のイベントで更新する写しを持つかを決める。決め方は、[別の文脈に依存する](depend-on-a-context.ja.md)が示す。ほかの文脈の API を呼ぶには、`internal/adapter/<other>/oapi-codegen.yaml` を足す。中身は Reservation の `adapter/facility/` と同じく、`client: true` と `models: true` である。そのうえで、文脈が呼ぶ操作を `operationId` で `output-options` の `include-operation-ids` に並べる。`make gen` は、そのために `contracts/http/<other>.openapi.yaml` を読む。クライアントが持つのは、一覧の操作とそれらが使う型だけなので、相手の API のほかの操作を変えても、この文脈は何も変わらない（TPL-0033）。別の操作も呼ぶなら、先に一覧へ足し、`make gen` を実行する。`lint-callers` は、一覧のないクライアント（`callers/no-list`）と、文書にない `operationId`（`callers/unknown-operation`）で失敗する。クライアントは、呼び出しのたびに文脈のプロセスのトークンに署名する。`adapter/facility/directory.go` と同じく、`WithRequestEditorFn(signer.Authorize("<other>"))` を使う。`*apitoken.Signer` は、`module.go` が `Deps` で受け取る（TPL-0030）。同じコミットで、`contracts/http/<other>.openapi.yaml` の `x-callers` にこの文脈を名指す。名指すまでは、`lint-callers` がクライアントで失敗し（`callers/not-named`）、相手の API はこの文脈のトークンを 401 で拒む（TPL-0033）。別の文脈から呼ばれる文脈は、自分では文脈を呼ばない。API の文書の `x-callers` が文脈を名指す文脈のクライアントでは、それぞれ `lint-arch` が失敗する（`arch/one-step`）。そのような文脈は、代わりに相手のイベントで更新する写しを持つ（TPL-0033）。
   ワーカーは、Notification と同じく、`internal/adapter/event/` のハンドラーで各イベントのデータを読む。このハンドラーがワーカーのモデル変換装置である。ハンドラーは、文脈のプロセス（`app.ProcessActor("<context>")` か `domain.ProcessActor("<context>")`）としてユースケースを呼ぶ。`NewPruner` の処理も同じである。配信は少なくとも1回であり、1つの事実がイベントの2つのバージョンで届くこともある。そのため、ワーカーのユースケースは、処理した各イベントの `factid` を文脈の受信箱に記録する（TPL-0013、TPL-0031）。受信箱は `schema.sql` のテーブルであり、記録は効果と同じトランザクションの中で行う。受信箱には、`platform/postgres` の2つの形がある。効果がデータベースの中にあるなら、Reservation の `RetireRoom` と同じく `HandleFact` を使う。これは `Run` の中で動き、衝突の後はやり直す。Notification のメールのように効果がデータベースの外にあるなら、`ActOnFact` を使う。やり直すと2回作用してしまうので、これは1回だけ動く（[イベントを変更する](event-changes.ja.md#イベントを購読する)）。API を持つ文脈も、同じようにイベントを読む。Reservation と同じく、`module.go` の `NewEventHandler` がハンドラーを返し、API の `NewHandler` と並ぶ。イベントの個人データを保存するワーカーは、`module.go` の `NewPruner` を通じて、それを期限までに削除する（[個人データを保存する期間を決める](event-changes.ja.md#個人データを保存する期間を決める)）。
   中核の文脈では、その `internal/domain` と `internal/app` を `make/go.mk` の `MUTATION_PACKAGES` に加える。そうすれば、それらのテストがコードの変更に気づくことを `test-mutation` が確かめる（[ミューテーションテスト](mutation-tests.ja.md)）。

   確認：`make check`。`lint-arch` はすべてのルールをディレクトリから導くので、新しい文脈に設定は要らない。

3. コマンド `backend/cmd/<context>/main.go` を書く。`module.go` のパッケージを import してよいのは、このコマンドだけである。
   API・ワーカー・モードのどのプロセスも、`logging.New` でロガーを作り、その `service` に `reservation-relay` のようなプロセスの名前を与える。
   次に、同じ名前で `telemetry.Start` を呼んでトレースとメトリクスを始め、`Start` が返す関数を defer する。この関数は、待っているスパンとメトリクスを送る（TPL-0035）。
   `Start` は、`OTEL_EXPORTER_OTLP_ENDPOINT` などの OpenTelemetry の変数を読む。送り先がなければ、プロセスはスパンを送らず、メトリクスを記録しない。
   テレメトリーのないプロセスに気づくチェックはない。そのプロセスのスパンも、メトリクスも、ログの ID も欠ける。

   - API なら、`cmd/facility/main.go` をもとにする。コマンドは `DATABASE_URL`・省いてよい `DATABASE_READ_URL`・`HTTP_ADDR`・`LOG_LEVEL` を読む。さらに、`apitoken.ReadPublicKeys` を `<context>.NewHandler` に渡す。`NewHandler` は、API の文書が名指す呼び出し元ごとに、公開鍵を `API_TOKEN_PUBLIC_KEY_1_<ISSUER>` から読む。鍵を入れ替える間は、もう1つの鍵を `API_TOKEN_PUBLIC_KEY_2_<ISSUER>` から読む。1つ目の鍵のない呼び出し元が1つでもあれば、API は起動しない。`postgres.OpenDB` でデータベースを開き、`time/tzdata` を import し、`<context>.NewHandler` を `httpserver.Run` で動かす。ほかの API を呼ぶ API は、`cmd/reservation/main.go` と同じく、自分の秘密鍵 `API_TOKEN_SIGNING_KEY` も `apitoken.ReadSigner` で読む。
   - ワーカーなら、`cmd/notification/main.go` をもとにする。コマンドはさらにキュー（`EVENTS_QUEUE_URL`）とリージョン（`AWS_REGION`）を読み、`awsconfig.Load` で AWS SDK の設定を読み込む。そして、`platform/awsevents` の受け取る側を、文脈のハンドラーとともに `httpserver.RunWorker` の中で動かす。文脈に `NewPruner` があれば、そのジョブも並べて動かす。`httpserver.RunWorker` は、ヘルスチェックにも答える。
   - API の隣のワーカーは、Reservation の `relay` と `consumer` のように、同じコマンドのモードにする。`httpserver.Main` に `httpserver.Mode{Name: "<mode>", Run: ...}` を渡す。イベントを発行する文脈は、中継をこのモードとして持つ。`cmd/reservation/main.go` の `runRelay` をもとにする。`runRelay` はさらにバス（`EVENT_BUS_NAME`）とリージョン（`AWS_REGION`）を読み、中継を動かす前にバスがあることを確かめる。API を持ち、イベントを受け取る文脈は、受け取る側をこのモードとして持つ。同じファイルの `runConsumer` をもとにする。`runConsumer` は、Notification のワーカーと同じように、`NewEventHandler` のハンドラーを動かす。

   確認：ほかのパッケージが `module.go` のパッケージを import すると、`make check` が失敗する（`arch/module-import`）。
   この手順から手順6までは、`lint-infra-live` でも失敗する。`backend/cmd/` の各ディレクトリは、空であっても、`contexts` にその名前があり、ユニットを持たなければならない。一方、`contexts` に書けるのはコマンドを持つ文脈だけである。そのため、コマンドは手順6のユニットと同じコミットに入れる。

4. 文脈にスキーマとロールを与える。`db/bootstrap.sql` の Facility の部分をコピーし、`facility` を文脈の名前に置き換える。中身は、ロール `<context>_owner` と `<context>_runtime`、所有者のロールが所有するスキーマとそれに対する実行時のロールの権限、両方のロールの検索パス `<context>, extensions` である。2つのロールのパスワードを `db/local.sql` に足す。そのうえで、[スキーマを変える](change-a-schema.ja.md)のとおりに `schema.sql` を書き、各テーブルについて `<context>_runtime` への `GRANT` を含める。

   ```sh
   make db-up        # 2つのファイルをもう一度実行し、すべてのスキーマを適用する
   make gen-db-docs  # docs/generated/db/<context>/ を書く
   ```

   PostgreSQL がこの2つのファイルを自分で実行するのは、データディレクトリを作るときだけである。そのため、すでにある手元のデータベースでは `make db-up` がそれらを実行する。
   Git のワークツリーでは、`make db-up` は別のチェックアウトが起動したコンテナを作り直してしまう。代わりに `make db-server` を実行し、作業に専用のデータベースを与える。`PGDATABASE=<name> tools/scripts/db.sh init` が、そのデータベースを作り、2つのファイルを実行し、すべてのスキーマを適用する。

5. 文脈のプロセスを手元のシステムで動かす。プロセスごとのサービスを `compose.yaml` に置き、`ARCHITECTURE.md` の[プロセス](../../ARCHITECTURE.ja.md#プロセス)の節のとおりに名前を付ける。文脈のどのサービスも、`<<: *context-service`、`backend` からビルド引数 `CONTEXT` に文脈の名前を渡してビルドするイメージ、実行時のロールの `DATABASE_URL`、`postgres` への依存を持つ。`DATABASE_URL` は `postgres://<context>_runtime:<context>_runtime@postgres:5432/app?sslmode=disable` である。

   - API は、`reservation` の形のサービス `<context>` である。そのポートをループバックアドレスで公開する。書き方は `127.0.0.1:${<CONTEXT>_PORT:-<port>}:8080` で、変数名には文脈の名前を大文字で入れる。ポートは、見本の 18081 と 18082 のように、20000 より小さく、ほかのサービスが公開していないものを選ぶ。`make test-api-fuzz` は 20000 以上のポートで API を起動し、32768 以上のポートはシステムが自分で割り当てるからである。ほかの API を呼ぶなら、サービスはその API ごとに `FACILITY_API_URL: http://facility:8080` のようなベース URL と、そのサービスへの依存を持つ。[サービスを手元で動かす](run-locally.ja.md#システムを起動する)のポートの表には、この API の行を足す。
   - API の環境変数は、手元のシステムにあるすべての発行者の公開鍵を `<<: *api-token-keys` で受け取る。その値は `tools/scripts/stack.sh` が埋める。そのうちどれを信頼するかは、API の文書が決める。ほかの API を呼ぶ API は、自分の秘密鍵 `API_TOKEN_SIGNING_KEY: ${LOCAL_API_TOKEN_SIGNING_KEY_<CONTEXT>:-}` を持つ。その文脈の名前は `tools/scripts/stack.sh` の `token_issuers` に足し、そのスクリプトが鍵を作る。公開鍵の行 `API_TOKEN_PUBLIC_KEY_1_<CONTEXT>: ${LOCAL_API_TOKEN_PUBLIC_KEY_<CONTEXT>:-}` も、Reservation と同じく足す。足す先は、`compose.yaml` の先頭にある `x-api-token-keys` である。
   - イベントを発行する文脈の中継は、`reservation-relay` の形のサービス `<context>-relay` である。同じイメージを `command: [relay]` で動かす。`DATABASE_URL` に加えて、`x-aws-emulator` の環境変数（`<<: *aws-emulator`）と `EVENT_BUS_NAME: contexts` を持つ。CA のためにボリューム `aws-emulator` を `/aws-emulator` にマウントし、`aws` にも依存する。ポートは公開しない。
   - API を持たない文脈のワーカーは、`notification` の形のサービス `<context>` である。API を持つ文脈の受け取る側は、`reservation-consumer` の形のサービス `<context>-consumer` で、`command: [consumer]` で動く。どちらも、`x-aws-emulator` の環境変数、ボリューム `aws-emulator`、`EVENTS_QUEUE_URL` に書く自分のキューの URL、`aws` への依存を持つ。`infra/local/main.tf` では、[イベントを変更する](event-changes.ja.md#イベントを購読する)のとおりに、`infra/subscriptions/<context>.gen.json` で文脈に購読させる。

   確認：`make up` がすべてのサービスを起動し、どれも正常になるまで待つ。API には、`curl -i http://127.0.0.1:<port>/healthz` が `204 No Content` を返す。

6. AWS での文脈のユニットを用意する（TPL-0014、TPL-0015）。どの環境も同じユニットを持つので、次の変更はどれも1回だけ行い、stg と prd の両方に効かせる。

   - `infra/live/system.hcl` の `contexts` に文脈の名前を足す。この一覧から、ユニット `registry` がその文脈のイメージのリポジトリを作り、ユニット `database` が2つのロールのシークレットを作る。そのパスワードは、データベースを準備するタスクが設定する。
   - `infra/live/_units/contexts/<context>.hcl` を書く。手本の文脈のユニットをコピーし、`name` を変える。そして、その文脈が動かすものと呼ぶものを残す。API なら `api` である。ワーカーなら `workers` で、`command` にそのモード（`["relay"]` や `["consumer"]` など。API のない文脈では `[]`）を書く。発行側なら `publishes_events = true` である。受け取る側なら `subscription` で、`infra/subscriptions/<context>.gen.json` を読み込む。定期のジョブを持つ文脈は、ユニットの隣の `<context>.jobs.json` を入力 `jobs` として読む。Reservation のユニットと同じ形である（[定期のジョブを足す](add-a-job.ja.md)）。すべてのジョブが自分のタスクで動く文脈には、ワーカーも API も要らない。これら以外に要る権限は、Notification の `ses:SendEmail` のように `iam_statements` に書く。`calls` は、手本のどのユニットにもあるとおり、それが読む一覧とともに残す。`working_hours = local.env.working_hours` も残す。稼働時間のある環境では、これにより文脈の各サービスが、自分を止めて起動するスケジュールされたアクションを得る（TPL-0034、[AWS にデプロイする](deploy.ja.md#稼働時間)）。
   - ツリーのどれか1つの `terragrunt.hcl` を、すべての環境の `infra/live/<environment>/contexts/<context>/terragrunt.hcl` にコピーする。`terragrunt.hcl` はどれも同じファイルである。
   - 文脈は自分のセキュリティグループを持ち、文脈の API とワーカーがそれを共有する（TPL-0033）。ユニットは `infra/callers/<context>.gen.json` を読む。このファイルは、`x-callers` でこの文脈を名指す文書を持つ API を挙げ、`make gen` が書く。ユニットは、それらの API のグループを `calls` として渡す。するとモジュールは、文脈からそれらの API の 8080 への送信を許し、各 API にはそれを受け入れさせる。`calls` に API を手で書いてはならない。API のグループが受け入れるのは、その文書が名指す呼び出し元だけである。呼び出し元ごとのルールはその呼び出し元のユニットが足すので、API のユニットには何も要らない。API のない文脈は、8080 で何も受け入れない。
   - ほかの文脈の API を呼ぶなら、その文脈のユニットへの `dependency` を足す。モックの出力には `local.mocks.contexts["<other>"]` を使う。そして、その `api_url` を `environment_variables` に入れる。Reservation のユニットが Facility についてそうしている。この依存は、相手の API のグループも `calls` に渡す。その依存なしに API を挙げる一覧があると、ユニットは `validate-live` と `rehearse-infra` で失敗する。フロントエンドが新しい API を呼ぶなら、`infra/live/_units/web.hcl` にも同じように依存を足す。このユニットは `infra/callers/web.gen.json` を読む。
   - 手本のユニットにあるとおり、ユニット `keys` への `dependency` と、`api` の `secrets` を残す（TPL-0030）。すると API は、文書が名指す呼び出し元の公開鍵を受け取る。文脈が API を呼ぶなら、文脈の秘密鍵も受け取る。API を呼ぶワーカーも秘密鍵を受け取る。そのワーカーの設定に `secrets = dependency.keys.outputs.signing_secrets[local.name]` を書く。中継のように API を呼ばないワーカーは、鍵を受け取らない。API を呼ぶ文脈には、すべての環境の `env.hcl` の `key_generations.api_token` に、`<context> = ["1"]` のような項目も要る。文脈のために `env.hcl` を変えるのは、この1か所だけである（[鍵を入れ替える](replace-a-key.ja.md#鍵の世代)）。
   - 手順4のロールは、AWS では、データベースを準備するタスクが Aurora のマスターユーザーとして作る。このユーザーはスーパーユーザーではない。`db/bootstrap.sql` の Facility の部分は、このユーザーを所有者のロールのメンバーにする。コピーするときは、その部分も残す。
   - `infra/live/_units/monitoring.hcl` に、文脈のユニットへの `dependency` を足す。モックの出力は `local.mocks.contexts["<context>"]` とし、ユニットがモデルの文脈について持つものと同じ形にする。これで、ユニットは文脈のサービス、購読、中継にアラームを与える（[アラーム](alarms.ja.md)）。この依存がないと、`validate-live` と `rehearse-infra` で `Invalid index` により失敗する。アラームのないサービス、デッドレターキュー、ルールがあれば、`rehearse-infra` が失敗する。デッドレターキューのないルールのターゲットでも失敗する（`rehearse/alarms`）。

   ```sh
   make check                                        # lint-infra-live
   make validate-live rehearse-infra test-db-image   # Docker。約5分
   ```

   確認：`backend/cmd/<context>/` のコマンドが `contexts` にあり、`_units/contexts/<context>.hcl` を持ち、すべての環境にユニットを持つまで、`lint-infra-live` が失敗する。ツリーのほかの部分は、[AWS にデプロイする](deploy.ja.md#環境を変える)が説明している。

7. 用語集 `docs/contexts/<context>/glossary.md` と `glossary.ja.md` を書く。見出し行が `| Identifier | Term | Meaning |`（日本語では `| 識別子 | 用語 | 意味 |`）の表を1つ置き、`domain`（補完の文脈では `app`）がエクスポートする型ごとに行を書く。

   確認：エクスポートされた型に行がないと、`make check` が失敗する（`arch/glossary`）。

8. 文脈の README `docs/contexts/<context>/README.md` とその対訳を、Facility・Reservation・Notification の README と同じ形で書く。受け持つもの・業務領域の種類とその理由・API と problem（ないならそのこと）・イベント・決まり・ほかの文脈から必要とするものである。`ARCHITECTURE.md` の区切られた文脈の節が書くとおりに、この文脈をその文書に足す。文脈の表の行、文脈のつながりを描く図での位置、プロセスの節でのそのプロセスである。

9. API を持つ文脈では、`problems.go` の新しい slug ごとに `docs/problems/` のページを書く。そして `make i18n-stamp` を実行する。

   API の操作のどれかが、文書の許すリクエストを、宣言したステータスで拒むなら、その API 専用のブロックを `tools/schemathesis/schemathesis.toml` に置く。そうした答えは JSON Schema からは予測できない。拒むのは、2つのプロパティにまたがる決まりを破るリクエストや、`Idempotency-Key` が以前に別の本文とともに届いたリクエスト（422）である。`If-Match` がないリクエスト（428）と、`If-Match` が古いバージョンを挙げるリクエスト（412）も拒む。ブロックがなければ、`make test-api-fuzz` がそうした拒否をそれぞれ指摘する。ブロックの `title` は、API の文書の `info.title` とまったく同じにする。Schemathesis は、`title` の違うブロックを警告なしに無視する。手本は、このファイルにある Facility と Reservation のブロックである。操作が足すステータスは、[エンドポイントを足す](add-an-endpoint.ja.md)の手順7にある。`Idempotency-Key` を受け取る操作なら、次のようになる。

   ```toml
   [[project]]
   title = "<Context> API"

   # The Idempotency-Key came before with another body: <slug>, 422.
   [[project.operations]]
   include-operation-id = "<operationId>"
   checks.positive_data_acceptance.expected-statuses = ["2xx", "3xx", "401", "403", "404", "409", "422", "429", "5xx"]
   ```

   一覧には、チェックが既定で受け入れるステータスと、決まりのステータスを並べる。

10. 仕上げる。

   ```sh
   make fmt
   make check
   CHECK_SCOPE=changed make check-all
   ```

   `make check-all` は遅いチェックをすべて実行し、10分以上かかる。エージェントのように、1つのコマンドに時間の上限があるときは、分けて実行する。最初は `make lint-sqlc lint-db-docs test-integration test-api-fuzz` である。次は `make validate-live rehearse-infra test-db-image` である。最後は `make smoke` である。

## 欠けているものと、それを教えるチェック

| 欠けているもの | 教えるチェック |
|---|---|
| API を持つ文脈の API の文書 | `make gen` と `gen-check-api`（`gen/no-document`） |
| `handler.go` の操作 | コンパイラー（`lint-go` と `test-go`） |
| API の文書の `x-callers`、または呼び出し元を名指さない一覧、未知の名前、文脈自身、二度書いた名前 | `lint-contracts`（`callers/required`、`callers/unknown`、`callers/own`、`callers/duplicate`） |
| 呼ぶ API の `x-callers` にある文脈や web の名前、または名指された呼び出し元のクライアント | `lint-callers`（クライアントに `callers/not-named`、名前に `callers/no-client`） |
| クライアントが呼ぶ操作の一覧、または一覧の操作が API の文書にあること | `lint-callers`（クライアントかフロントエンドの import に `callers/no-list`、一覧の項目に `callers/unknown-operation` と `callers/duplicate`） |
| API の環境変数にある呼び出し元の公開鍵 | API が起動を拒み、その変数を挙げる。そのため `make up` が失敗する |
| 最新の生成コード | `gen-check-api`（`callers.gen.go` や `infra/callers/<caller>.gen.json` がないときも `gen/missing`）、`gen-check-sqlc`、`gen-check-api-ts`（フロントエンドの新しい一覧の TypeScript の型がないときは `gen/missing`）、`gen-check-events`（新しい受け取る側の購読がないときは `gen/missing`）、`gen-check-edges`（文脈の間のつながりの一覧 `docs/generated/edges.md`） |
| 用語集、またはその行 | `lint-arch`（`arch/glossary`） |
| ユースケースの入力の操作者 | `lint-arch`（`arch/actor-input`） |
| 対訳 | `lint-i18n` |
| 業務エラーの種類に対する problem、またはそのページ | `lint-go`（exhaustive）と、`problems_test.go` のテスト |
| クエリを prepare する `sqlc.yaml` の設定 | `lint-sqlc`（`sqlc/no-db-prepare`） |
| `db/bootstrap.sql` のロールやスキーマ、または `db/local.sql` のパスワード | `make db-up` と、スキーマを適用する `make check-all` の各チェック（`pgschema/apply`） |
| 実行時のロールへの `GRANT` | そのロールで接続する、文脈の結合テスト（`test-integration`） |
| テーブルや列のコメント、またはスキーマの文書 | `lint-db-docs` |
| 文脈が発行するイベントの JSON Schema、または AsyncAPI 文書のそのメッセージ | `lint-events` |
| イベントを発行する文脈の、統合イベントへの詰め替え、送信箱、それらのテスト、または中継 | まだチェックはなく、レビューで見つける（TPL-0013）。`lint-events` が読むのはスキーマと AsyncAPI 文書で、コードは読まない |
| `infra/live/system.hcl` の `contexts` にある文脈の名前、`infra/live/_units/contexts/` にあるユニットの定義、またはある環境のそのユニット | `lint-infra-live` |
| あるユニットが読むのにほかのユニットにない出力、またはモジュールが拒む入力 | `validate-live`、`rehearse-infra` |
| `<context>.jobs.json` の文脈のジョブ、`cmd/<context>` のジョブの一覧、方式 task のジョブのためのモード `job` | `lint-arch`（`arch/job-list`、`arch/job-lock`）、`validate-live` |
| 文脈のユニットの `working_hours` と、そのサービスのスケジュールされたアクション | `rehearse-infra`。値のない入力をユニットの plan が拒む。`rehearse/hours` は、エミュレーター上の stg の各サービスのアクションを読む |
| `infra/callers/<caller>.gen.json` が挙げる API のユニットへの、呼び出し元の `dependency` | `validate-live`、`rehearse-infra`（ユニットの `calls` で `Invalid index`） |
| 文脈のユニットへの、ユニット `monitoring` の `dependency` と、文脈のサービス、デッドレターキュー、ルールのアラーム | `validate-live`（`infra/live/_units/monitoring.hcl` で `Invalid index`）、`rehearse-infra`（`rehearse/alarms`） |
| すべての `env.hcl` の `key_generations.api_token` にある、API の呼び出し元の項目。または、どの API も呼ばない名前の項目 | `rehearse-infra` と、ユニット `keys` の plan。どちらも、該当する名前を挙げる（モジュール `keys` の `generations`） |
| 呼び出し元を API に届かせるルール、またはどの一覧も挙げない 8080 のルール | `rehearse-infra`（`rehearse/callers`）。エミュレーター上の stg のタスクのグループのルールを、`infra/callers/` と比べる |
| `tools/schemathesis/schemathesis.toml` にある API のブロック | `test-api-fuzz`。ブロックがあれば許される拒否を、それぞれ指摘する。`title` が文書の `info.title` と違うブロックは無視され、それに気づくチェックはない |
| `compose.yaml` にある文脈のプロセスのサービス、または `run-locally.md` にあるそのポートの行 | まだチェックはなく、レビューで見つける。`make up`・`make smoke`・`make e2e` が起動するのは、`compose.yaml` にあるサービスだけである |
| 受け取る側の AsyncAPI 文書が受け取るイベントに対する、ハンドラーの case | `lint-go`（exhaustive） |
| 受け取る側の AsyncAPI 文書、または `infra/local/main.tf` の `event-subscription` の呼び出しか、ユニットの `subscription` | まだチェックはなく、レビューで見つける（TPL-0013）。購読がないことに `make smoke` が気づくのは、ワーカーの結果を待つときだけである |
| 文脈の README | まだチェックはなく、レビューで見つける（TPL-0003） |

<!-- i18n-source: add-a-context.md sha256:7d90190d81a0b8420685214c546c995ef70dcce541a6ccc13f5ad2137d1eb5ab -->
