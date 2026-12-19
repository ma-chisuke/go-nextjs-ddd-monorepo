# エンドポイントを足す

エンドポイントは、文脈の API の文書の操作として始まり、`make check` が通ったときに完成する。
手順では、文脈 `<context>` のファイルを名指しする。各層が何を持つかは [ARCHITECTURE.ja.md](../../ARCHITECTURE.ja.md) にある。
Facility のようにドメイン層のない補完の文脈では、手順3を飛ばす。
ここで手本に挙げるものは、テンプレートの見本の文脈である Facility・Reservation・Notification にある。`make init` が見本を取り除いたリポジトリでは、見本を読める場所をルートの `README.md` が示す。

## 手順

1. `contracts/http/<context>.openapi.yaml` に操作を書く。パス・`operationId`・`summary`・パラメーター・本文と、操作が返しうるすべての応答である。4xx と 5xx の応答は、どれも `#/components/responses/Problem` を参照する。説明は英語で書く。

   文書はルートで呼び出し元のトークンを必須としており、操作はそのトークンを必要とする（TPL-0030）。そのため、操作はほかの操作と同じく `"401": $ref: "#/components/responses/Unauthenticated"` で答える。誰でもトークンなしで呼べる操作は `security: []` と示し、その理由を説明に書く。

   ある役割を持つ人だけが呼べる操作がある。Facility で部屋を登録するのはスタッフだけである。そうした操作は、`"403": $ref: "#/components/responses/Problem"` と problem [forbidden](../problems/forbidden.ja.md) で答え、その役割を説明に書く。`tools/scripts/api-fuzz.sh` が API を呼ぶトークンにもその役割を与える（変数 `roles`）。そうすれば、`test-api-fuzz` でその操作が動く（手順10）。
   1つの対象を変える操作で、変えられる人が一部に限られるものもある。Reservation で予約を変更できるのは主催者だけである。そうした操作は、文脈の problem とともに `"403"` で答え、誰が変えられるかを説明に書く。`api-fuzz.sh` のトークンは1人の人を示す。その人が、1回の実行の対象を作り、持ち主としてそれを変える。

   確認：`make check` が `lint-contracts` と `lint-contracts-breaking` を実行する。`lint-contracts` は、`operationId` のない操作、`application/problem+json` でないエラーの応答、トークンを必要とするのに 401 で答えない操作で失敗する。新しい操作は、どのクライアントとの互換性も壊さない。既存の操作を変えるときは、[API を変更する](api-changes.ja.md)を読む。

2. コードを生成する。

   ```sh
   make gen
   ```

   oapi-codegen が、文脈のサーバー `internal/adapter/http/api.gen.go` を書き直す。
   ほかの文脈にあるこの API のクライアントは、呼び出し元が並べた操作だけを持つ（TPL-0033）。クライアントの例は、Reservation の `internal/adapter/facility/client.gen.go` である。フロントエンドのための API の TypeScript の型 `frontend/src/lib/api/<context>.gen.ts` も同じである。そのため `make gen` がこれらを書き直すのは、変更が一覧にある操作か、その操作が使う型に及ぶときだけである。
   新しい操作は、どの一覧にもない。その操作を呼ぶ呼び出し元が、先に自分の一覧へ `operationId` を足し、`make gen` をもう一度実行する。文脈が足す先は、クライアントの `oapi-codegen.yaml` の `output-options.include-operation-ids` である。フロントエンドが足す先は、`frontend/src/lib/api/<context>.operations.yaml` である。

   確認：ビルドが `missing method <Operation>` で失敗する。`handler.go` が、操作を実装する型が生成された `StrictServerInterface` を満たすことを確かめているからである。`make check` は、これを `lint-go` と `test-go` で報告する。フロントエンドが呼ぶ操作を変えると、`lint-frontend-types` も失敗する。失敗するのは、文書に合わなくなった呼び出しのそれぞれである。それらの呼び出しは同じプルリクエストで直す。文書にない `operationId`（変更で名前を変えた操作など）を一覧が挙げていれば、`lint-callers` が失敗する（`callers/unknown-operation`）。

