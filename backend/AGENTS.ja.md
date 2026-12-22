# AGENTS.md（backend）

`backend/` で作業するコーディングエージェント向けの指示であり、ルートの [AGENTS.ja.md](../AGENTS.ja.md) に足すものである。地図は [ARCHITECTURE.ja.md](../ARCHITECTURE.ja.md) にある。

## コマンド

| コマンド | 使いどころ |
|---|---|
| `make gen` | `contracts/http/` からサーバーとクライアントを（oapi-codegen）、`schema.sql` と `queries/` から型付きのクエリを（sqlc）、受け取る側の AsyncAPI 文書からその購読を（`tools/cmd/events`）、クライアントの一覧と AsyncAPI 文書から文脈の間のつながりの一覧 `docs/generated/edges.md` を（`tools/cmd/edges`）生成し直す。 |
| `make db-up` | 手元の PostgreSQL を Docker で起動し、すべての `schema.sql` を適用する。 |
| `make db-server` | 手元の PostgreSQL が動いていないときだけ起動し、何も変えない。Git のワークツリーではこれを使う。`make db-up` は、ほかのチェックアウトが起動したコンテナを作り直す。 |
| `make db-plan`、`make db-apply` | 手元のデータベースを各 `schema.sql` の状態にする DDL を表示し、実行する。 |
| `make test-integration` | ビルドタグ `integration` のテストを、手元の PostgreSQL（すべてのスキーマを適用したデータベース `app_test`）と AWS Emulator に対して実行する。 |
| `make aws-server` | AWS Emulator が動いていないときだけ起動し、その CA を `.cache/aws-emulator/ca.pem` にコピーする。 |
| `make aws-apply` | 動いているエミュレーターに、`infra/local/` からイベントバスとキューを作る。エミュレーターが再起動したらこれを実行し、そのあとで中継とワーカーを再起動する。 |
| `make gen-db-docs` | `schema.sql` を変えたあと、`docs/generated/db/<context>/` を書き直す。 |

- `make db-down` は、すべてのチェックアウトの手元のデータを消す。データベースを1つ共有しているからである。
- 手順は、[エンドポイントを足す](../docs/guides/add-an-endpoint.ja.md)・[スキーマを変える](../docs/guides/change-a-schema.ja.md)・[イベントを変更する](../docs/guides/event-changes.ja.md)・[文脈を足す](../docs/guides/add-a-context.ja.md)・[別の文脈に依存する](../docs/guides/depend-on-a-context.ja.md)・[定期のジョブを足す](../docs/guides/add-a-job.ja.md)・[サービスを手元で動かす](../docs/guides/run-locally.ja.md)にある。スキルは `add-endpoint`・`change-schema`・`change-event`・`add-context`・`add-job` である。

## 文脈の中のコードの置き場所

