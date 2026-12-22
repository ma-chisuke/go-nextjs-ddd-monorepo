# イベントを変更する

`contracts/events/<context>/<Name>.v<N>.json` にあるイベントの JSON Schema は、そのイベントを受け取る文脈との契約である（TPL-0013）。
受け取る側は、スキーマの1つのバージョンに合わせて書かれており、発行側が変わったあとも、そのバージョンのイベントを読み続ける。
`make check` の2つのチェックが、この契約を守る。`lint-events` は、各スキーマが正しい形をしているかを調べる。`lint-events-breaking` は、各スキーマをベースブランチ上のバージョンと比べ、そのバージョンの受け取る側が読めなくなる変更で失敗する。
ここで手本に挙げるものは、テンプレートの見本の文脈である Facility・Reservation・Notification にある。`make init` が見本を取り除いたリポジトリでは、見本を読める場所をルートの `README.md` が示す。

## 封筒

イベントは、CloudEvents 1.0 の封筒に入って運ばれる。封筒は `backend/internal/platform/event` の `event.Envelope` であり、その `data` はイベントの JSON Schema が定めるものである。
封筒は、CloudEvents の属性のほかに、3つの拡張属性を持つ（TPL-0031）。

- `sequence`：`subject` が指す集約の、イベントが伝える変更のあとのバージョン。`event.Sequence` は、これを19桁で書き、足りない桁は先頭に 0 を置く。そのため、2つの `sequence` を文字列として比べた順は、変更の順と一致する。変更と同じトランザクションの中で、ユースケースは、変更の SQL 文が返したバージョンを詰め替えに渡す。詰め替えは、それを封筒に書く。
- `factid`：イベントが伝える事実の ID。同じ事実を伝える封筒は、どれも同じ値を持つ。一方、`id` は1つの封筒を識別する。受け取る側は、受信箱で `factid` によって重複を除く。
- `traceparent`：変更を引き起こしたリクエストの、W3C のトレースコンテキスト（TPL-0035）。発行側のイベントのストアが、変更のコンテキストから書き込む。中継は、その子のスパンでイベントを発行し、受け取る側は、それを引き継ぐスパンでイベントを処理する。詰め替えもユースケースも、これには触れない。省略できる。受け取る側は、これがない封筒や、W3C Trace Context が受け付けない値を持つ封筒を、新しいトレースで処理する。

中継は、1つの `subject` のイベントを `sequence` の順に発行する。同じ subject のより前のイベントが送信箱で待っているあいだは、そのイベントを発行しない。ほかの subject のイベントは先へ進む（TPL-0031）。
その先のバスは順序を約束しない（TPL-0013）。
状態を保つ受け取る側は、`sequence` を状態と一緒に保存し、手元の `sequence` より低いイベントを捨てる。
`time` は、変更がいつ起きたかを、読む人に伝える。2つの `time` を比べる規則はない。

## 変更の仕方

そのバージョンを受け取る側がどれも読み続けられる変更は、そのバージョンのファイルに直接書く。

- 新しいプロパティ。必須かどうかは問わない。受け取る側は、知らないものを無視する。
- 必須に変わったプロパティ。
- `description`・`title`・`examples`・`$comment`・`deprecated`・`x-personal-data` の変更。

`reservation.ReservationCancelled.v1` の `reason` は、そのような変更である。廃止された部屋の予約を Reservation が取り消すようになったとき、バージョン1のファイルへ足した省略できるプロパティである。これを読まない受け取る側は、それを無視する。その変更より前の Notification がそうである。今の Notification は、Reservation が以前に発行したイベントで値がなければ、理由は示されていないと読む。このプロパティは、値を `description` に並べ、`enum` を持たない。`enum` に値を足すと新しいバージョンになるからである（`events/keyword-changed`）。受け取る側は、知らない値も、理由が示されていないと読む。

それ以外の変更は、イベントの新しいバージョンにする。

