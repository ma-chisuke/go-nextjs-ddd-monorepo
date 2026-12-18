# 文脈を足す

区切られた文脈は、コード・契約・データベース・文書のどこでも同じ名前を持つ（TPL-0003）。契約とは、API を持つ文脈の API の文書と、イベントを発行するか受け取る文脈の AsyncAPI 文書である。
まず、その名前を小文字の1語に決める。支払いを受け持つ文脈なら `payment` である。名前が Go のパッケージ、スキーマ、2つのロールの接頭辞になるからである。
次に、業務領域の種類と、文脈がリクエストに答えるのか、イベントを受け取るだけなのかを決める。これらによって、何をコピーするかが決まる（[ARCHITECTURE.ja.md](../../ARCHITECTURE.ja.md)）。

- API を持つ補完の文脈なら、Facility をコピーする。トランザクションスクリプトである。
- 中核の文脈なら、Reservation をコピーする。ポートとアダプターを備えたドメインモデルである。
- API を持たない文脈なら、Notification をコピーする。ほかの文脈のイベントを受け取るワーカーで、トランザクションスクリプトで書く。

ここで手本に挙げるものは、テンプレートの見本の文脈である Facility・Reservation・Notification にある。`make init` が見本を取り除いたリポジトリでは、見本を読める場所をルートの `README.md` が示す。

## 手順