| コード | `internal/<context>/` の下の置き場所 |
|---|---|
| アダプター・ユースケース・ハンドラーの組み立て。各ユースケースは、その名前で `platform/usecase` の `usecase.Change` か `usecase.ChangeWithoutResult` を通ってアダプターに届き、誰が何をしたかの行を書く。何も変えないユースケースは `usecase.Read` を通る（TPL-0035） | `module.go`。import するのは `cmd/<context>` だけ |
| 中核の文脈の決まり・イベント・業務エラーと、型 `Actor`。操作者はユースケースを実行する者であり、ID と役割を持つ人か、文脈のプロセスである。文脈が必要とするなら、人はメールアドレスも持つ（TPL-0030）。誰が予約を変えられるかのような対象による決まりは、操作者を値として受け取る、ドメインの対象のメソッドである。その決まりが拒むと、専用の種類の業務エラーになる | `internal/domain/` |
| 1ファイルに1つのユースケース、ポート、ユースケースのエラー。どのユースケースも `context.Context` のあとに入力を1つ受け取る。入力は構造体であり、そのフィールド `Actor` が実行する者を持つ。役割による決まりは、ユースケースが最初に呼ぶ関数である。その決まりが拒むと業務エラーになり、403 と problem forbidden で応答する。対象による決まりは、ユースケースが対象を読んだらすぐ、その対象についてのほかのどの決まりよりも先に確かめる。`domain` のない文脈は、型 `Actor` をここで宣言する | `internal/app/` |
| strict server の操作と、エラーから problem への対応表。リクエストの呼び出し元を読むのは操作だけであり（`apitoken.CallerFrom`）、操作はそこからユースケースの操作者を作る。呼び出し元のないリクエストは不具合であり、500 で応答する | `internal/adapter/http/` |
| `schema.sql`、`queries/`、生成したクエリ、ストアと、それをユースケースの関数に渡すトランザクション（TPL-0032） | `internal/adapter/postgres/` |
| 変更の封筒を送信箱に書くストアと、送信箱 | `internal/adapter/postgres/` の `events.go` と `outbox.go` |
| ドメインイベントから統合イベントへの詰め替え。`app` のポートの裏に置き、ドメインイベントごとに case を持つ。何も発行しない case もある。発行側でイベントのデータを知る唯一のコードである（TPL-0031） | `internal/adapter/event/`。`module.go` がユースケースに渡す |
| ワーカーが受け取るイベントのハンドラー。データを読み、文脈の言葉で、文脈のプロセスとしてユースケースを呼ぶ（TPL-0030、TPL-0031）。各ジョブ（スケジュールが始める定期の処理）のハンドラー。呼び出しを、文脈のプロセスとしてユースケースに渡す（TPL-0036）。受け取る側が動かす方式 queue のジョブでは、ユースケースは、トランザクションのポートの `RunJob` に渡す関数の中で仕事をする。`RunJob` は、呼び出しの事実を記録し、ジョブのロックを取る。方式 task のジョブは、コマンドのモード `job` がジョブのロックの下で動かす。このユースケースは、実行の時刻を受け取って `Run` を通して仕事をし、自分のデータによって2回動いても安全にする（[定期のジョブを足す](../docs/guides/add-a-job.ja.md)） | `internal/adapter/event/`。`NewHandler` がハンドラーを `event.Handler` として返す。ジョブのハンドラーは `internal/adapter/jobs/` に置く。`module.go` の関数が各ハンドラーを `job.Handler` として返し、`cmd/<context>` のジョブの一覧（`job.List`）がそれを挙げる |
| ほかの文脈の生成したクライアントと、この文脈の言葉への変換。クライアントは、`oapi-codegen.yaml` の `output-options.include-operation-ids` に並べた操作だけを持ち、呼び出しのたびにこの文脈のプロセスのトークンに署名する（`apitoken.Signer.Authorize`） | `internal/adapter/<other>/` |
| 外のサービス（メールサーバーなど）へのポートのアダプター | `internal/adapter/<name>/`。たとえば `adapter/smtp/` |

すべての文脈が使い、どの文脈のものでもないコードは `internal/platform/` に置く。たとえば、接続プール・競合のあとで関数をやり直すトランザクション・イベントを受け取る側の受信箱（`postgres`）、イベントの封筒（`event`）、中継（`outbox`）、AWS のアダプター（`awsconfig`・`awsevents`）である。文脈のジョブ、受け取る側がジョブに渡す呼び出し、コマンドのモード `job` での方式 task のジョブの実行、古い呼び出しの事実の削除（`job`）もここにある。保存期間を過ぎたものの削除（`retention`）と、呼び出し元を示すトークン（`apitoken`）も、ここにある。OpenTelemetry のトレースとメトリクス（`telemetry`）もここにある。`cmd/<context>` は `telemetry.Start` を呼び、ほかの API のクライアントは HTTP クライアントを `telemetry.Client` で包む。slog の呼び出しはどれもコンテキストを渡し、その行に `trace_id` と `span_id` を持たせる。TPL-0035 のフィールドには `platform/logging` のキーを使う（TPL-0035、[バックエンドを観測する](../docs/guides/observe.ja.md)）。

## チェックが守らせる決まり