1. `<Name>.v<N>.json` を、同じディレクトリの `<Name>.v<N+1>.json` にコピーし、コピーのほうを変更する。古いファイルは、そのまま残す。新しいファイルの名前は、新しいバージョンの型 `<context>.<Name>.v<N+1>` から決まる。
2. [イベントを足す](#イベントを足す)のとおりに、新しいバージョンのメッセージを AsyncAPI 文書に足す。
3. すべての受け取る側が新しいバージョンを読むようになるまで、両方のバージョンを発行する。古いスキーマには `"deprecated": true` を付ける。これは互換性を保つ変更である。そのうえで、[受け取る側をそれぞれ移し](#受け取る側を新しいバージョンに移す)、[古いバージョンを削除する](#バージョンを削除する)。

## 受け取る側を新しいバージョンに移す

発行側が両方のバージョンを発行している間、1つの事実の2つの封筒は同じ `factid` を持つ。そのため、両方を受け取る側でも、受信箱によって効果は1回になる（TPL-0031）。
次の手順は、それぞれを別の変更にし、リリースしてから次に進む。

1. ハンドラーに、新しいバージョンの case を足す。AsyncAPI 文書はまだそのバージョンを受け取らないので、定数がない。型は、`case "reservation.ReservationConfirmed.v2":` のように文字列で書く。コードを購読より先に変えるのは、case のないイベントがデッドレターキューに行き着くからである。
2. 受け取る側の AsyncAPI 文書に、新しいバージョンの `receive` の操作を、古いバージョンの操作と並べて足し、`make gen` を実行する。case の文字列は、新しい定数に置き換える。ここからは、両方のバージョンを受け取る。1つの事実の2つのイベントは、別々の時点でルールを通る。そのため、購読を古いバージョンから新しいバージョンへ一度に切り替えると、両方とも受け取れないことがある。
3. 古いバージョンの操作を文書から外し、`make gen` を実行する。定数がなくなるので、case には古いバージョンの型を文字列で書く。そのバージョンのイベントが、まだキューで待っていることがあるからである。
4. 古いバージョンのイベントがキューからなくなったら、その case を、データの構造体とともに削除する。残った case に気づくチェックはない。

## バージョンを削除する

イベントのバージョンは、リポジトリのどの AsyncAPI 文書も受け取らなくなったら削除できる（TPL-0031）。それ以外のスキーマのファイルがベースからなくなると、`lint-events-breaking` は失敗する。名前を変えたファイルも、なくなったものとして扱う。
このチェックが見るのは、このリポジトリの受け取る側だけである。リポジトリの外の受け取る側については、削除の前に、その持ち主の確認を取る。

次のものを、1つの変更で削除する。

- 発行側の詰め替えにある、そのバージョンの統合イベント。データの構造体と、テストが期待する値も削除する。
- 発行側の AsyncAPI 文書にある、そのメッセージ。
- そのスキーマのファイル。

イベントの発行をすべてやめる文脈も、同じようにする。受け取る側がすべて受け取るのをやめたあとで、すべてのスキーマと AsyncAPI 文書を削除する。

## 個人データを保存する期間を決める

イベントの JSON Schema は、名前やメールアドレスのような個人データを持つ各プロパティに、`"x-personal-data": true` という印を付ける（TPL-0031）。印は値を制約しないので、発行済みのバージョンにも足せる。印の付け忘れに気づくチェックはなく、レビューで見つける。

そのようなイベントを受け取る側は、データを何日間保存するかを、自分の AsyncAPI 文書の最上位で宣言する。

```yaml
x-personal-data-retention-days: 14
```

`make gen` は、この数を購読の2つのファイルに書く。

- `infra/subscriptions/<context>.gen.json` の `retention_days`。受け取る側のキューと 2 つのデッドレターキューは、メッセージをこの日数だけ保存する。ただし、SQS の上限である14日を超えない。届かなかったイベントのキューは、メッセージがそこに入ったときから数える。これは、バスがイベントを届けようとする 1 日のあとになりうる。
- `subscription.gen.go` の定数 `PersonalDataRetention`。ワーカーは、イベントから保存したものを、この期間のあとで削除する。それより長く保存するテーブルに気づくチェックはなく、レビューで見つける。

AWS では、バスのアーカイブが、すべてのイベントを `env.hcl` の `event_archive_retention_days` のあいだ持つ。人がそれを再生できるようにするためである（[イベントを送り直す](redeliver-events.ja.md)）。この日数は、受け取る側の最も短い保持期間以下にする。それらを比べるチェックはなく、レビューで見つける。

個人データを保存する受け取る側は、Notification と同じ形で削除する。用意するのは、ある時点より前の行を削除するクエリ、それを呼ぶ `app` の関数、そして `module.go` の `NewPruner` である。`NewPruner` は、その関数と定数を `platform/retention` に渡す。`cmd/<context>` は、このジョブを、キューを読む処理と並べて動かす。ジョブは、起動したときと、その後の1時間ごとに、古くなった行を削除する。

その行が受信箱を兼ねるときは、この日数にもう1つの意味がある。行を削除した事実のイベントが届くと、効果がもう一度起こる。キューと行は同じ日数に従うので、行は、それを作ったメッセージよりも長く残る。同じ事実の別のメッセージがあとから送られたときは、そのメッセージのほうが長く残りうる。たとえば、中継によるイベントの再発行、デッドレターキューからの手作業での戻しかアーカイブからの再生、イベントの2つ目のバージョンの遅れである。効果がもう一度起こるのは、そのメッセージを読む前に行が消えた場合に限る。日数が短いほど、これは起こりやすい。
データの写しのうち2つは、別の日数に従う。削除した行は、データベースの自動バックアップに、その期限まで残る（モジュール `database` の `backup_retention_days`）。コードがログに書いたものは、ログの期限まで残る（モジュール `context-service` の `log_retention_days`）。そのため、個人データは、エラーの文を含めてログに書かない。

## lint-events が調べること

`lint-events` は、`contracts/events/` の中で名前が `.json` で終わるファイルを、すべて調べる。各 AsyncAPI 文書が何を受け取るかも調べる。スキーマと文書は互いに依存するので、イベントの契約のどれかを変えると、`CHECK_SCOPE` や `CHECK_FILES` の値にかかわらず、すべてを調べる。

- `events/file-name`：パスが `contracts/events/<context>/<Name>.v<N>.json` である。文脈は英小文字、名前は UpperCamelCase、バージョンは先頭に 0 を付けない正の整数で書く。
- `events/json`：ファイルが1つの JSON の値であり、どのオブジェクトにも同じキーが2回現れない。
- `events/dialect`：`$schema` が `https://json-schema.org/draft/2020-12/schema` である。
- `events/compile`：スキーマが JSON Schema 2020-12 としてコンパイルできる。`$ref` は、スキーマと同じ場所にあるファイルを指してよい。ネットワークからは何も読まない。
- `events/title`：`title` が `<Name>` である。
- `events/description`：スキーマに `description` があり、どの深さのプロパティにもある。どれも、空白だけではない文字列である。
- `events/type`：スキーマが JSON のオブジェクトであり、その `type` が `"object"` である。
- `events/closed`：ファイルのどのスキーマも、`additionalProperties` や `unevaluatedProperties` を `false` にしない。受け取る側は、知らないプロパティを無視する。しかも、閉じたオブジェクトでは、プロパティを足すたびに互換性を壊す変更になる。
- `events/required`：ファイルのどのスキーマでも、`required` の各名前が、同じスキーマの `properties` のキーである。
- `events/examples`：`examples` に1つ以上の要素があり、どの要素も、形式（`format`）まで含めてスキーマに合う。
- `events/asyncapi`：文脈の AsyncAPI 文書 `contracts/events/<context>.asyncapi.yaml` に、次のメッセージがある。`name` が `<context>.<Name>.v<N>` であり、`payload` が `$ref` でこのファイルを参照するメッセージである。参照は直接でも、文書の中の参照（`#/...`）を経由してもよい。ここでメッセージとは、文書の中で `name` と `payload` を持つマッピングのすべてを指す。
- `events/envelope`：そのメッセージの `payload` が封筒であり、`sequence`・`factid`・`traceparent` を `properties` で定め、はじめの2つを `required` で名指す（TPL-0031）。ここで封筒とは、`payload` そのもの、その `allOf` のスキーマ、そしてそれらが文書の中で参照するスキーマを合わせたものである。`data` のプロパティは数えない。`anyOf` や `oneOf` のスキーマも数えない。
- `events/subscription`：`action: receive` の各操作が、発行側のチャネルと、そのチャネルのメッセージに行き着く。たどるのは、文書の中か、`contracts/events/` のほかの文書を指す `$ref` である。チャネルの `address` は、そのイベントの `source` である `/contexts/<publisher>` であり、各メッセージの `name` は、その発行側のイベントの `type` である（TPL-0031）。`messages` のない操作は、チャネルのすべてのメッセージを受け取る。
- `events/personal-data`：`x-personal-data` の値が、ファイルのどこにあっても `true` である。個人データではない値には、印を付けない。
- `events/retention`：印のあるイベントを受け取る AsyncAPI 文書の最上位に、`x-personal-data-retention-days` がある。値は1以上の整数である。印は、スキーマそのものと、スキーマが参照するファイルの両方で探す（TPL-0031）。

「どの深さの」と「ファイルのどの」は、スキーマの中にあるすべてのスキーマを指す。それらを持つのは、次のキーワードである。

- `properties`・`patternProperties`・`dependentSchemas`・`$defs`・`definitions` の各メンバー
- `allOf`・`anyOf`・`oneOf`・`prefixItems` の要素
- 配列とオブジェクトに当てはまる `items`・`additionalProperties`・`unevaluatedProperties`・`unevaluatedItems`・`contains`・`propertyNames` の値
- `not`・`if`・`then`・`else`・`contentSchema` の値

## lint-events-breaking が調べること

`lint-events-breaking` は、範囲内の各スキーマを、ベースにある同じファイルと比べる。ベースは、CI と同じく、`origin/main`（`CHECK_BASE` を設定したときはその値）とのマージベースである。
ベースにないスキーマは新しいので、チェックは通る。ベースがなければ、何も比べない。

2つのバージョンは、ルートからキーワードごとに比べる。中にあるスキーマも、すべて同じ規則で比べる。

- `description`・`title`・`examples`・`$comment`・`deprecated`・`x-personal-data` は変えてよい。
- `events/property-removed`：ベースの `properties` のキーが、すべて残っている。新しいキーは通る。
- `events/required-removed`：ベースの `required` の名前が、すべて残っている。新しい名前は通る。
- `events/keyword-changed`：それ以外のキーワードは、どれもベースと同じ値を持つ。ベースになかったキーワードの追加と、ベースにあったキーワードの削除も、この指摘になる。値の取りうる範囲を狭めるだけの変更でも同じである。スキーマを値に持つキーワードは、値全体ではなく、スキーマごとに比べる。
  - `items`・`additionalProperties`・`unevaluatedProperties`・`unevaluatedItems`・`contains`・`propertyNames`：両方のバージョンのスキーマを比べる。
  - `not`・`if`・`then`・`else`・`contentSchema`：両方のバージョンのスキーマを比べる。
  - `allOf`・`anyOf`・`oneOf`・`prefixItems`：両方のバージョンでスキーマの数が同じであり、それらを同じ順に比べる。
  - `patternProperties`・`dependentSchemas`：両方のバージョンでキーが同じである。`$defs` と `definitions` だけは、キーが増えてよい。
- `events/schema-deleted`：ベースのスキーマのファイルが、すべて同じパスに残っている。例外は、そのイベントを受け取る AsyncAPI 文書がない場合である（TPL-0031）。ただし、`events/subscription` の指摘を直すまでは、どのスキーマも削除できない。指摘された操作が何を読むのかわからないからである。削除したファイルは範囲に入らないので、スキーマを削除するだけの変更が失敗するのは、すべてのファイルを対象にした実行である。範囲を絞らない `make check` がそれにあたり、CI もそれを実行する。

各指摘は、その場所の JSON Pointer と、変更前と変更後の値を示す。直し方は、新しいバージョンを作ることである。変更を `<Name>.v<N+1>.json` として発行し、古いバージョンのファイルは、ベースの内容のまま残す。

## イベントを足す

1. `contracts/events/<context>/<Name>.v1.json` にスキーマを書く。形は `contracts/events/reservation/ReservationConfirmed.v1.json` にならい、オブジェクトは閉じない。書くのは次のものである。

   - `$schema`・`title`・`"type": "object"`・`required`
   - 何が起きたのかと、文脈がいつ発行するのかを述べる `description`
   - 各プロパティの `description`
   - [個人データを持つ](#個人データを保存する期間を決める)各プロパティの `"x-personal-data": true`
   - 実際のデータの例を入れた `examples`

   確認：`lint-events`。

2. 文脈の AsyncAPI 文書 `contracts/events/<context>.asyncapi.yaml` にイベントを足す。文書がなければ、`contracts/events/reservation.asyncapi.yaml` の形で書く。足すのは次の3つである。

   - `<context>.<Name>.v1` という名前のメッセージ。そのペイロードは文脈の CloudEvents の封筒であり、`data: {$ref: ./<context>/<Name>.v1.json}` を持つ。この封筒は、`sequence`・`factid`・`traceparent` を定め、はじめの2つを必須にする。
   - 文脈のチャネルに置く、そのメッセージ
   - そのメッセージを送る操作

   確認：`lint-contracts` が文書を lint する。`lint-events` は、メッセージがそのような封筒の中でスキーマを参照するまで失敗する。

3. 発行側で、ドメインイベントを統合イベントに詰め替える。詰め替えは `internal/adapter/event/events.go` にあり、`app` のポート `EventMapping` を実装する（TPL-0031）。詰め替えの型 switch にそのドメインイベントの case を足し、各統合イベントのデータの構造体と型 `event.Type("<context>", "<Name>", 1)` を書く。case は、そのドメインイベントが持つだけの統合イベントを返す。文脈の中にとどまるドメインイベントなら、`return nil, nil` で何も返さないことを示す。1つを返すことも、複数を返すこともある。複数の例は、受け取る側が古いバージョンから新しいバージョンへ移る間の、1つのイベントの2つのバージョンである。詰め替えは、1つのドメインイベントの封筒すべてに、同じ新しい事実の ID と同じ `sequence` を与える。`sequence` は、ユースケースが渡すバージョンである。封筒は、どれも `event.New` で作る。詰め替えのテストでは、各封筒を `eventtest.AssertMatchesContract`（`backend/internal/platform/event/eventtest`）に通す。データがその型のスキーマに形式まで含めて合わなければ、テストは失敗する。

   手本は `backend/internal/reservation/internal/adapter/event/events_test.go` である。このテストは、ドメインイベントの種類ごとに、見本と期待する統合イベントを持つ。それぞれを詰め替えと `AssertMatchesContract` に通す。見本のない種類のイベントがドメインに加わると、このテストは失敗する。実行時には、case のないドメインイベントが変更を失敗させる。ユースケースは、封筒をイベントのストアに渡し、ストアがそれを送信箱に書く。`app` も `adapter/postgres` も、イベントのデータを読まない。

   確認：`test-go` と `make test-integration`。後者は Docker が必要で、1分ほどかかる。ストアのテストは、各イベントが自分の変更のバージョンを `sequence` に持つことを確かめる。リレーのテストの1つが、発行したイベントのデータ全体を、期待する値と比べる。

4. そのイベントを処理する各受け取る側で、`internal/adapter/event/` のハンドラーでデータを読む。このハンドラーは受け取る側のモデル変換装置であり、受け取る側の言葉でユースケースを呼ぶ（TPL-0031）。ハンドラーのテストでは、スキーマのすべての例をハンドラーに渡す。手本は `backend/internal/notification/internal/adapter/event/events_test.go` である。このテストはスキーマをファイルとして読むので、新しい例もそのまま試される。ハンドラーを書く前に、受け取る側にそのイベントを購読させる。受け取る側の AsyncAPI 文書に `receive` の操作を足し、`make gen` を実行すると、購読の残りが生成される（[イベントを購読する](#イベントを購読する)）。

   確認：`lint-go` と `test-go`。`lint-go` は、文書が受け取るイベントの case がハンドラーにないと失敗する。

## イベントを購読する

新しい受け取る側は、発行側を変えずに購読できる（TPL-0013）。次のものを用意する。形は、API を持たない文脈なら Notification に、API の隣で受け取る側を動かす文脈なら Reservation にならう。

1. 受け取る側の AsyncAPI 文書 `contracts/events/<context>.asyncapi.yaml`。受け取るイベントごとに、`receive` の操作を書く。チャネルは発行側のチャネルを参照し（たとえば `$ref: ./reservation.asyncapi.yaml#/channels/reservationEvents`）、各操作はそのチャネルのメッセージを参照する。形は `contracts/events/notification.asyncapi.yaml` にならう。`lint-contracts` がこれを lint し、`lint-events` は発行側のイベントに行き着かない操作があると失敗する。この文書のない受け取る側を報告するチェックはない。
   文脈が何を購読するかは、この文書だけに書く（TPL-0031）。`make gen` は、この文書から2つのファイルを書く。1つは、インフラのための `infra/subscriptions/<context>.gen.json` で、各発行側の `source` と各イベントの `type` を持つ。もう1つは、ハンドラーのための、文脈の `internal/adapter/event/subscription.gen.go` で、型ごとに定数を持つ。どちらかが古いと、`gen-check-events` が失敗する。つながりの一覧 [docs/generated/edges.md](../generated/edges.md) には、文脈が受け取る各バージョンの行が増える。`make gen` がそれを書くまで、`gen-check-edges` が失敗する。個人データを持つイベントを受け取るときは、[データを保存する日数](#個人データを保存する期間を決める)もこの文書で宣言する。宣言するまで、`lint-events` は失敗する。
2. `infra/local/main.tf` の購読。モジュール `infra/modules/event-subscription` を呼ぶ。渡すのは、文脈の名前、バス `module.event_bus.name`、`infra/subscriptions/<context>.gen.json` の `sources`・`event_types`・`retention_days` である。モジュールが作るのは、キュー `<context>-events` とそのデッドレターキュー `<context>-events-dlq`、ルール、そしてルールのターゲットのデッドレターキューである。最後のキューの名前は `<context>-events-undelivered` である。ルールは、選んだイベントの封筒をキューへ送る。バスが届けられないイベントは、ターゲットのデッドレターキューに入る。`make aws-apply` が、これを AWS Emulator に適用する。AWS では、受け取る側のユニット `infra/live/_units/contexts/<context>.hcl` が、同じファイルを `subscription` に読み込む。`make validate-live` がこれを組み立てる。あとから受け取るイベントを足すときは、どちらも変えなくてよい。
3. ハンドラーとコマンド。`module.go` の `NewHandler` は `event.Handler` を返し、`cmd/<context>` はそれを使って `platform/awsevents` の受け取る側を動かす（[文脈を足す](add-a-context.ja.md)の手順3）。API を持つ文脈では、`NewHandler` が API のハンドラーを返す。そのため、`NewEventHandler` が `event.Handler` を返し、コマンドは受け取る側をモード `consumer` として動かす。`cmd/reservation` の `runConsumer` がそうしている。ハンドラーは `internal/adapter/event/` に置く。ハンドラーは各イベントのデータを読み、文脈の言葉に詰め替えて、ユースケースを呼ぶ（TPL-0031）。ハンドラーは、`subscription.gen.go` の型に変換した `receivedType(e.Type)` で分岐し、定数ごとに case を持つ。case のないイベントは、リンター exhaustive が報告する。文書が受け取らなくなったイベントの case は、コンパイルできない。それ以外の型のイベントにはエラーを返す。そのイベントは受け取る側のデッドレターキューに行き着き、人がそこで見つける。
   ユースケースは、`platform/postgres` の受信箱によって冪等にする。文脈の `schema.sql` のテーブルが、処理した各イベントの `factid` を一意に持つ。クエリは事実を記録し、それが新しいかどうかを返す。たとえば、`:execrows` の `INSERT ... ON CONFLICT DO NOTHING` である。データベースの中の効果には `postgres.HandleFact` を使う。これは、事実の記録と仕事を `Run` の1つの関数で実行し、すでにある事実を飛ばす。Reservation の `RetireRoom` は、廃止された部屋の予約をこれで取り消す。Notification のメールのようなデータベースの外の効果には `postgres.ActOnFact` を使う。これは、事実を記録し、効果を起こし、コミットするまでを1回だけ実行する。やり直さないので、エラーはハンドラーに戻り、イベントはもう一度届く。記録をコミットした事実は、2回目には何も起こさない。同じ封筒で届いても、イベントの別のバージョンで届いても変わらない。
4. `compose.yaml` のサービス。形は `notification` か、文脈のイメージを `command: [consumer]` で動かす `reservation-consumer` にならう。`EVENTS_QUEUE_URL` は `https://sqs.us-east-1.amazonaws.com/000000000000/<context>-events` にする。エミュレーターはキューに AWS と同じ形の名前を付け、その URL に自分のエンドポイントで答える。AWS では、ユニットが文脈のどのプロセスにも、キューの URL を `EVENTS_QUEUE_URL` で渡す。API を持つ文脈は、受け取る側をユニットのワーカーとして動かす。`workers` の `consumer = { command = ["consumer"] }` などである。

確認：`make up` がワーカーを起動し、`make test-integration` がその結合テストを実行する。`make smoke` が購読まで確かめるのは、そのシナリオがワーカーの結果を待つときだけである。見本のスモークテストは、Notification のメールを待つ。

<!-- i18n-source: event-changes.md sha256:48774f4ea865e1df22eb076d2d11278ad3c3475295a85e0c7cf138895f884b93 -->