3. 中核の文脈では、`internal/domain/` に決まりを書く。新しい決まりは、現在時刻を含む値を受け取り、値・イベント・新しい `Kind` の `*domain.Error` を返す関数かメソッドである。その `Kind` は `Kinds()` に加える。テストは素の関数呼び出しで書く。

   対象による決まりは、1つの対象を変えることを一部の人にだけ許す。この決まりには対象の状態が要るので、操作者を値として受け取る、ドメインの対象のメソッドとして書く。`Reservation` の `MayReschedule` と `MayCancel` がその例である（TPL-0030）。この決まりが拒むと、専用の種類の `*domain.Error` になる。テストでは、操作者を値として渡す。決まりが通す人、ほかの人、決まりが挙げる役割それぞれを持つ人、別の役割を持つ人、文脈のプロセスで確かめる。

   確認：ドメインが、許してあるパッケージの一覧にないパッケージを import すると（`arch/domain-purity`）、または時計を読むと（`arch/domain-clock`）、`make check` が失敗する。

4. `internal/app/` にユースケースを書く。
   中核の文脈では、ユースケースは、ユースケースをまとめる型のメソッドとして専用のファイルに置く。Reservation では `Reservations` がその型である。ユースケースは、まずデータベースを使わないポートに尋ねる。部屋の一覧、時計、ID の生成器がそうである。次に、データベースの処理を1つのトランザクションの関数として実行する。使うのは、`ports.go` のポート `Transactions` の `Run` である（TPL-0032）。関数は、そのトランザクションのストアを受け取る。関数はドメインが必要とするものを読み、ドメインを呼び、結果を保存する。続いて、ドメインが返したドメインイベントをイベントのストアで保存する。新しい種類のドメインイベントには、先に統合イベントとその契約が要る。[イベントを変更する](event-changes.ja.md#イベントを足す)に従う。外から新しく必要になったものはポートのメソッドにし、アダプターがそれを実装する。

   - `Run` は、別のトランザクションとの競合のあと、関数を最初からやり直す。実行は3回までである。そのため、関数が触れるのはストアだけであり、ほかのポートには触れない。関数は外のものを変えず、結果を戻り値で返す。最後の実行の結果は、`app.go` の `inTransaction` が返す。実行を使い切ると、ユースケースは業務エラー `KindTooManyConflicts` を返す。API は、それに [too-many-conflicts](../problems/too-many-conflicts.ja.md) で応答する。
   - クライアントが読んだバージョンは、関数の中で比べる。違えば古いバージョンの業務エラーであり、やり直しても結果は変わらない。
   - 別の文脈を必要とするユースケースは、関数より先にその文脈へ問い合わせる。判断の根拠となるものは、関数の中で読み直す。
   - 分離レベルは read committed である。決まりを守るのは、行のバージョンとスキーマの制約である。判断は、関数が読むだけで書かない行に依ることがある。その行を守る制約がなければ、分離レベル serializable か、その行のロックが要る。`platform/postgres` は `Serializable()` を提供する。ポートの `Run` にオプションを足し、アダプターがそれを渡す。
   - 直前の変更が欠けていてもよい読み取りは、`ReadStale` で行える。その関数が受け取るストアは、読むことしかできない。人が今したことを見せる読み取りは、`Run` で行う。

   ユースケースは、`context.Context` のあとに入力を1つ受け取る。入力は `RegisterRoomInput` のようなユースケース専用の構造体であり、そのフィールド `Actor` が、ユースケースを実行する者を持つ。実行する者は、ID と役割を持つ人か、文脈のプロセスである（TPL-0030）。型 `Actor` は `internal/domain/` にあり、補完の文脈では `internal/app/` にある。ユースケースは、実行する者をこのフィールドからだけ読み、コンテキストからは読まない。
   役割による決まりは、Facility の `mayRegisterRoom` のような文脈の関数である。ユースケースはほかの何よりも先にそれを呼ぶ。この関数は、役割を持たない操作者（人でも文脈のプロセスでも）を業務エラーで拒む。そのエラーの種類に、`problems.go` は forbidden で応答する（手順7）。この関数は直接テストする。役割を持つ人、役割のない人、別の役割を持つ人、文脈のプロセスで確かめる。
   対象による決まり（手順3）は、ユースケースが対象を読んだらすぐに確かめる。クライアントが読んだバージョンや対象の状態など、その対象についてのほかのどの決まりよりも先である。そのため、対象を変えられない操作者は、何を送っても拒まれ、対象を読んでわかる以上のことを知らない。

   確認：ここでのユースケースは、最初の引数が `context.Context` である、`app` のエクスポートされた関数やメソッドである。それがフィールド `Actor` を持つ入力を1つだけ受け取るのでなければ、`make check` は失敗する（`arch/actor-input`）。`domain` や `app` がコンテキストの値を読んでも失敗する（`arch/actor-context`）。

   ユースケースは、`internal/app/apptest/` の偽物を使って `internal/app/` でテストする。偽物の `Run` は関数をコピーの上で実行し、関数が nil を返したときだけコピーを残す。`Meanwhile` を使うと、関数の実行中に別のトランザクションがコミットする。こうして、2回目の実行をテストで確かめられる。
   補完の文脈では、入力を確かめて生成したクエリを呼ぶメソッドである。
   ドメインの決まりではないユースケースのエラーは、新しい `app.Kind` の `*app.Error` にし、その種類を `app.Kinds()` と、`app.Error` のメソッド `Refused` の switch に加える。
   `Refused` は、その種類が呼び出し元に起因する拒否か（名前が使われている、など）、システムの失敗か（ほかの文脈が応答しない、など）を答える。ユースケースの行は、これをもとに `refused` か `failed` を書く（手順6）。`*domain.Error` は常に拒否である。

5. ユースケースが読み書きするものに合うクエリがなければ、`internal/adapter/postgres/queries/<table>.sql` に足す。クエリは `-- name: <Name> :one`（または `:many`、`:exec`）の行に続けて書き、もう一度 `make gen` を実行する。
   中核の文脈では、ストアの新しいメソッドを `adapter/postgres/store.go` に実装する。ストアは、1つのトランザクションのクエリを使い、行をドメインの値に詰め替える。関数が読んだあとで行が変わっていたら、書き込みは `platform/postgres` の `ErrConflict` を返す。すると、関数はやり直される。たとえば、関数が読んだバージョンを `WHERE` に挙げた `UPDATE` が、どの行も変えなかった場合である。
   同じインターフェースを実装するメモリ上の偽物にも、そのメソッドを足す。Reservation では `internal/app/apptest/`、Facility では `internal/adapter/postgres/postgrestest/` である。
   テーブルを変える必要があれば、先に[スキーマを変える](change-a-schema.ja.md)に従う。

   確認：`make check` が `gen-check-sqlc` を実行し、コンパイラーはメソッドの欠けた偽物をそれぞれ挙げる。さらに、`make lint-sqlc` がクエリをスキーマに対して prepare し、`make test-integration` が結合テストを実行する（手順 10）。

6. ユースケースをアダプターに渡す。`internal/adapter/http/handler.go` の `UseCases` に、ユースケースの型のフィールドを足し、`module.go` でそれを設定する（TPL-0035）。

   - 何かを変えるユースケースは、そのメソッドか関数の名前で `usecase.Change(deps.Logger, "<Name>", <use case>, <changed>)` を通す。エラーだけを返すユースケースは `usecase.ChangeWithoutResult` を通す。
     `<changed>` は入力と結果を受け取り、ユースケースが変えたものの ID（`usecase.ID(<id>)`）を持つ `usecase.Changed` を返す。ID を持つものを何も変えなかったときは空にする。
     これで各呼び出しは、[バックエンドを観測する](observe.ja.md#ユースケースの行)のとおり、結果とともに誰が何をしたかの行を1つ書く。
   - 何も変えないユースケースは `usecase.Read(<use case>)` を通し、行を書かない。

   確認：`make check` は次のときに失敗する（`arch/use-case-line`）。`app` のユースケースを `module.go` が3つのどれにも渡さないとき、渡した名前がユースケースの名前でないとき、アダプターが `module.go` を迂回してユースケースを呼ぶときである。`module.go` が設定しなかった `UseCases` のフィールドがあると、`NewHandler` はエラーを返す。

   `internal/adapter/http/handler.go` に操作を実装する。コンパイラーが求めるメソッドは、まず同じファイルの `actor(ctx)` で、リクエストの呼び出し元から操作者を作る。`actor` は `apitoken.CallerFrom` を読む。メソッドは、操作者と生成されたリクエストをユースケースの入力に詰め替え、`UseCases` のフィールドを通してユースケースを呼び、結果を生成された応答に詰め替える。業務エラーは、同じファイルのほかの操作と同じやり方で返す。`problems.go` が、そのエラーを対応する problem に変える。

7. 新しい種類の業務エラーに problem を与える。`internal/adapter/http/problems.go` に、新しい slug・タイトル・ステータスを持つ `problem.Type` を足し、switch にその種類の case を足す。ステータスは、操作が API の文書で宣言しているものにする。ページ `docs/problems/<slug>.md` をほかのページと同じ形で書き、対訳 `docs/problems/<slug>.ja.md` も書いて、`make i18n-stamp` を実行する。

   JSON Schema ではすべての決まりを書けないので、操作は、文書が許すリクエストの一部を拒む。拒むのは、2つのプロパティにまたがる決まりを破るリクエストや、`Idempotency-Key` が以前に別の本文とともに届いたリクエスト（422）である。`If-Match` がないリクエスト（428）と、`If-Match` が古いバージョンを挙げるリクエスト（412）も拒む。それぞれの problem のステータスを、`tools/schemathesis/schemathesis.toml` にある操作の `positive_data_acceptance` に足し、決まりを理由として書き添える。足さなければ、`test-api-fuzz` がそうした拒否をそれぞれ指摘する（手順10）。
   操作は、その API の `[[project]]` ブロックの下に、`[[project.operations]]` ブロックとして置く。`[[project]]` ブロックの `title` は、API の文書の `info.title` とまったく同じにする。Schemathesis は、`title` の違う `[[project]]` ブロックを警告なしに無視し、指摘は残る。新しい API のブロックの形は、[文脈を足す](add-a-context.ja.md)の手順9にある。

   役割による決まりが拒んだときの problem には、専用のページは要らない。その種類には、どの API も共有する `problem.Forbidden` で応答する。対象による決まりが拒んだときは、403 の専用の problem とそのページを用意する。Reservation の [not-the-organizer](../problems/not-the-organizer.ja.md) がその例である。

   確認：switch にその種類がない間（`lint-go` のリンター exhaustive）と、ページがない間（`problems_test.go` のテスト）、`make check` は失敗する。

8. `internal/adapter/http/handler_test.go` で、`platform/apitest` のクライアントを通して操作をテストする。成功するリクエストと、操作が返しうる problem ごとのリクエストを送る。クライアントはすべてのリクエストに役割のない人のトークンを付け、`As(<id>, <roles>...)` は役割を持つ別の人のトークンを付けるクライアントを返す。役割を必要とする操作には、役割のない人と、文書の `x-callers` が名指す各文脈のプロセス（`apitest.Bearer` とプロセスのトークン）を 403 で拒むことのテストを書く。Facility の `TestOnlyStaffRegistersARoom` がその例である。ほかの文脈のプロセスは、操作が動く前に API が 401 で拒む（TPL-0033）。対象による決まりのある操作には、拒むことそれぞれを 403 で確かめるテストと、決まりが通す人それぞれのテストを書く。Reservation の `TestOnlyTheOrganizerChangesAReservation` がその例である。操作を `TestEveryOperationNeedsAToken` にも足す。このテストは、トークンなし（`apitest.WithoutToken()`）と、別の API に宛てたトークンで操作を送る。

   確認：`make check` がテストを実行する。クライアントはすべての応答を API の文書に照らして検証するので、文書にないステータス・欠けたヘッダー・形の違う本文は、テストを失敗させる。
   クライアントは、リクエストのトレースの ID を `trace_id` に持たない problem でも失敗する。problem が `httpserver.ResponseError` を通れば、`problem.Write` がこの ID を加える（TPL-0035）。
   ログの行は、`InfoContext` などでリクエストのコンテキストを渡して書き、トレースの ID を持たせる。コンテキストがあるのに渡さない slog の呼び出しは、`lint-go` で失敗する。

9. 文脈の文書を更新する。`docs/contexts/<context>/README.md` の操作の表と、変更が `domain`（補完の文脈では `app`）からエクスポートした型ごとの `glossary.md` の行である。対訳も変え、`make i18n-stamp` を実行する。

   確認：エクスポートされた型の行が両方の用語集にない間（`arch/glossary`）と、対訳が古い間（`lint-i18n`）、`make check` は失敗する。

   操作を画面に出すときは、[画面を足す](add-a-screen.ja.md)に従う。

10. 仕上げる。

    ```sh
    make fmt
    make check
    make lint-sqlc test-integration test-api-fuzz   # エンドポイントの遅いチェック（Docker）。約1分
    ```

    遅いチェックのすべては、CI がプルリクエストで実行する（`make check-all`）。これには10分以上かかるので、作業の途中で実行するのは、この3つである。

    確認：`test-api-fuzz` は、Schemathesis が文書から生成したリクエストを、チェックアウトからビルドした API に送る。送るのは、文書の例、各制約を両側から試すリクエスト、生成したリクエスト、それらを続けて送る一連のリクエストである。指摘は、文書が許さない答えか 5xx である。指摘の読み方、そのリクエストの送り直し方、どちらの側を直すかの決め方は、[API を変更する](api-changes.ja.md#文書から生成したリクエストで-api-を確かめる)にある。

<!-- i18n-source: add-an-endpoint.md sha256:34aebc0da51bcb23f4aa0dd380137d7b19e878d9c50f1510bfd810be09d427de -->