- `arch/context-import`・`arch/one-step`：ほかの文脈のパッケージを import しない。その API を生成したクライアントで呼ぶか、イベントを使う（TPL-0005）。API の文書の `x-callers` が文脈を名指す文脈は、文脈のクライアント `adapter/<other>/oapi-codegen.yaml` を持たない。そのような文脈は、イベントで更新する写しを持つ。2段目が要るなら、利用者の決定記録で認める。（TPL-0033）
- `arch/module-import`：`module.go` のパッケージを import するのは `cmd/<context>` だけである。（TPL-0005）`arch/job-list`：`cmd/<context>` のジョブの一覧と `infra/live/_units/contexts/<context>.jobs.json` は、同じジョブを同じ方式で挙げる。一覧は、`platform/job` の `job.List` の複合リテラルで書く。ファイルは隣のユニット `<context>.hcl` が入力 `jobs` として読み、ユニットは `jobs` をほかの方法で設定しない。ルールは、各ジョブの名前と方式を、文字列リテラルか `platform/job` の定数として読む。（TPL-0036）
- `arch/platform-import`：`platform/` はどの文脈も import しない。（TPL-0004）`arch/telemetry-import`：`platform/` の外は、OpenTelemetry の API（`otel`・`trace`・`attribute`・`codes`）だけを import する。X-Ray や Datadog のような監視のベンダーのキットは import しない。（TPL-0035）sloglint（`lint-go`）：ログのフィールドのキーはスネークケースであり、TPL-0035 の表のフィールドに、`actor_id` に対する `user_id` のような別名はない。（TPL-0035）
- `arch/layer`：`adapter` は `app` と `domain` を、`app` は `domain` を import し、アダプターどうしは import し合わない。`app` が自分の `adapter/postgres` を import してよいのは、`domain` のない文脈だけである。（TPL-0003、TPL-0004）
- `arch/domain-purity`・`arch/domain-clock`：ドメインは標準ライブラリのうち許したパッケージだけを import し、時計を読まない。時刻と新しい ID は引数で受け取る。（TPL-0004）
- `arch/route-registration`：`net/http` をインポートするパッケージでは、生成コードと `platform/httpserver` の外で `Handle` や `HandleFunc` を呼ばない。代わりに API の文書に操作を足す。（TPL-0007）
- `arch/schema-reference`：SQL には、自分のスキーマの名前も、ほかの文脈のスキーマの名前も書かない。（TPL-0005、TPL-0009）
- `arch/glossary`：`domain`（`domain` のない文脈では `app`）がエクスポートする型には、文脈の両方の用語集に行がある。（TPL-0003）
- `arch/transaction-port`・`arch/transaction-nested`：ユースケースが `Run`・`RunJob`・`ReadStale` に渡す関数は、受け取ったストアのほかにポートを使わない。`Run` も `ReadStale` も使わない。ほかのポートは、トランザクションの前に呼ぶ。ルールが見るのは関数そのものが使うものであり、関数が呼ぶ補助関数の中は見ない。（TPL-0032）`arch/job-lock`：入力に型 `job.Invocation` のフィールドを持つユースケースは、その本体で、トランザクションのポートの `RunJob` を呼ぶ。`platform/postgres` の `RunJob` か `HoldJobLock` を呼んでもよい。ジョブの一覧に方式 task のジョブを持つ文脈のコマンドは、`platform/job` の `RunTask` を呼ぶ。`RunTask` は、実行のあいだずっとジョブのロックを持つ。（TPL-0036）
- `arch/transaction-begin`：`platform/postgres` の外のコードは、`Begin`・`BeginTx`・`BeginFunc`・`BeginTxFunc` や文 `BEGIN` でトランザクションを開かない。テストは、別のトランザクションを演じるために開いてよい。プラットフォームにないトランザクションの形は、`ActOnFact` と同じく `platform/postgres` に置く。（TPL-0032）
- `arch/event-data`：`app` のパッケージは、封筒の `Data` を読まない。データは `internal/adapter/event/` のハンドラーで読み、文脈の言葉の入力にしてユースケースに渡す。（TPL-0031）
- `arch/actor-input`・`arch/actor-context`：ユースケースとは、最初の引数が `context.Context` である次の関数をいう。文脈のパッケージ `app` のエクスポートされた関数と、そのパッケージのエクスポートされた型のエクスポートされたメソッドである。ユースケースは、そのあとに入力を1つ受け取る。入力は構造体であり、型の名前が `Actor` であるフィールド `Actor` を持つ。コンテキストを受け取らない関数と、エクスポートされていない関数は、ユースケースではない。`domain` と `app` のパッケージは、`platform/apitoken` を import せず、`context.Context` の値をメソッド `Value` で読まない。コンテキストは、期限と取り消しのためだけに受け渡す。これらのルールが見るのはパッケージ自身のコードであり、ほかのパッケージの補助関数や、アダプターがコンテキストを読むポートは見ない。（TPL-0030）`arch/use-case-line`：`module.go` は、各ユースケースを `usecase.Change`・`usecase.ChangeWithoutResult`・`usecase.Read` のどれかに渡す。名前は、そのメソッドか関数の名前にする。アダプターは `module.go` を迂回してユースケースに届かない。（TPL-0035）
- `gen-check-api`・`gen-check-sqlc`・`gen-check-events`・`gen-check-edges`：生成コードとつながりの一覧は、`make gen` が書く内容と同じである。（TPL-0007、TPL-0031、TPL-0033）
- exhaustive：受け取る側のハンドラーは、その AsyncAPI 文書が受け取る各イベントに case を持つ（TPL-0031）。`problems_test.go` とともに、業務エラーの種類にはそれぞれ problem があり、problem にはそれぞれ `docs/problems/` のページがあることも守らせる（TPL-0008）。
- `platform/apitest`：API のテストはこのクライアントを通す。クライアントは、すべての応答を API の文書に照らして検証し、どの problem にもトレースの ID が `trace_id` にあることを求め（TPL-0035）、どのリクエストにも役割のない人のトークンを付ける。`As` で作るクライアントは、役割を持つ別の人のトークンを付ける。人のトークンは、アドレス `apitest.Email(person)` を示す。ハンドラーとテストの鍵は、`apitest.PublicKeys` と `apitest.Signer` が渡す。（TPL-0007、TPL-0030）
- `platform/httpserver` と `lint-contracts`（ルール `rule/token-*`）：どの操作も、API の文書が `security: []` と示さない限り有効なトークンを必要とし、応答 401 を宣言する。トークンのないリクエストは、ハンドラーが動く前に 401 と problem unauthenticated を受け取る。`lint-contracts` と `lint-callers` のルール `callers/*`、および `gen-check-api` により、API の文書は、呼び出し元を `x-callers` で名指す。名前は web か自分以外の文脈であり、どれも一度だけ書く。API のクライアント（`adapter/<other>/oapi-codegen.yaml`）を持つ文脈と、API の型をモジュールが import するフロントエンドは、その文書に名指される。名指された呼び出し元は、どれもそうしたクライアントを持つ。`make gen` はその一覧を `adapter/http/callers.gen.go` に書く。アダプターの `NewHandler` は、その一覧と、`cmd/<context>` が `apitoken.ReadPublicKeys` で読む鍵から、`apitoken.Trust` で検証器を作る。呼び出し元の鍵が欠けていれば、起動を拒む。API のテストは同じ `NewHandler` に `apitest.PublicKeys` を渡すので、テストが信頼する発行者は API と変わらない。ほかの文脈のクライアントの `oapi-codegen.yaml` は、文脈が呼ぶ操作を並べる。並べる先は `output-options.include-operation-ids` で、項目は文書の `operationId` である。クライアントはそれらの操作だけを持つ。操作を呼ぶ前に一覧へ足し、`make gen` を実行する。`lint-callers` は、一覧のないクライアント（`callers/no-list`）と、文書にない項目（`callers/unknown-operation`）や二度ある項目（`callers/duplicate`）で失敗する。（TPL-0030、TPL-0033）
- `lint-events`・`lint-events-breaking`：各イベントの JSON Schema は正しい形をしており、その文脈の AsyncAPI 文書にメッセージがあり、そのバージョンを受け取る側が読める形でしか変わらない。それ以外の変更は新しいバージョンにする。発行側の AsyncAPI 文書の封筒は、`sequence` と `factid` を必須とし、`traceparent` を定める。印 `x-personal-data` の付いたプロパティを受け取る文脈は、データを何日間保存するかを宣言する。そのワーカーが保存したものを `PersonalDataRetention` のあとで削除することは、レビューで確かめる。（TPL-0013、TPL-0031）
- `eventtest.AssertMatchesContract`：発行側の詰め替えのテストは、各統合イベントをこれに通す。詰め替えに case のないドメインイベントがあると、その変更は失敗し、詰め替えのテストも失敗する。（TPL-0013、TPL-0031）
- `make check-all` の `lint-sql-plan`・`lint-sqlc`・`lint-db-docs`：スキーマの変更ごとの安全な DDL、prepare できるクエリ、すべてのテーブルと列のコメント。（TPL-0010、TPL-0011、TPL-0023）

<!-- i18n-source: AGENTS.md sha256:5b5a686cbaca6bc65f76527515e49c509cc4e36dc5ae88471e334bccdea6167f -->