1. 文脈の契約を書く。

   API を持つ文脈では、API の文書 `contracts/http/<context>.openapi.yaml` を書く。`facility.openapi.yaml` から、すべての API に共通する部分をコピーする。`info`・`servers`・コメント付きの `security`・セキュリティスキーム `bearer`・2つの応答（`Problem`、`Unauthenticated`）・スキーマ `Problem` と `InvalidParam` である。セキュリティスキームの説明には、宛先として新しい文脈の名前を書く（TPL-0030）。そのうえで操作を書き、どの操作にも 401 の応答を持たせる。

   イベントを受け取る文脈では、`notification.asyncapi.yaml` の形で `contracts/events/<context>.asyncapi.yaml` を書く。受け取るイベントごとに `receive` の操作を置き、発行側の文書のチャネルとメッセージを参照する。ワーカーには API の文書がない。文脈の購読は、`make gen` がこの文書から、インフラとハンドラーのそれぞれに向けて書く。ほかに要るものは、[イベントを変更する](event-changes.ja.md#イベントを購読する)にある。

   イベントを発行する文脈では、`reservation.asyncapi.yaml` の形で AsyncAPI 文書を書き、各イベントの JSON Schema を `contracts/events/<context>/` に書く。書き方は[イベントを足す](event-changes.ja.md#イベントを足す)にある。

   確認：`make check` が、どちらの文書にも `lint-contracts` を実行し、イベントのスキーマに `lint-events` を実行する。

2. 手本の文脈のコードを `backend/internal/<context>/` にコピーし、古い名前を含むものの名前を変える。

   - `module.go`。`Deps` と `NewHandler` を持つ。API の `NewHandler` は `http.Handler` を返し、ワーカーの `NewHandler` は、Notification と同じく `event.Handler`（`platform/event`）を返す。
   - `internal/app/`。ユースケースと業務エラーである。中核の文脈と、ポートを持つ補完の文脈（Notification の `Mailer` など）では、ポートと、`app/apptest/` のメモリ上の偽物も含む。
   - `internal/domain/`。中核の文脈だけに置く。
   - 文脈の型 `Actor`。`domain/actor.go` に置き、ドメイン層のない文脈では `app/actor.go` に置く。アクターはユースケースを実行する者であり、ID と役割を持つ人か、文脈のプロセスである（TPL-0030）。どのユースケースも、アクターを入力のフィールド `Actor` として受け取る。
   - `internal/adapter/http/`。API を持つ文脈だけに置く。変えずに使う `oapi-codegen.yaml` と、`handler.go`・`problems.go`・`problems_test.go` である。`handler.go` の関数 `actor` は、リクエストの呼び出し元からユースケースのアクターを作る。
   - `internal/adapter/postgres/`。`schema.sql`・`queries/`・`sqlc.yaml` である。`sqlc.yaml` の設定 `database`・`analyzer`・`rules` と、末尾のルール `no-unfiltered-write` は、`lint-sqlc` が頼るので変えない。
   - イベントを発行する文脈では、Reservation がイベントのために持つ次のもの（TPL-0013）。
     - `module.go` の `RelayDeps` と `NewRelay`。文脈の送信箱の上に `platform/outbox` の中継を組み立てる。
     - `internal/adapter/event/` の `events.go` と、そのテスト `events_test.go`。`events.go` は `app` のポート `EventMapping` を実装する詰め替えであり、各ドメインイベントを統合イベントに詰め替える（TPL-0031）。`module.go` がこれをユースケースに渡す。
     - `internal/adapter/postgres/` の次のもの。変更の封筒を、その変更と同じトランザクションで送信箱に書くストア `events.go` である。次に、中継がイベントを取り出す `outbox.go` と `queries/outbox.sql`、インデックス・`GRANT`・コメントを含む `schema.sql` のテーブル `outbox` である。
     - 送信箱の結合テスト `outbox_integration_test.go` と、`store_integration_test.go` のうち各変更のイベントを確かめるテスト。

   生成された `*.gen.go` のファイルはコピーせず、`make gen` を実行する。API を持つ文脈では、`gen-backend.sh` が、ディレクトリ `adapter/http/` と文脈の名前から API の文書を見つける。`gen-frontend.sh` は、フロントエンドのための API の TypeScript の型 `frontend/src/lib/api/<context>.gen.ts` を書く。文脈に画面を持たせるには、[画面を足す](add-a-screen.ja.md)に従う。
   ほかの文脈の API を呼ぶには、`internal/adapter/<other>/oapi-codegen.yaml` を足す。中身は Reservation の `adapter/facility/` と同じく、`client: true` と `models: true` である。`make gen` は、そのために `contracts/http/<other>.openapi.yaml` を読む。クライアントは、呼び出しのたびに文脈のプロセスのトークンに署名する。`adapter/facility/directory.go` と同じく、`WithRequestEditorFn(signer.Authorize("<other>"))` を使う。`*apitoken.Signer` は、`module.go` が `Deps` で受け取る（TPL-0030）。
   ワーカーは、Notification と同じく、`internal/adapter/event/` のハンドラーで各イベントのデータを読む。このハンドラーがワーカーのモデル変換装置である。ハンドラーは、文脈のプロセス（`app.ProcessActor("<context>")` か `domain.ProcessActor("<context>")`）としてユースケースを呼ぶ。`NewPruner` の処理も同じである。配信は少なくとも1回であり、1つの事実がイベントの2つのバージョンで届くこともある。そのため、ワーカーのユースケースは、処理した各イベントの `factid` を文脈の受信箱に記録する（TPL-0013、TPL-0031）。受信箱は `schema.sql` のテーブルであり、記録は効果と同じトランザクションの中で行う。受信箱の2つの形は、[イベントを変更する](event-changes.ja.md#イベントを購読する)が示す。イベントの個人データを保存するワーカーは、`module.go` の `NewPruner` を通じて、それを期限までに削除する（[個人データを保存する期間を決める](event-changes.ja.md#個人データを保存する期間を決める)）。
   中核の文脈では、その `internal/domain` と `internal/app` を `make/go.mk` の `MUTATION_PACKAGES` に加える。そうすれば、それらのテストがコードの変更に気づくことを `test-mutation` が確かめる（[ミューテーションテスト](mutation-tests.ja.md)）。

   確認：`make check`。`lint-arch` はすべてのルールをディレクトリから導くので、新しい文脈に設定は要らない。

3. コマンド `backend/cmd/<context>/main.go` を書く。`module.go` のパッケージを import してよいのは、このコマンドだけである。

   - API なら、`cmd/facility/main.go` をもとにする。コマンドは `DATABASE_URL`・省いてよい `DATABASE_READ_URL`・`HTTP_ADDR`・`LOG_LEVEL` を読む。API が信頼するトークンの発行者（`API_TOKEN_ISSUERS` と `API_TOKEN_PUBLIC_KEYS_<ISSUER>`）も、`apitoken.ReadVerifier` で読む。`postgres.OpenDB` でデータベースを開き、`time/tzdata` を import し、`<context>.NewHandler` を `httpserver.Run` で動かす。ほかの API を呼ぶ API は、`cmd/reservation/main.go` と同じく、自分の秘密鍵 `API_TOKEN_SIGNING_KEY` も `apitoken.ReadSigner` で読む。
   - ワーカーなら、`cmd/notification/main.go` をもとにする。コマンドはさらにキュー（`EVENTS_QUEUE_URL`）とリージョン（`AWS_REGION`）を読み、`awsconfig.Load` で AWS SDK の設定を読み込む。そして、`platform/awsevents` の受け取る側を、文脈のハンドラーとともに `httpserver.RunWorker` の中で動かす。文脈に `NewPruner` があれば、そのジョブも並べて動かす。`httpserver.RunWorker` は、ヘルスチェックにも答える。
   - API の隣のワーカーは、Reservation の `relay` のように、同じコマンドのモードにする。`httpserver.Main` に `httpserver.Mode{Name: "<mode>", Run: ...}` を渡す。イベントを発行する文脈は、中継をこのモードとして持つ。`cmd/reservation/main.go` の `runRelay` をもとにする。`runRelay` はさらにバス（`EVENT_BUS_NAME`）とリージョン（`AWS_REGION`）を読み、中継を動かす前にバスがあることを確かめる。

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
   - API は web のトークンを信頼する。そのため、`API_TOKEN_ISSUERS: web:people` と `API_TOKEN_PUBLIC_KEYS_WEB: ${LOCAL_API_TOKEN_PUBLIC_KEYS_WEB:-}` を持つ。後者の値は `tools/scripts/stack.sh` が埋める。ほかの API を呼ぶ API は、自分の秘密鍵 `API_TOKEN_SIGNING_KEY: ${LOCAL_API_TOKEN_SIGNING_KEY_<CONTEXT>:-}` を持つ。その文脈の名前は `tools/scripts/stack.sh` の `token_issuers` に足し、そのスクリプトが鍵を作る。呼ばれる API は、`API_TOKEN_ISSUERS` に `<context>:process` を足す。公開鍵は `API_TOKEN_PUBLIC_KEYS_<CONTEXT>: ${LOCAL_API_TOKEN_PUBLIC_KEYS_<CONTEXT>:-}` に置く。Facility が Reservation について持つものと同じである。
   - イベントを発行する文脈の中継は、`reservation-relay` の形のサービス `<context>-relay` である。同じイメージを `command: [relay]` で動かす。`DATABASE_URL` に加えて、`x-aws-emulator` の環境変数（`<<: *aws-emulator`）と `EVENT_BUS_NAME: contexts` を持つ。CA のためにボリューム `aws-emulator` を `/aws-emulator` にマウントし、`aws` にも依存する。ポートは公開しない。
   - API を持たない文脈のワーカーは、`notification` の形のサービス `<context>` である。`x-aws-emulator` の環境変数、ボリューム `aws-emulator`、`EVENTS_QUEUE_URL` に書く自分のキューの URL、`aws` への依存を持つ。`infra/local/main.tf` では、[イベントを変更する](event-changes.ja.md#イベントを購読する)のとおりに、`infra/subscriptions/<context>.gen.json` で文脈に購読させる。

   確認：`make up` がすべてのサービスを起動し、どれも正常になるまで待つ。API には、`curl -i http://127.0.0.1:<port>/healthz` が `204 No Content` を返す。

6. AWS での文脈のユニットを用意する（TPL-0014、TPL-0015）。どの環境も同じユニットを持つので、次の変更はどれも1回だけ行い、stg と prd の両方に効かせる。

   - `infra/live/system.hcl` の `contexts` に文脈の名前を足す。この一覧から、ユニット `registry` がその文脈のイメージのリポジトリを作り、ユニット `database` が2つのロールのシークレットを作る。そのパスワードは、データベースを準備するタスクが設定する。
   - `infra/live/_units/contexts/<context>.hcl` を書く。手本の文脈のユニットをコピーし、`name` を変える。そして、その文脈が動かすものと呼ぶものを残す。API なら `api` である。ワーカーなら `workers` で、`command` にそのモード（`["relay"]` など。API のない文脈では `[]`）を書く。発行側なら `publishes_events = true` である。受け取る側なら `subscription` で、`infra/subscriptions/<context>.gen.json` を読み込む。これら以外に要る権限は、Notification の `ses:SendEmail` のように `iam_statements` に書く。
   - ツリーのどれか1つの `terragrunt.hcl` を、すべての環境の `infra/live/<environment>/contexts/<context>/terragrunt.hcl` にコピーする。`terragrunt.hcl` はどれも同じファイルである。
   - ほかの文脈の API を呼ぶなら、その文脈のユニットへの `dependency` を足し、その `api_url` を `environment_variables` に入れる。Reservation のユニットが Facility についてそうしている。フロントエンドが新しい API を呼ぶなら、`infra/live/_units/web.hcl` にも同じことをする。
   - 手順4のロールは、AWS では、データベースを準備するタスクが Aurora のマスターユーザーとして作る。このユーザーはスーパーユーザーではない。`db/bootstrap.sql` の Facility の部分は、このユーザーを所有者のロールのメンバーにする。コピーするときは、その部分も残す。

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
| 最新の生成コード | `gen-check-api`、`gen-check-sqlc`、`gen-check-api-ts`（新しい API の文書の TypeScript の型がないときは `gen/missing`）、`gen-check-events`（新しい受け取る側の購読がないときは `gen/missing`） |
| 用語集、またはその行 | `lint-arch`（`arch/glossary`） |
| ユースケースの入力のアクター | `lint-arch`（`arch/actor-input`） |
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
| `tools/schemathesis/schemathesis.toml` にある API のブロック | `test-api-fuzz`。ブロックがあれば許される拒否を、それぞれ指摘する。`title` が文書の `info.title` と違うブロックは無視され、それに気づくチェックはない |
| `compose.yaml` にある文脈のプロセスのサービス、または `run-locally.md` にあるそのポートの行 | まだチェックはなく、レビューで見つける。`make up`・`make smoke`・`make e2e` が起動するのは、`compose.yaml` にあるサービスだけである |
| 受け取る側の AsyncAPI 文書が受け取るイベントに対する、ハンドラーの case | `lint-go`（exhaustive） |
| 受け取る側の AsyncAPI 文書、または `infra/local/main.tf` の `event-subscription` の呼び出しか、ユニットの `subscription` | まだチェックはなく、レビューで見つける（TPL-0013）。購読がないことに `make smoke` が気づくのは、ワーカーの結果を待つときだけである |
| 文脈の README | まだチェックはなく、レビューで見つける（TPL-0003） |

<!-- i18n-source: add-a-context.md sha256:974bf6bc31f948f8f0f36722b9eca10bfc2040bf15418aada54bc6366dc5afb1 -->
