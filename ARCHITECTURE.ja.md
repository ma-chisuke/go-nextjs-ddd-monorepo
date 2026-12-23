# アーキテクチャ

製品の地図である。区切られた文脈とそのプロセス、文脈の中の層、それらを見せるフロントエンド、画面から API を通るリクエストの流れ、イベントの流れ、データベース、AWS の環境、そして構成を保つチェックを示す。
理由は決定の記録（[docs/adr/](docs/adr/README.ja.md)）に、手順はガイド（[docs/guides/](docs/guides/)）にある。
テンプレートの見本の区切られた文脈、施設（Facility）・予約（Reservation）・通知（Notification）は、部屋を予約するシステムをなし、この地図のどの部分も完全な形で示す。`make init` はこれらを取り除き、初期化したリポジトリの README が見本を読める場所を示す。

## 区切られた文脈

- 各文脈は、`backend/cmd/<context>` から自分のイメージにビルドする。文脈どうしが共有するコードは `backend/internal/platform/` だけで、データは共有しない。どの文脈も、見えるのは自分のスキーマだけである。
- ほかの文脈が持つものを必要とする文脈は、その文脈の API に HTTP で問い合わせる。そのクライアントは、相手の API の文書から oapi-codegen が生成する。答えは自分のアダプター `adapter/<other>` が自分の型に変換するので、相手の文脈の型がユースケースやドメインに届くことはない（TPL-0005）。
- そのクライアントの設定は、文脈が呼ぶ操作を `operationId` で並べ、クライアントはそれらの操作だけを持つ。そのため、相手の API のほかの操作を変えても、その文脈は何も変わらない。フロントエンドも、各 API について呼ぶ操作を同じように並べ、その型はそれらの操作だけを持つ。こうして、どの呼び出し元がどの操作を呼ぶかが一覧からわかる（TPL-0033）。
- 別の文脈から呼ばれる文脈は、自分では文脈を呼ばない。そのため、1つのリクエストが待つ相手の文脈は、多くても1つである。この決まりでは、Web サーバーを文脈に数えない。それ以上を必要とする文脈は、相手のイベントで更新する写しを持つ（TPL-0033）。
- `make gen` は、文脈の間のつながりを [docs/generated/edges.md](docs/generated/edges.md) に書く。クライアントの一覧からは、誰がどの API のどの操作を呼ぶかを書く。AsyncAPI 文書からは、誰がどの文脈からどのイベントのどのバージョンを受け取るかを書く（TPL-0033）。文脈がいつ別の文脈を呼び、いつ写しを持つかは、[別の文脈に依存する](docs/guides/depend-on-a-context.ja.md)が示す。
- 文脈は、起きたことを統合イベントでほかの文脈に知らせる（TPL-0013）。どの文脈がそれを受け取るかは知らない。変更から受け取る側の処理までのイベントの道のりは、[イベントの流れ](#イベントの流れ)で追う。
- API を持たない文脈は、ワーカーとして動く（TPL-0014）。イベントを受け取るワーカーは、自分の文脈のキューからイベントを読む。
- `frontend/` のフロントエンドは文脈ではない。各文脈を、それぞれに1つの機能を割り当てて画面に見せる。それらの API を呼ぶのはフロントエンドのサーバーだけである（TPL-0014）。詳しくは[フロントエンド](#フロントエンド)で述べる。
- 各文脈は、`docs/contexts/<context>/` に README と用語集を持つ。さらに、この節の文脈の表に行を持ち、業務領域の種類・受け持つもの・契約をそこに書く。文脈どうしのつながりを示す図にも加わる。表と図がまだないリポジトリでは、最初の文脈がどちらも作る（[文脈を足す](docs/guides/add-a-context.ja.md)）。

<!-- init:remove:begin -->
見本には3つの文脈がある。

```mermaid
flowchart LR
    browser["ブラウザー"]
    web["フロントエンド<br/>Next.js、唯一の公開の入口"]
    reservation["Reservation<br/>中核の業務領域"]
    facility["Facility<br/>補完の業務領域"]
    notification["Notification<br/>補完の業務領域"]
    bus["EventBridge<br/>イベントバス contexts"]
    queue["SQS のキュー<br/>notification-events"]
    reservationqueue["SQS のキュー<br/>reservation-events"]
    mail["メール<br/>手元では Mailpit、AWS では Amazon SES"]
    db[("PostgreSQL 18<br/>文脈ごとのスキーマ")]
    browser -- "ページとサーバー関数" --> web
    web -- "reservation.openapi.yaml" --> reservation
    web -- "facility.openapi.yaml" --> facility
    reservation -- "GET /rooms/{roomId}<br/>生成したクライアントで" --> facility
    reservation -- "イベント<br/>送信箱と中継を通して" --> bus
    facility -- "RoomRetired<br/>送信箱と中継を通して" --> bus
    bus -- "Notification のルール" --> queue
    bus -- "Reservation のルール" --> reservationqueue
    queue --> notification
    reservationqueue --> reservation
    notification -- "SMTP または SES" --> mail
    reservation -- "reservation_runtime として" --> db
    facility -- "facility_runtime として" --> db
    notification -- "notification_runtime として" --> db
```

| 文脈 | 種類 | 受け持つもの | 契約 |
|---|---|---|---|
| [Facility](docs/contexts/facility/README.ja.md) | 補完 | 部屋。その名前・定員・利用時間・タイムゾーンと、部屋の廃止 | API：`contracts/http/facility.openapi.yaml`。発行するイベント：`contracts/events/facility.asyncapi.yaml` |
| [Reservation](docs/contexts/reservation/README.ja.md) | 中核 | 部屋の予約・変更・取り消し。予約が重ならないようにする | API：`contracts/http/reservation.openapi.yaml`。発行するイベント：`contracts/events/reservation.asyncapi.yaml` |
| [Notification](docs/contexts/notification/README.ja.md) | 補完 | 予約が確定したとき、変更されたとき、取り消されたときの、主催者へのメール | API はない。受け取るイベント：`contracts/events/notification.asyncapi.yaml` |

- Reservation は、予約のたびに部屋の定員・利用時間・タイムゾーンを必要とする。そこで、Facility の API の文書から oapi-codegen が生成したクライアントを使い、HTTP で Facility に問い合わせる。このクライアントが持つのは、設定に並べた1つの操作 `getRoom` だけである。答えはアダプター `adapter/facility` が Reservation 自身の `domain.Room` に変換する。Facility が失敗したとき、または3秒以内に答えないとき、予約はステータス 503 と `Retry-After` ヘッダーで失敗する。Reservation が尋ねるのは、1つのリクエストにつき1回、ユースケースのトランザクションの前である。Reservation から呼ばれる Facility は、どの文脈も呼ばない。
- Reservation は、統合イベントで Notification に予約・変更・取り消しを知らせる。Reservation は、Notification があることを知らない。予約からメールまでのイベントの道のりは、イベントの流れで追う。
- Facility は、部屋を廃止したことを統合イベント `facility.RoomRetired.v1` で知らせる。このイベントは、Facility 自身の送信箱と中継を通る。Reservation がこのイベントを自分のキューで受け取り、まだ終わっていない、その部屋の予約を取り消す。その取り消しは、ほかの取り消しと同じく Notification に届く。
- Notification には API がない。自分のキューから自分宛てのイベントを読んでメールを送る、ワーカーである。
- フロントエンドは、Facility と Reservation を、それぞれに1つの機能を割り当てて見せる。

<!-- init:remove:end -->
## プロセス

文脈の各プロセスは、その文脈のイメージから、文脈のコマンドかそのモードの1つで動く（TPL-0014）。フロントエンドは専用のイメージから動く。

| プロセス | コマンド | `compose.yaml` のサービス | AWS の ECS のサービス |
|---|---|---|---|
| 文脈の API | `<context>` | `<context>` | `<context>` |
| API を持つ文脈のワーカー（送信箱の中継など） | `<context> <mode>` | `<context>-<mode>` | `<context>-<mode>` |
| API を持たない文脈のワーカー | `<context>` | `<context>` | `<context>-<worker>`。`<worker>` はユニットでのワーカーのキー |
| フロントエンド。Next.js のサーバー | standalone のサーバー `frontend/server.js` を Node で動かす | `web` | `web` |

<!-- init:remove:begin -->
見本のプロセスは次のとおりである。

| 文脈 | プロセス | コマンド | `compose.yaml` のサービス | AWS の ECS のサービス |
|---|---|---|---|---|
| Facility | API | `facility` | `facility` | `facility` |
| Facility | 送信箱の中継（ワーカー） | `facility relay` | `facility-relay` | `facility-relay` |
| Reservation | API | `reservation` | `reservation` | `reservation` |
| Reservation | 送信箱の中継（ワーカー） | `reservation relay` | `reservation-relay` | `reservation-relay` |
| Reservation | キューからイベントを受け取る側（ワーカー） | `reservation consumer` | `reservation-consumer` | `reservation-consumer` |
| Notification | キューからイベントを受け取る側（ワーカー） | `notification` | `notification` | `notification-worker` |

フロントエンドは、2つの API のベース URL を `FACILITY_API_URL` と `RESERVATION_API_URL` から読む。

<!-- init:remove:end -->
- `platform/httpserver.Main` は、文脈のコマンドか、引数で名前を指定したモード（`httpserver.Mode`）か、ヘルスチェック（`<command> healthcheck`）を動かす。コマンドは設定を環境変数から読み、その変数の一覧は `backend/cmd/<context>/main.go` の先頭のコメントにある。
- API は `platform/httpserver.Run` の上で動く。ワーカーは `platform/httpserver.RunWorker` の上で動き、仕事と並んで `GET /healthz` に答える。そのため、イメージのヘルスチェックは、API もワーカーも同じ方法で見張れる。ワーカーのヘルスチェックが示すのは、プロセスが動いていることだけである。データベースやブローカーに届かないワーカーは、正常のまま失敗をログに書き、試し直す。
- バックエンドのどのプロセスも、`platform/logging` でログを JSON の行として書く。その `service` フィールドはプロセスの名前である。
  作業は `platform/telemetry` を通して OpenTelemetry でトレースし、同じ名前を使う（TPL-0035）。
  `telemetry.Start` は、スパンを protobuf の OTLP over HTTP で送る。送り先は、`OTEL_EXPORTER_OTLP_ENDPOINT` か `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` が指す。`OTEL_TRACES_SAMPLER` などの OpenTelemetry のほかの変数も読む。
  送り先がなければエクスポーターを作らない。手元のシステムとテストはこの状態であり、それでもスパンとその ID はある。
  トレースは W3C Trace Context の `traceparent` だけで運び、baggage は使わない。呼び出し元から API へ、API からほかの API へ、イベントの封筒を通って受け取る側へ運ぶ。
  スパンの中で書いたログの行は、どれも最上位に `trace_id` と `span_id` を持ち、どの problem も `trace_id` を持つ。
  `telemetry.Start` は、プロセスのメトリクスを同じコレクターへ送る。送り先は `OTEL_EXPORTER_OTLP_ENDPOINT` か `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` が指し、送り先がなければメトリクスを記録しない。
  メトリクスは、API が応える各リクエストとほかの API への各呼び出しの所要時間、各イベントの処理の所要時間、送信箱で待ついちばん古いイベントの経過時間であり、どれも ID で分けない。
  何かを変えるユースケースは、`module.go` で `platform/usecase` を通し、誰が何をしたかの行を1つ書く。
  [バックエンドと Web サーバーを観測する](docs/guides/observe.ja.md)は、ログのフィールドとメトリクスを並べ、1つのトレース・1人の操作者・1つの集約の行を探す方法を示す。
- 中継やワーカーのように AWS を呼ぶプロセスは、`platform/awsconfig` で AWS SDK の設定を読む。設定はリージョンと、手元では AWS Emulator のエンドポイントとその CA である（TPL-0017）。AWS では、SDK はいつもの名前で各サービスに届き、その名前は VPC エンドポイントに解決される。
- フロントエンドのイメージは `frontend/Dockerfile` がビルドする。中身は、`next build` の standalone の出力を distroless の Node に載せたものである。サーバーは、各文脈の API のベース URL を、文脈ごとの変数 `<CONTEXT>_API_URL` から読む。API 宛てのトークンの署名に使う鍵は、`API_TOKEN_SIGNING_KEY` から読む。そのヘルスチェック `GET /healthz` は 200 を返し、API を呼ばない。そのため、止まっている文脈があってもフロントエンドは再起動されない。イメージにシェルがないので、このチェックは Node が実行する（`healthcheck.mjs`）。
- Next.js のサーバーは、バックエンドと同じ形の JSON の行でログを書く。書くのは `frontend/src/lib/telemetry/log.ts` だけである。処理のトレースは、`frontend/src/lib/telemetry/` を通して OpenTelemetry で取り、名前は `web`、変数はバックエンドが読むものと同じである（TPL-0035）。Next.js はリクエストごとにスパンを始め、API の呼び出しはそれぞれスパンを足して `traceparent` を送る。そのため、ページのリクエストと、それがする呼び出しは1つのトレースになる。`frontend/src/instrumentation.ts` の `register` は、リクエストを受け付ける前に、サインインした人のどのリクエストでも要る設定を確かめ、欠けているか誤っていればプロセスを状態 1 で終える。

## 文脈の中の層

業務領域の種類が層を決める（TPL-0003、TPL-0004）。

```text
backend/internal/<context>/
├── module.go          アダプター・ユースケース・ハンドラー（NewHandler）を組み立てる。import するのは cmd/<context> だけ
└── internal/
    ├── domain/        中核の文脈だけに置く。集約と、その決まり・ドメインイベント・業務エラー。I/O をしない
    ├── app/           ユースケース、そのエラー、ポート。ポートのメモリ上の偽物は app/apptest/ に置く
    └── adapter/
        ├── http/      API を持つ文脈だけに置く。生成された strict server の操作の実装と、エラーから problem への対応表
        ├── postgres/  schema.sql、queries/、sqlc の生成コード。中核の文脈では、その上のストアも置く。ユースケースは
        │              それをトランザクションの中で受け取る（store.go）。イベントを発行する文脈では、イベントを
        │              送信箱に書くストア（events.go）と送信箱（outbox.go）も置く
        ├── event/     イベントのコード（TPL-0031）。発行する文脈では、ドメインイベントから統合イベントへの詰め替えを
        │              app のポートの裏に置く。受け取る文脈では、ハンドラーを置く。ハンドラーは各イベントのデータを
        │              読み、文脈の言葉でユースケースを呼ぶ
        └── <other>/   ほかの文脈の API の文書から生成したクライアント（oapi-codegen.yaml に並べた操作だけを持つ）と、
                       その上のアダプター
```

中核の文脈は、この製品が存在する理由である決まりを持ち、ポートとアダプターを備えたドメインモデルで書く。
決まりは `domain` に置く。`domain` は現在時刻と新しい ID を引数で受け取るので、決まりのテストは素の関数呼び出しで済む。
`app` のユースケースは、ドメインが必要とするものをポートを通して読み込む。`module.go` が、そのポートにアダプターをつなぐ。
ユースケースは、データベースの処理を1つのトランザクションの関数として、2つの入口を持つポートを通して実行する（TPL-0032）。`Run` はライターで実行し、別のトランザクションとの競合のあとは関数をやり直す。`ReadStale` は、直前の変更が欠けていてもよい読み取りに使う。
関数は、そのトランザクションのストアを受け取る。トランザクションの開始と終了、やり直しは、`platform/postgres` が受け持つ。
イベントを発行する文脈では、ユースケースが変更の関数の中で、その変更のドメインイベントを詰め替えに渡す。詰め替えは `app` のポートの裏にあり、`adapter/event/` が実装する。ユースケースは、詰め替えが返す封筒を変更と一緒に保存する。`app` は封筒を受け渡すだけで、そのデータを読むことも作ることもない（TPL-0031）。

補完の文脈は、トランザクションスクリプトで書く（TPL-0003）。
補完の文脈は固有の決まりが少なく、ドメイン層と、ドメイン層と行の間の詰め替えは、その決まりより高くつく。そこでユースケースは sqlc が生成した `Querier` を呼び、行を `app` の型へ直接詰め替える。
ユースケースは `Querier` を、`app` のポート `Transactions` に渡す関数の中で呼ぶ。ポートは関数に1つのトランザクションのクエリを渡し、`ReadStale` には読むだけのクエリを渡す（TPL-0032）。

ワーカーのユースケースを呼ぶのは API の操作ではなく、キューからイベントを受け取る側であり、`module.go` の `NewHandler` が返す `event.Handler` を通して呼ぶ。この `event.Handler` は `adapter/event/` のハンドラーである。ハンドラーは各イベントのデータを読み、その文脈の言葉でユースケースを呼ぶ（TPL-0031）。

どのユースケースも、自分を実行する者である操作者を、入力のフィールド `Actor` として受け取る。操作者は、ID と役割を持つ人か、文脈のプロセスである。文脈が必要とするなら、人はメールアドレスも持つ（TPL-0030）。操作者を作るのは、ユースケースを呼ぶアダプターである。API の操作は、リクエストのトークンが示す呼び出し元から操作者を作る。イベントのハンドラーと、古いデータの削除のような定期の処理は、自分の文脈のプロセスを操作者にする。`domain` と `app` のコードは、操作者もほかのどの値も `context.Context` から読まない。型 `Actor` は各文脈が `domain` で宣言し、ドメイン層のない文脈では `app` で宣言する。役割による決まりは、ある役割を持つ人だけにユースケースの実行を許すものであり、文脈の関数として書く。ユースケースは最初にそれを呼ぶ。対象による決まりは、1つの対象を変えることを一部の人にだけ許すものである。対象を作った人だけがそれを変えられる、というのがその例である。対象による決まりは、操作者を値として受け取る、ドメインの対象のメソッドとして書く。ユースケースは、対象を読んだらすぐ、その対象についてのほかのどの決まりよりも先にそれを確かめる。

`lint-arch` は、ディレクトリ `internal/domain/` があるかどうかで2つの種類を見分ける。`app` が自分の `adapter/postgres` を import してよいのは、このディレクトリのない文脈だけである。

<!-- init:remove:begin -->
見本では、Reservation が中核の文脈であり、Facility と Notification が補完の文脈である。

```text
backend/internal/reservation/    中核：ポートとアダプターを備えたドメインモデル
├── module.go                    アダプター・ユースケース・ハンドラーと、中継（NewRelay）を組み立てる。import するのは cmd/reservation だけ
└── internal/
    ├── domain/                  集約 Reservation と、その決まり・ドメインイベント・業務エラー。I/O をしない
    ├── app/                     ユースケース（1つにつき1ファイル）、ポート、ユースケースのエラー
    └── adapter/
        ├── http/                生成された strict server の操作の実装と、エラーから problem への対応表
        ├── postgres/            schema.sql、queries/、sqlc の生成コード、その上のストアと、それをユースケースの関数に
        │                        渡す Transactions（store.go）、変更の封筒を送信箱に書くストア（events.go）、
        │                        送信箱（outbox.go）
        ├── event/               ドメインイベントから統合イベントへの詰め替え。ポート EventMapping の裏にあり、
        │                        Reservation の公開された契約を知る唯一のコードである
        └── facility/            Facility の API の文書から生成した getRoom のクライアントと、その上の RoomDirectory

backend/internal/facility/       補完：トランザクションスクリプト
├── module.go                    アダプター・ユースケース・ハンドラーと、中継（NewRelay）を組み立てる
└── internal/
    ├── app/                     生成したクエリを呼ぶユースケース、それが発行する事実、ポート EventMapping、
    │                            業務エラー
    └── adapter/
        ├── http/
        ├── postgres/            schema.sql、queries/、sqlc の生成コード、Transactions、変更の封筒を送信箱に
        │                        書くストア（events.go）、送信箱（outbox.go）
        └── event/               ユースケースの事実から統合イベントへの詰め替え。ポート EventMapping の裏にあり、
                                 Facility の公開された契約を知る唯一のコードである

backend/internal/notification/   補完、ワーカー：トランザクションスクリプト
├── module.go                    NewHandler が文脈の event.Handler を返す
└── internal/
    ├── app/                     Notifier のユースケース、メールの文面、ポート Mailer
    └── adapter/
        ├── event/               Reservation のイベントのハンドラー。モデル変換装置であり、データを読んで、
        │                        Confirmation、Rescheduling、Cancellation のどれかを渡してユースケースを呼ぶ
        ├── postgres/            schema.sql、queries/、sqlc の生成コード。テーブル notifications は文脈の
        │                        受信箱である
        ├── smtp/                SMTP で送る Mailer。手元の環境で Mailpit に送る
        └── ses/                 Amazon SES で送る Mailer。AWS で使う
```

Reservation は、この製品が存在する理由である決まりを持ち、それらの決まりは互いに依存する。
部屋のタイムゾーンによって時間帯がどの日に属するかが決まり、その日によって利用時間が決まる。重なりは、同時に届いた2つのリクエストの間でも起こりうる。
そのユースケースは、ドメインが必要とするものをポート `RoomDirectory`・`Clock`・`IDGenerator` を通して読み込む。データベースの処理は、ポート `Transactions` を通して実行する。その関数は、予約・冪等キー・イベントのストアを受け取る。変更のドメインイベントは、ポート `EventMapping` を通して統合イベントに詰め替える。

Facility が確かめる決まりはわずかで、あとは行を保存する。部屋が閉まるより前に開くこと、そのタイムゾーンが存在すること、部屋を廃止するのは一度だけであること、の3つである。
Facility にはドメイン層がないが、それでもイベントを発行する。TPL-0031 は、トランザクションスクリプトにも発行を認めている。部屋を廃止するユースケースは、その事実 `RoomRetired` を名指しし、部屋の行にバージョンを持たせ、事実をポート `EventMapping` に渡す。イベントのストアは、その封筒を廃止と同じトランザクションで Facility の送信箱に書く。

Notification に固有の決まりは、事実1つにつきメールを1回だけ送ることの1つだけなので、Facility と同じくトランザクションスクリプトで書く。
メールはポート `Mailer` を通して送るので、テストでは `app/apptest/` の偽物を使う。コマンドは、環境変数からアダプターを選ぶ。手元のシステムのように `SMTP_ADDR` が設定されていれば `adapter/smtp` を、AWS のように設定されていなければ `adapter/ses` を使う。

<!-- init:remove:end -->
## フロントエンド

`frontend/` は、App Router を使う Next.js 16 のアプリで、React 19 と TypeScript 6 で書く（TPL-0002）。
ブラウザーは、このアプリとだけ通信する。アプリのサーバーは、ページを描き、フォームのサーバー関数を実行し、非公開のネットワークにある文脈の API を呼ぶ。呼び出しには、API の文書が型を付けたクライアントを使う（TPL-0006、TPL-0014）。そのため、どの API にも CORS は要らず、API のアドレスがブラウザーに届くこともない。

```text
frontend/src/
├── app/                         ルート。各ページは機能を組み合わせ、リクエストのたびにデータを読む部分を <Suspense> で包む
│   ├── page.tsx                 ホームページ
│   ├── error.tsx、global-error.tsx
│   │                            どの画面も想定しないエラーの画面。伝えるためのダイジェストを示す
│   ├── healthz/                 ヘルスチェック
│   ├── auth/                    サインインの開始、プロバイダーの応答の受け取り、失敗したサインインのページ
│   └── _compose/                ある文脈が渡すものを、別の文脈が必要とする形にする変換。2つの文脈を見せるページができたら置く
├── features/<context>/          区切られた文脈ごとの機能。機能はほかの機能を import しない
│   ├── server/                  outcome を通した、その文脈の API の呼び出し。server-only
│   ├── actions.ts               フォームのサーバー関数
│   ├── <name>.ts                純粋なロジック（フォームの読み取り、problem の種類ごとの文言など）。
│   │                            その単体テストは <name>.test.ts
│   └── components/              サーバーコンポーネントと、クライアントコンポーネントとしてのフォーム
├── lib/
│   ├── api/                     <context>.operations.yaml。フロントエンドが呼ぶ API の操作の一覧
│   │                            <context>.gen.ts。それらの操作の型。API の文書から openapi-typescript が生成する
│   ├── api/server/              API のクライアント（openapi-fetch）と outcome。server-only
│   ├── problem.ts               problem。その種類と、フォームの項目へのメッセージ
│   ├── input.ts、zoned-time.ts  フォームの値。タイムゾーンの中の日付と時刻
│   ├── components/              Field、ProblemNotice、IdToQuote、UnexpectedError、useFocusOnProblem
│   ├── session/                 OpenID Connect でのサインインと、暗号化した Cookie に入れたセッション。
│   │                            currentPerson とプロバイダーの呼び出しは server/ にある
│   ├── telemetry/               OpenTelemetry、クライアントのスパン、メトリクス、ログ。テレメトリーのパッケージの
│   │                            import とコンソールへの書き込みは、ここ以外でしない
│   └── settings.ts、start.ts    設定の確認と、サーバーの起動
├── instrumentation.ts           lib/start.ts を実行する register と、エラーをログに書く onRequestError
└── proxy.ts                     セッションなしでページへ移る人を、サインインへ送る
```

- ページは既定で静的であり、文脈のデータを読む部分は、それぞれ `<Suspense>` の内側であとからストリーミングされる（Cache Components）。`outcome` はリクエストを待つ（`connection()`）ので、ビルドのデータが静的なページに入ることはない。
- API の呼び出しは、どれも `Result` になる。答えの値か、problem である。答えない API や、problem でないもので答える API も problem になるので、画面はどの失敗も同じ方法で表示する。この problem は、API の problem と同じく、リクエストのトレースの ID を `trace_id` に持ち、エラーのメッセージは持たない。メッセージは、同じ ID でログに書く。problem を示す画面は、どれも `IdToQuote` でその ID を示す。どの画面も想定しないエラーの画面は、エラーのダイジェストを示す。ログの行は、ダイジェストとトレースの ID を並べて持つ（TPL-0035）。
- 画面は、`problemKind`（`docs/problems/` にある problem のページの名前）で文言を選び、リクエストの不正な部分をそれぞれの項目に表示する（`fieldErrors`）。title や detail は解析しない（TPL-0008）。
- フォームは API の決まりに従う。操作が冪等キーを受け取るフォームは、フォームを描くときにサーバーが作る冪等キーを送る。操作が `If-Match` を受け取るフォームは、ページが表示したバージョンを送り、バージョンのない変更は送らない。
- `lib/zoned-time.ts` は、タイムゾーンの中の日付と時刻を、`Intl.DateTimeFormat` で API の日時と相互に変換する。日付のライブラリは使わない。`Temporal` も使わない。いまのブラウザーのすべてにあるわけではないからである。
- 人は、環境が示すプロバイダーに OpenID Connect でサインインする。セッションは、Next.js のサーバーが暗号化した Cookie である（TPL-0030）。どのサーバー関数も、API を呼ぶどのページとコンポーネントも、最初に `currentPerson()` でセッションを読む。`currentPerson()` は、セッションのない人をサインインへ送る。ページのリクエストなら、それより前に `proxy.ts` が送る。サインインを始めるのは、人がページへ移るリクエストだけである。ルーターの先読みのような、セッションのない裏側のリクエストは拒む。2つ目のサインインは、進行中のサインインの状態を置き換えるからである（`lib/session/navigation.ts`）。この状態は1つの Cookie である。そのため、人が2つのタブでサインインを始めると、うまく終わるのは後のほうだけである。先のタブは、サインインに失敗したときのページを表示する。両方を終えられるようにする製品は、サインインごとに別の名前で状態を保つ。手元のシステムでのプロバイダーは代役である（[サービスを手元で動かす](docs/guides/run-locally.ja.md#サインインする)）。
- AWS では、サーバーはプロバイダーの公開クライアントである。シークレットを持たず、コードが自分のものであることは PKCE が証明する。代役のように環境が `OIDC_CLIENT_SECRET` を渡す場合は、サーバーはコードと一緒にシークレットを送る（`lib/session/client.ts`）。環境が `OIDC_SIGN_OUT_URL` を示す場合は、サーバーはそこで人をサインアウトさせる。これは、インフラが Amazon Cognito のために丸ごと組み立てるアドレスである。示さない場合は、ディスカバリー文書の `end_session_endpoint` でサインアウトさせる。フロントエンドのどのコードも、Amazon Cognito を名指さない。
- プロバイダーのトークンは、どの API にも届かない。API のクライアントは、呼び出しのたびに、サインインした人のトークンに署名する（`lib/api/token.ts`）。トークンは JWT であり、`API_TOKEN_SIGNING_KEY` にある web の秘密鍵で ES256 によって署名する。宛先は1つの文脈の API で、人、その人のメールアドレス、役割を示し、1分後に終わる（TPL-0030）。
- CSS は素の CSS で、コンポーネントライブラリは使わない。デザインシステムは、テンプレートをコピーしたチームに任せる。

<!-- init:remove:begin -->
見本のルートは次のとおりである。

```text
frontend/src/app/
├── page.tsx                     部屋の一覧（Facility）
├── rooms/new/                   部屋を登録するフォーム（Facility）
├── rooms/[roomId]/              部屋（Facility）と、その1日分の予約と、予約するフォーム（Reservation）。
│                                スタッフには、部屋の廃止（Facility）
├── reservations/[reservationId]/
│                                予約（Reservation）とその部屋（Facility）と、予約を変えるフォーム
└── _compose/                    Facility の部屋を Reservation の Room にする
```

予約は、フォームを描くときにサーバーが作る冪等キーを送る。フォームは、そのキーと、そのキーで送った予約のフィンガープリントを持ち続ける。そのため、同じ予約をもう一度送っても予約は1回だけで、同じフォームから別の予約を送ると新しいキーになる（`features/reservation/booking.ts`）。変更は、ページが表示したバージョンを `If-Match` で送る。412 のときは、ページがメッセージと予約の今の状態を表示する。
人は、部屋のタイムゾーンで時刻を読み、入力する。

<!-- init:remove:end -->
## 画面からのリクエストの流れ

ページは文脈の API が持つものを表示し、人はそのページのフォームでそれを変える。

<!-- init:remove:begin -->
見本では、部屋のページが部屋とその予約を表示し、人はそのページのフォームで部屋を予約する。
ページは、facility の機能を通して部屋を読み、`app/_compose/` でそれを Reservation の `Room` に変え、reservation の機能のコンポーネントに渡す。

```mermaid
sequenceDiagram
    participant browser as ブラウザー
    participant page as app/rooms/[roomId]
    participant facility as features/facility
    participant reservation as features/reservation
    participant api as API
    browser->>page: GET /rooms/{roomId}
    page-->>browser: 静的な骨組みとフォールバック
    page->>facility: outcome を通した getRoom(roomId)
    facility->>api: Facility の GET /rooms/{roomId} と人のトークン
    page->>page: reservationRoom（app/_compose）
    page->>reservation: DayReservations と BookingSection(room)
    reservation->>api: Reservation の GET /reservations
    page-->>browser: ストリーミングされる部分。部屋、その予約、冪等キーを持つフォーム
    browser->>reservation: 送信。サーバー関数 bookRoom(state, FormData)
    reservation->>reservation: readBooking。リクエストと、それを送るキー
    reservation->>api: Reservation の POST /reservations と人のトークンと Idempotency-Key
    reservation-->>browser: /reservations/{id} へのリダイレクト、または problem を持つフォームの状態
```

<!-- init:remove:end -->
1. Next.js は、ページの静的な骨組みをすぐに送る。レイアウト、リンク、各 `<Suspense>` のフォールバックである。その内側の部分はサーバーで描かれ、データがそろうとストリーミングされる。
2. ページは、表示するものを各文脈の機能を通して読み、機能のコンポーネントに渡す。ある文脈が渡し、別の文脈が必要とするものは `app/_compose/` の関数を通す。そのため、2つの機能が互いを import することはない。
3. 各サーバーのモジュールは、`outcome` を通して API を呼び、`Result` を得る。呼び出しには `lib/api/server/clients.ts` の型付きのクライアントを使い、5秒でタイムアウトさせる。各 API のベース URL は環境変数から来る。クライアントは、`currentPerson()` で人を読み、その文脈の API に宛てた人の新しいトークンを各リクエストに付ける。
4. フォームは、そのサーバー関数に POST する。サーバー関数には誰でも POST できる。サーバー関数は、最初にセッションを読み、フォームの各値を絞り込み、API を呼ぶ。そのあと、次のページへ移るか（`redirect`）、ページを読み直すか（`refresh`）、フォームが表示する状態を返す。状態は、入力された値、各項目へのメッセージ、フォーム全体へのメッセージである。
5. 各 API の中では、リクエストは次の節の流れをたどる。

## リクエストの流れ

中核の文脈の API では、文脈が持つものを変えるリクエストは、6つの手順で層を通る。

<!-- init:remove:begin -->
見本では、Reservation の API の `POST /reservations` が部屋を予約する。

```mermaid
sequenceDiagram
    participant client as クライアント
    participant server as platform/httpserver
    participant http as adapter/http
    participant app as app
    participant facility as adapter/facility
    participant domain as domain
    participant store as adapter/postgres
    participant mapping as adapter/event
    participant db as PostgreSQL
    client->>server: POST /reservations とトークン
    server->>server: トークンを検証し、API の文書に照らしてリクエストを検証する
    server->>http: 生成されたルートと strict handler
    http->>app: BookRoom(BookRoomInput)
    app->>domain: NewOrganizer(操作者の ID とメールアドレス)
    app->>store: Run: Find(Idempotency-Key)
    app->>facility: Room(roomId)
    facility->>facility: Facility の GET /rooms/{roomId} と reservation のトークン、そして変換
    app->>domain: Book(id, room, period, attendees, organizer, now)
    app->>store: Run: Overlaps、次に予約と冪等キーを Add
    app->>mapping: Envelopes(ドメインイベント, Add が返したバージョン)
    app->>store: 同じ関数の中で封筒を Add
    store->>db: reservation_runtime として1つのトランザクション。競合のあとはやり直す
    app-->>http: 予約とそのバージョン
    http-->>client: 201 と Location と ETag
```

ユースケース `BookRoom` は、まず操作者、つまりトークンの人から主催者を作り、プロセスを拒む。次に冪等キーを調べ、ポート `RoomDirectory` から部屋を、`IDGenerator` から新しい ID を、`Clock` から時刻を得る。最後に `domain.Book` を呼ぶ。`domain.Book` は、予約とそのドメインイベント `ReservationConfirmed` を返す。
続いて、`Run` が1つのトランザクションで関数を実行する。関数は期間が空いていることを確かめ、トランザクションのストアを通して予約と冪等キーを加える。関数はさらに、予約の挿入が返したバージョンを添えて、ドメインイベントをポート `EventMapping` で統合イベントに詰め替える。最後に、イベントのストアを通してその封筒を送信箱に加える。その間にほかのリクエストが重なる予約を保存していれば、`schema.sql` の排他制約がこれを拒む。そのとき、トランザクションは何も保存しない。

<!-- init:remove:end -->
1. `cmd/<context>` は、設定を環境変数から読み（`platform/config`）、接続プールを開く（`platform/postgres`）。設定には、API の呼び出し元の公開鍵も含まれる（`platform/apitoken`）。そして、`module.go` が組み立てたハンドラーを動かす（`platform/httpserver.Run`）。API が信頼するのは、API の文書の `x-callers` が名指す呼び出し元のトークンだけであり、ほかの発行者のトークンは信頼しない。`make gen` はその一覧を `adapter/http/callers.gen.go` に書き、ハンドラーはそこから検証器を作る（TPL-0033）。呼び出し元の鍵が欠けていれば、起動を拒む。
2. `platform/httpserver.NewHandler` は、すべてのリクエストをサーバーのスパン・アクセスログ・panic からの回復で包み、ヘルスチェック `GET /healthz` には自分で答える。ヘルスチェックはトークンを必要とせず、API の文書の外にあり、スパンを作らない。スパンは、リクエストのヘッダー `traceparent` が示すトレースを引き継ぎ、なければトレースを始める。スパンの名前は、メソッドと、API の文書での操作のルートである。たとえば `GET /orders/{orderId}` であり、ID を含むパスは名前にしない（TPL-0035）。ほかのリクエストはすべて、`Authorization: Bearer` にトークンを必要とする。例外は、文書が開いていると示す操作（`security: []`）だけである。トークンは JWT であり、API が信頼する発行者がこの API に宛てて ES256 で署名し、まだ終わっていないものでなければならない。そうしたトークンがなければ、API は 401 と [unauthenticated](docs/problems/unauthenticated.ja.md) で答える。その detail は理由を示さず、理由はログに残る。そのあと、リクエストの残りを kin-openapi で API の文書に照らして検証する。文書が許さないリクエストには、文脈のコードが動く前に problem で答える。呼び出し元（ID、メールアドレス、役割を持つ人か、文脈のプロセス）は、リクエストのコンテキストを通って操作に届く。アクセスログはその種類と ID を `actor_kind` と `actor_id` に記録し、アドレスは記録しない（TPL-0030）。
3. `adapter/http/api.gen.go` の生成コードは、`http.ServeMux` の上でリクエストを振り分け、パラメーターと本文をデコードして生成された型に入れ、`adapter/http/handler.go` の操作を呼ぶ。操作は、リクエストの呼び出し元から操作者を作り（`apitoken.CallerFrom`）、操作者とそれらの型をユースケースの入力に詰め替えるだけで、ほかのことはしない。呼び出し元のないリクエストが操作に届くのは不具合であり、500 で応答する。
4. 中核の文脈では、`app` のユースケースが、ドメインが必要とするものをポートを通して得る。新しい ID、時刻、ほかの文脈の答えもここに含む。次に、ポート `Transactions` を通して、1つのトランザクションで関数を実行する（TPL-0032）。関数は、トランザクションのストアを通して読み、ドメインを呼ぶ。ドメインは決まりを適用し、結果とそのドメインイベントを返す。関数は結果を保存し、詰め替えがドメインイベントから作った統合イベントも一緒に保存する。
5. `adapter/postgres` のストアは、sqlc が `queries/*.sql` から生成したクエリで読み書きする。関数が nil を返せば、`platform/postgres` がトランザクションをコミットする。関数が読んだあとで行が変わっていた書き込み、直列化の失敗、デッドロックのあとは、関数を読み取りからやり直す。実行は3回までであり、使い切ると API は 409 と [too-many-conflicts](docs/problems/too-many-conflicts.ja.md) で応答する。クライアントが読んだバージョンは、もう最新でなければ業務エラーになる。やり直しても、それは変わらない。その間にほかのリクエストが保存した変更とぶつかる変更は、`schema.sql` の制約が拒み、イベントも保存されない。
6. 戻りでは、`adapter/http/problems.go` が `domain` や `app` の業務エラーを対応する problem に変える。役割による決まりが求める役割を操作者が持たなければ、problem は [forbidden](docs/problems/forbidden.ja.md)（403）になる。対象による決まりが操作者を拒めば、文脈の problem が 403 とともに返る。それを `platform/httpserver.ResponseError` が `application/problem+json` として書く。そのほかのエラーはログに書かれ、原因を何も明かさない 500 になる。リクエストの検証の problem も含め、どの problem も `problem.Write` が書く。`problem.Write` は、リクエストのトレースの ID を `trace_id` として加える。リクエストについてのログの行も、同じ ID を持つ（TPL-0035）。

補完の文脈へのリクエストも同じ流れをたどる。ただし手順4と5は1つになり、ユースケースが生成したクエリを自分で呼ぶ。

## イベントの流れ

イベントは、発行側の変更のトランザクションから、それを受け取る各文脈のハンドラーへ進む。

<!-- init:remove:begin -->
見本では、前の節の予約が、メールとして主催者に届く。

```mermaid
sequenceDiagram
    participant store as Reservation<br/>adapter/postgres
    participant db as PostgreSQL
    participant relay as reservation relay<br/>platform/outbox
    participant bus as EventBridge
    participant queue as SQS
    participant worker as notification<br/>platform/awsevents
    participant handler as Notification<br/>adapter/event
    participant app as Notification<br/>app
    participant mail as Mailpit または SES
    store->>db: 変更のトランザクションの中で outbox に INSERT
    relay->>db: 待っているイベントを、subject ごとに先頭のものだけ取る（FOR UPDATE SKIP LOCKED）
    relay->>bus: PutEvents、1回に1イベント
    relay->>db: 発行済みの印を付けてコミット
    bus->>queue: Notification のルールが $.detail を送る
    worker->>queue: ReceiveMessage
    worker->>handler: handle(envelope)
    handler->>app: NotifyConfirmation(the process of Notification, fact, confirmation)
    app->>db: notifications に INSERT（fact_id は一意）
    app->>mail: SMTP または SES
    app->>db: コミット
    worker->>queue: DeleteMessage
```

Reservation は、`source` を `/contexts/reservation` として、次の3つの型を発行する。

- `reservation.ReservationConfirmed.v1`
- `reservation.ReservationRescheduled.v1`
- `reservation.ReservationCancelled.v1`

Reservation の中継はコマンド `reservation relay` である。
Facility も同じやり方で、`source` を `/contexts/facility` として、型 `facility.RoomRetired.v1` を発行する。通るのは Facility 自身の送信箱と、中継であるコマンド `facility relay` である。
Notification のルールは3つの型をキュー `notification-events` に送り、そのデッドレターキューは `notification-events-dlq` である。ルールが届けられないイベントは `notification-events-undelivered` に残る。ワーカーはコマンド `notification` である。
そのハンドラーは `adapter/event/` にあり、各イベントのデータを読んで `Notifier` のユースケースを呼ぶ。ユースケースは、イベントの事実の ID を Notification の受信箱 `notifications` に記録し、`Mailer` でメールを送る。`notifications` の一意インデックスは2つ目の記録を拒む。
Reservation のルールは `facility.RoomRetired.v1` をキュー `reservation-events` に送る。そのデッドレターキューは `reservation-events-dlq` であり、届けられないイベントは `reservation-events-undelivered` に残る。受け取る側はコマンド `reservation consumer` である。そのハンドラーが呼ぶ `RetireRoom` は、`HandleFact` を通して動く。1つのトランザクションで、事実の ID を Reservation の受信箱 `inbox` に記録し、部屋を `retired_rooms` に記録し、その部屋の予約を取り消す。取り消しのイベントは Reservation の送信箱に入り、上の道のりで Notification に届く。

<!-- init:remove:end -->
1. 発行側のユースケースは、変更の関数の中で、その変更のドメインイベントを詰め替えに渡す。詰め替えは `app` のポートの裏にあり、`adapter/event/` が実装する（TPL-0031）。詰め替えは、各ドメインイベントの統合イベントを返す。文脈の中にとどまるドメインイベントには、それを示す case があり、統合イベントを返さない。1つのイベントの2つのバージョンのように、複数を返すこともある。統合イベントは CloudEvents 1.0 の封筒（`platform/event`）である。その `type` は `<context>.<Name>.v<N>`、`source` は `/contexts/<context>` である。`data` は、`contracts/events/<context>/` にあるその型の JSON Schema に合う。封筒は、変更の SQL 文が返した、変更のあとの集約のバージョンを `sequence` として持つ。伝える事実の ID は `factid` として持つ。1つのドメインイベントの封筒は、どれも同じ `sequence` と `factid` を持つ。ユースケースは封筒をイベントのストア（`adapter/postgres/events.go`）に渡す。ストアは、変更のトランザクションの中で封筒をテーブル `outbox` に書く。各封筒の `subject` と `sequence` は、それぞれ専用の列にも書く。ストアは、変更のスパンの `traceparent` を各封筒に書き込み、イベントがリクエストのトレースを引き継ぐようにする。詰め替えもユースケースも、これには触れない（TPL-0035）。詰め替えに case のないドメインイベントがあれば、変更は失敗する。
2. 中継は、発行側のコマンドのモード `<context> relay` である。中継は、文脈の送信箱（`adapter/postgres.Outbox`）の上で `platform/outbox.Relay` を動かす。これを組み立てるのは `module.go` の `NewRelay` である。中継は1秒ごとに、待っているイベントを id の順に最大20件、`FOR UPDATE SKIP LOCKED` で取る。そのため、複数の中継を同時に動かせる。ただし、同じ `subject` のより前のイベントが待っているあいだは、そのイベントを取らない。より前のイベントとは、`sequence` がより低いイベントである。そのため、1つの集約のイベントは順に出ていく。ほかの subject のイベントは止まらずに進む（TPL-0031）。中継は各イベントを、自分のスパン `publish <type>` の中で発行側に渡す。このスパンは、封筒の `traceparent` が示すスパンの子である。発行できたものには、同じトランザクションの中で印を付ける。中継は `traceparent` を変えないので、受け取る側もリクエストのトレースを引き継ぐ（TPL-0035）。1回分のイベントを発行できたあいだは、続けて次の分を取る。ブローカーが拒んだイベントは送信箱に残り、同じ subject のあとのイベントを止め、次に見たときにもう一度試される。発行済みのイベントは、7日後に消す。
3. `platform/awsevents.Publisher` は、`PutEvents` で各イベントをバス `contexts` に載せる。エントリーの `source` と `detail-type` は封筒の `source` と `type` であり、`detail` は封筒である。中継が動き始める前に、`Publisher.Ready` がバスのあることを確かめる。
4. 受け取る各文脈のルールは、`infra/modules/event-subscription` が作る。このルールは受け取る型を `source` と `detail-type` で選び、`detail` だけを受け取る側のキュー `<context>-events` に送る。`detail` は封筒である。失敗した配信は、最長で 1 日再試行される。それでもキューが拒むイベントは、ターゲットのデッドレターキュー `<context>-events-undelivered` に入る。ルールを拒むポリシーのように、再試行で直らない拒否なら、すぐに入る（TPL-0035）。AWS では、バスのアーカイブが、すべてのイベントを `env.hcl` が示す日数だけ持つ。人がそれをルールへ再生できるようにするためである（[イベントを送り直す](docs/guides/redeliver-events.ja.md)）。
5. 受け取る側のワーカーは `platform/awsevents.Consumer` を動かす。これはロングポーリングでメッセージを待ち、各メッセージの本文を封筒として読み、自分の文脈の `event.Handler` をスパン `process <type>` の中で呼ぶ。このスパンは、封筒の `traceparent` が示すスパンの子である。`traceparent` がない封筒や、W3C Trace Context が受け付けない値を持つ封筒は、新しいトレースを始め、何も失敗させない（TPL-0035）。メッセージを消すのは、ハンドラーが nil を返したあとだけである。そうでなければ、SQS は可視性タイムアウトのあとでメッセージをもう一度見せ、5回受け取られたあとで `<context>-events-dlq` に移す。
6. 受け取る側のハンドラーは `internal/adapter/event/` にあり、その文脈のモデル変換装置である。ハンドラーはイベントのデータを読み、文脈の言葉に詰め替えて、文脈のプロセスとしてユースケースを呼ぶ（TPL-0030、TPL-0031）。読まない型のイベントにはエラーを返すので、そのイベントはデッドレターキューに行き着く。ユースケースは、自分の仕事と同じトランザクションの中で、イベントの `factid` を文脈の受信箱に記録する。受信箱は文脈のスキーマにあるテーブルであり、その中で事実の ID は一意である。ユースケースは、受信箱にすでにある事実を飛ばす。`platform/postgres` は2つの形を用意する。データベースの中の効果には `HandleFact` を使う。これは `Run` の関数として動き、衝突のあとでやり直す。メールのようなデータベースの外の効果には `ActOnFact` を使う。これは、事実を記録し、効果を起こし、コミットするまでを1回だけ実行する。同じ事実が2回目に届くと、同じ封筒でもイベントの別のバージョンでも、記録が見つかるので何もしない。
7. ワーカーは、キューを読む処理と並べて `platform/retention.Pruner` を動かす。これは `module.go` の `NewPruner` が文脈のユースケースの上に組み立て、そのユースケースは文脈のプロセスとして動く。起動したときと、その後の1時間ごとに、文脈がイベントから保存したもののうち、個人データの保存期間を過ぎたものを削除する。期間は文脈の AsyncAPI 文書が宣言し、キューとデッドレターキューも同じ日数に従う（TPL-0031）。

配信は少なくとも1回であり、イベントは順序が入れ替わって届くこともある。そのため、受け取る側はどれも冪等である（TPL-0013）。状態を保つ受け取る側は、1つの `subject` のイベントの `sequence` を比べる。封筒の `time` は、読む人のためのものである（TPL-0031）。
AWS では、バスとキューは手元と同じモジュールから、ユニット `platform` と、受け取る各文脈のユニット `contexts/<context>` が作る（[インフラ](#インフラ)）。手元の環境では、Terraform がそれらを AWS Emulator に適用する（`infra/local/`、TPL-0015、TPL-0017）。

定期の処理は、手順5から同じ道をたどる（TPL-0036）。ジョブの時刻になると、Amazon EventBridge Scheduler のスケジュールが、型 `<context>.job.<job>` の呼び出しの封筒を、その文脈のキューに置く。スケジュールは、自分の再試行のポリシーと、デッドレターキュー `<context>-jobs-undelivered` を持つ（`infra/modules/job-schedules`）。受け取る側は、`cmd/<context>` がジョブの一覧（`platform/job`）に挙げたジョブのハンドラーに、それを渡す。一覧にないジョブの呼び出しにはエラーで答え、デッドレターキューに行かせる。ハンドラーは、文脈のプロセスとしてユースケースを動かす。ユースケースは、1つのトランザクションの中で、呼び出しの事実を記録し、ジョブのロックを取る（`platform/postgres.RunJob`）。そのため、同じ呼び出しが2回届いても2回目は何もしない。ほかの実行がロックを持っていれば、その実行はすぐに終わり、そのことをログに書く。
ジョブを持つ文脈のワーカーは、受け取る側の隣で、2つ目の `platform/retention.Pruner` も動かす。これは、ジョブの呼び出しの事実を、その配信がもう届きえなくなった `job.InvocationRetention`（29日）のあとに受信箱から消し、イベントの事実は残す。
ここまでが TPL-0036 の1つ目の方式で、実行が数秒で終わるジョブのためのものである。2つ目の方式のジョブは、長い実行のためのもので、自分の ECS のタスクを持つ。そのスケジュールは、タスク定義 `<environment>-<context>-job-<job>`（`infra/modules/context-service`）のタスクを起動し、タスクは文脈のコマンドのモード `job <job>` を動かす。このモード（`platform/job.RunTask`）は、実行のあいだずっとジョブのロックを持つ。ロックは `platform/postgres.HoldJobLock` のセッションのロックである。モードはジョブのハンドラーを1回動かす。仕事を終えたときと、ほかの実行がロックを持っていたときは状態 0 で、失敗したときはほかの状態で終わる。この実行には封筒がなく、受信箱に事実を残さない。ユースケースは、残っている仕事を自分のデータを見て決めるので、2回動いても安全である。実行は、新しいトレースを始める1つのスパン `run <context>.job.<job>` である。そのため、実行のログの行は、そのトレースの ID を持つ。`infra/modules/monitoring` のルール `<environment>-job-failed` は、このジョブのタスクのうち失敗したものを、アラームのトピックへ送る（[アラーム](docs/guides/alarms.ja.md#a-job-failed)）。
各ジョブのスケジュールと方式は、ファイル `infra/live/_units/contexts/<context>.jobs.json` が決め、ユニットも手元のシステムもこれを読む。手元でも、AWS Emulator が1つ目の方式のスケジュールを呼び出す。`make job` は、時刻を待たずに、スケジュールのメッセージをすぐキューに置く。2つ目の方式のジョブなら、そのモードをコンテナで動かす（[サービスを手元で動かす](docs/guides/run-locally.ja.md#ジョブを動かす)、[定期のジョブを足す](docs/guides/add-a-job.ja.md)）。
<!-- init:remove:begin -->
見本では、Reservation がジョブ `remind-organizers` を持ち、5分ごとに動かす。このジョブは、これから30分以内に始まる確定した予約の主催者に、開始時刻ごとに一度だけリマインダーを送る。送るのはイベント `reservation.ReservationReminderDue.v1` で、Notification がそれをメールにする。
Reservation は、2つ目の方式のジョブ `summarize-usage` も持ち、毎晩、東京の 03:00 に動かす。このジョブは、実行より前の UTC の7日について、部屋ごとの利用実績をテーブル `room_usage` に書く。利用実績とは、各日に始まる確定した予約の数と、それらが部屋を押さえる分数である。このテーブルを読むものは、まだない。
<!-- init:remove:end -->

## データベース

PostgreSQL 18 の1つのデータベースに、すべての文脈が入る（TPL-0009）。pgschema が管理しないものは、文脈ごとに `db/bootstrap.sql` が作る。スキーマ `<context>`、所有者のロール `<context>_owner`、実行時のロール `<context>_runtime` である。所有者のロールはスキーマを所有し、pgschema はこのロールで動く。サービスは実行時のロールで接続する。テーブルは文脈の `schema.sql` が作る。

- 実行時のロールは自分のスキーマを使え、文脈の `schema.sql` が各テーブルへの `SELECT`・`INSERT`・`UPDATE`・`DELETE` を与える。ほかのスキーマには何の権限もなく、自分のスキーマも変えられない。`public` にオブジェクトを作れるロールもない。
- 文脈の各ロールの検索パスは `<context>, extensions` なので、SQL にスキーマの名前は書かない。拡張はスキーマ `extensions` に置く。
- 文脈の `schema.sql` は、そのスキーマのあるべき状態である。pgschema はこれをデータベースに適用し（`make db-apply`）、sqlc はこれを読んでクエリに型を付ける（`make gen`）。tbls は、これから `docs/generated/db/<context>/` を書く（`make gen-db-docs`）。
- 手元では、`compose.yaml` が PostgreSQL を `127.0.0.1:15432` で動かし、`db/local.sql` が各ロールに自分の名前をパスワードとして与える。手元のシステムはデータベース `app` を使い、結合テストは同じサーバーにある専用のデータベース `app_test` を使う。
- AWS では、データベースは Aurora PostgreSQL である。デプロイのたびに、その前に、タスクが `db/Dockerfile` のイメージをマスターユーザーとして動かす。マスターユーザーはスーパーユーザーではない。タスクは `db/bootstrap.sql` を実行し、各ロールのパスワードを Secrets Manager のシークレットから設定し、すべての `schema.sql` を適用する（TPL-0016）。

<!-- init:remove:begin -->
見本の部分は次のとおりである。

| 部分 | Facility | Reservation | Notification |
|---|---|---|---|
| スキーマ | `facility` | `reservation` | `notification` |
| 所有者のロール。スキーマを所有し、pgschema がこのロールで動く | `facility_owner` | `reservation_owner` | `notification_owner` |
| 実行時のロール。サービスがこのロールで接続する | `facility_runtime` | `reservation_runtime` | `notification_runtime` |
| テーブル（`schema.sql` が作る） | `rooms`、`outbox` | `reservations`、`idempotency_keys`、`outbox`、`retired_rooms`、`inbox` | `notifications`（受信箱） |

Reservation の排他制約が必要とする拡張 `btree_gist` は、スキーマ `extensions` に置く。

<!-- init:remove:end -->
## インフラ

`infra/` には、AWS の環境（stg と prd）と手元の環境の Terraform を置く（TPL-0015）。
AWS にはまだ何も適用していない。モジュールは AWS provider のモックに対してテストし、すべてのユニットを検証し、stg のユニットを AWS Emulator でリハーサルする。[AWS にデプロイする](docs/guides/deploy.ja.md)は、アカウントを準備し、最初の適用で確かめることを挙げる。

### アカウントの中で動くもの

環境はそれぞれ専用の AWS アカウントであり、同じ部品を持つ。
VPC は、公開サブネットに唯一のロードバランサーと NAT ゲートウェイを、非公開サブネットに Fargate 上の ECS のサービス（Service Connect 付き）と AWS のサービスの VPC エンドポイントを持つ。データベースサブネットには Aurora PostgreSQL 18 を持つ。
EventBridge のイベントバス、SQS のキュー、Amazon Cognito のユーザープールは、VPC の外にある。

<!-- init:remove:begin -->
見本では次のようになる。

```mermaid
flowchart LR
    browser["ブラウザー"]
    subgraph vpc["1つの環境の VPC"]
        subgraph public["公開サブネット"]
            alb["ロードバランサー<br/>HTTPS、唯一の公開の入口"]
            nat["NAT ゲートウェイ<br/>web のためのただ 1 つの出口"]
        end
        subgraph private["非公開サブネット：Fargate 上の ECS と Service Connect"]
            web["web<br/>Next.js"]
            facility["facility<br/>API"]
            reservation["reservation<br/>API"]
            facilityrelay["facility-relay"]
            relay["reservation-relay"]
            consumer["reservation-consumer"]
            worker["notification-worker"]
            endpoints["VPC エンドポイント<br/>ECR、S3、Logs、Secrets Manager、<br/>ECS エージェント、EventBridge、SQS、SES、<br/>X-Ray、CloudWatch"]
        end
        subgraph data["データベースサブネット"]
            aurora[("Aurora PostgreSQL 18<br/>文脈ごとのスキーマ")]
        end
    end
    bus["EventBridge<br/>バス contexts"]
    queue["SQS<br/>notification-events"]
    reservationqueue["SQS<br/>reservation-events"]
    ses["Amazon SES"]
    telemetry["AWS X-Ray、Amazon CloudWatch<br/>スパンとメトリクス"]
    cognito["Amazon Cognito<br/>ユーザープール、マネージドログイン"]
    browser -- "HTTPS" --> alb
    browser -- "サインイン" --> cognito
    web -- "HTTPS、OpenID Connect" --> nat
    nat --> cognito
    alb --> web
    web -- "http://facility:8080" --> facility
    web -- "http://reservation:8080" --> reservation
    reservation -- "http://facility:8080" --> facility
    facility --> aurora
    reservation --> aurora
    facilityrelay --> aurora
    relay --> aurora
    consumer --> aurora
    worker --> aurora
    facilityrelay -- "PutEvents" --> endpoints
    relay -- "PutEvents" --> endpoints
    worker -- "ReceiveMessage、SendEmail" --> endpoints
    consumer -- "ReceiveMessage" --> endpoints
    endpoints --> bus
    bus -- "Notification のルール" --> queue
    bus -- "Reservation のルール" --> reservationqueue
    endpoints --> queue
    endpoints --> reservationqueue
    endpoints --> ses
    endpoints --> telemetry
```

図に描いていないもの：デプロイのたびにデータベースを準備するタスク、各プロセスの隣のコレクター、イメージのリポジトリ、CloudWatch Logs のログ、GitHub Actions のロール。コレクターは、エンドポイントを通してスパンとメトリクスを送る。

<!-- init:remove:end -->
- `compose.yaml` の各プロセスは、同じイメージと同じコマンドで、ECS のサービスとして動く。文脈の API はサービス `<context>` であり、各ワーカーはサービス `<context>-<worker>` である（[プロセス](#プロセス)）。1つの文脈のサービスは、タスク実行ロールとタスクロールを1つずつ共有する。タスクロールが許すのは、その文脈が呼ぶものだけである（TPL-0014）。
- web のものも含め、どのタスクも OpenTelemetry のコレクター（`infra/collector`）を 2 つ目のコンテナとして動かす。コレクターは、プロセスと同じく必須のコンテナである。プロセスは、スパンとメトリクスをタスクのループバックアドレスでコレクターに送る。コレクターは、それらをタスクロールで署名し、VPC エンドポイントを通して AWS X-Ray と Amazon CloudWatch に送る。X-Ray は、スパンをサービスのロググループに、そのログの行と並べて書く。プロセスが残すトレースの割合は、`env.hcl` の `trace_sampling_ratio` が決める。stg ではすべて残す（TPL-0035、[バックエンドと Web サーバーを観測する](docs/guides/observe.ja.md#aws-の中)）。
- インターネットから届くのは、モジュール `web` のロードバランサーだけである。API にはロードバランサーもパブリックアドレスもない。サービスは、ECS Service Connect を通して `http://<context>:8080` で API を呼ぶ。Docker Compose の中と同じアドレスである（TPL-0014）。
- 各文脈は自分のセキュリティグループを持ち、文脈の API とワーカーがそれを共有する。web のタスクも自分のグループを持つ。文脈の API が 8080 で受け入れるのは、文書の `x-callers` が名指す呼び出し元のグループだけである。そのため、web や文脈のタスク（リレーとワーカーを含む）が届くのは、web やその文脈を名指す文書を持つ API だけである（TPL-0033）。すべてのタスクが加わるユニット `platform` のグループは、VPC のエンドポイントにしか届かない。
- タスクは、VPC エンドポイントを通して AWS のサービスに届く。非公開サブネットには、1 つの NAT ゲートウェイを通るインターネットへの経路がある。これは Web のタスクだけのためのものである。Web のタスクは Amazon Cognito で人をサインインさせるが、そのドメインに届く VPC エンドポイントはない（TPL-0030）。Web のタスクのグループはどのアドレスへの HTTPS も許可し、ほかのセキュリティグループは VPC の外のアドレス範囲を名指ししない（TPL-0014）。
  各エンドポイントのポリシーが通すのは、自分のアカウントのプリンシパルが自分のアカウントのリソースを呼ぶ要求である。Amazon S3 のゲートウェイエンドポイントは、それに加えて、Amazon ECR が AWS のバケットに置くイメージのレイヤーの読み取りを通す。そのため、タスクは別のアカウントのリソースに届かず、別のアカウントの認証情報も使えない（TPL-0033、[モジュールの README](infra/modules/network/README.ja.md)）。
- 各サービスは、Secrets Manager にある実行時のロールのシークレットから `DATABASE_URL` を受け取る。クラスターにリーダーがある間は、リーダーエンドポイントの `DATABASE_READ_URL` も受け取る（TPL-0032）。クラスターは、stg では 0 ACU からの Aurora Serverless v2、prd では provisioned のインスタンス2つである（TPL-0016）。stg のクラスターは、タスクが動いていないあいだ一時停止する。
- 稼働時間のある環境では、どのサービスも Application Auto Scaling のスケーラブルターゲットを1つと、スケジュールされたアクションを2つ持つ。稼働時間は `env.hcl` の `working_hours` である。一方のアクションは、毎日の稼働時間の終わりにタスクを止める。もう一方は、始まりの時刻にタスクを起動する。stg は、稼働日の東京の 08:00–20:00 に動き、prd には稼働時間がない（TPL-0034、[AWS にデプロイする](docs/guides/deploy.ja.md#稼働時間)）。
- Web サーバーはセッションのシークレットと自身の秘密鍵を、各文脈の API は文書が名指す呼び出し元の公開鍵を、ユニット `keys` から受け取る。どれも Secrets Manager のシークレットである。各サービスの実行ロールが読むのは、そのタスクのシークレットだけなので、ほかの呼び出し元の秘密鍵を読むタスクはない（TPL-0030、[鍵を入れ替える](docs/guides/replace-a-key.ja.md)）。
- ユニット `identity` は、OpenID Connect のプロバイダーを作る。Amazon Cognito のプレフィックスドメインにマネージドログインを置いたユーザープール、Web サーバーの公開クライアント、役割ごとのグループである。Amazon Cognito は、人のグループをクレーム `cognito:groups` に並べる。web のユニットは、発行者、クライアント、このクレーム、サイトのオリジン、サインアウトのアドレスを `identity` の出力から読み、タスクに渡す（TPL-0030、[モジュールの README](infra/modules/identity/README.ja.md)）。人に役割を与えるのは、運用者の手作業である（[AWS にデプロイする](docs/guides/deploy.ja.md#最初の適用のあと)）。
- イベントバスとそのアーカイブはユニット `platform` が作る。受け取る文脈のキュー、デッドレターキュー、ルール、ルールのターゲットのデッドレターキューは、その文脈のユニットが作る。どちらも、手元の環境が適用するのと同じモジュールを使う（TPL-0013、TPL-0035）。手元の環境にアーカイブはない。
- ロードバランサーは、CloudWatch Logs を通して、モジュール `web` のバケットにアクセスログを書く。バケットはアカウントのキーで暗号化され、`env.hcl` が示す日数だけログを持つ（[バックエンドと Web サーバーを観測する](docs/guides/observe.ja.md#ロードバランサーのアクセスログ)）。
- ユニット `monitoring` は、環境のアラームと、ダッシュボード 1 つと、どのアラームも状態の変化を送る Amazon SNS のトピックを作る。トピックは、アカウントのキーで暗号化する。誰がトピックを購読するかは、`env.hcl` の `alarm_subscribers` が示す。各アラームが見るものは、ほかのユニットの出力から読み、そのどれも持たない。このモジュールは、監視のうち CloudWatch に依存する部分であり、データをほかへ送る利用者はこれを置き換える（TPL-0035、[アラーム](docs/guides/alarms.ja.md)）。

### ユニット

`infra/live/<environment>/` は、どの環境でも同じユニットを持つ。Terragrunt は、各ユニットをそれぞれの state で適用する（TPL-0015）。

| ユニット | モジュール | 作るもの |
|---|---|---|
| `ci` | `github-oidc` | GitHub Actions が引き受けるロール。`github-plan` と `github-deploy`、stg ではスモークテスト用の `github-smoke` もある（TPL-0018） |
| `network` | `network` | VPC、その公開・非公開・データベースのサブネット、AWS のサービスのエンドポイント、Web のタスクのための NAT ゲートウェイ |
| `registry` | `registry` | イメージごとの Amazon ECR のリポジトリ。各文脈のもの、`web`、`db`、`collector` である |
| `database` | `database` | Aurora のクラスター、各文脈のロールのシークレット、データベースを準備するタスク |
| `platform` | `platform` | ECS のクラスター、Service Connect の名前空間、イベントバスとそのアーカイブ（`event-bus`）、サービスのセキュリティグループ |
| `keys` | `keys` | Web サーバーのセッションのシークレットと、API の各呼び出し元の鍵ペア。`env.hcl` の `key_generations` の世代ごと、ペアの片方ごとに、シークレットを1つ作る（TPL-0030） |
| `contexts/<context>` | `context-service` | 1つの文脈のサービス、ロール、ログ、セキュリティグループ、購読（`event-subscription`）。その文脈が呼んでよい API を呼ぶためのルール |
| `identity` | `identity` | Amazon Cognito のユーザープール、マネージドログインを置くそのドメイン、Web サーバーのクライアント、役割ごとのグループ（TPL-0030） |
| `web` | `web` | Next.js のサービス、公開のロードバランサー、そのアクセスログのバケット、証明書、DNS レコード。サーバーが呼んでよい API を呼ぶためのルール |
| `monitoring` | `monitoring` | 環境のアラーム、そのダッシュボード、アラームが状態の変化を送るトピックとそのキー、ECS のデプロイの失敗をトピックに送るルール（TPL-0035） |

- `infra/live/<environment>/<unit>/terragrunt.hcl` は、どれも同じファイルである。ユニットが作るものは `infra/live/_units/<unit>.hcl` に、環境が何であるかはその `env.hcl` に、すべてに共通のもの（文脈の一覧など）は `infra/live/system.hcl` にある。
- `infra/live/root.hcl` は、各ユニットに3つのものを与える。S3 の state、その環境のアカウントしか受け付けない provider、`providers.lock.hcl` のチェックサムを伴う `infra/live/providers.hcl` の provider である。
- `infra/callers/<caller>.gen.json` は、`web` と各文脈が呼んでよい API を持つ。`make gen` が API の文書の `x-callers` から書く（TPL-0033）。呼び出し元のユニットは自分のファイルを読み、各 API のグループをその文脈のユニットから受け取る。API のアドレスのために、もともとそのユニットに依存している。そして、呼び出しごとに2つのルールを作る。自分のグループの送信のルールと、API のグループの受信のルールである。そのため、API のユニットは呼び出し元について何も要らず、呼び出し元より先に適用される。

### デプロイ

ワークフロー `Deploy` は、`main` へのマージのたびに `make deploy ENV=stg` と stg のスモークテストを実行する。レビュー担当者がジョブを承認したあとには、`make deploy ENV=prd` を実行する（TPL-0018）。デプロイは、次の5つをこの順に行う（`tools/scripts/infra.sh`）。

1. ユニット `registry` を適用する。続けて、レジストリにまだないタグのイメージをビルドしてプッシュする。タグは、そのイメージの元になるファイルのハッシュである（`tools/scripts/images.sh`）。
2. ユニット `network`、`database`、`platform` を適用する。
3. データベースを準備するタスクを実行し、その終了を待つ。タスクは、マスターユーザーとして `db/bootstrap.sql` を実行し、ロールのパスワードを設定し、各文脈の `schema.sql` を pgschema で適用する（TPL-0010）。スキーマは、古いコードが動いているうちに変わる。
4. すべてのユニットを適用する。新しいタスク定義を得て再起動するのは、イメージの変わったサービスだけである。タスクが正常にならないデプロイは、ECS が元に戻す。
5. クラスターのすべてのサービスが、手順4の始めたデプロイで安定するまで待つ。待つのは最長15分で、安定しなければ失敗する。ECS がサービスを元に戻した場合も失敗する。そのサービスは、古いタスクのままで落ち着いているが、失敗とみなす（`tools/scripts/infra-steady.sh`、TPL-0035）。

stg の稼働時間の外では、手順4が各サービスを元の数へ戻す。そのため、デプロイはタスクを起動し、手順5はそれを待つ。タスクは、次の稼働時間の終わりまで動く（TPL-0034）。

続いて、stg のスモークテスト `make smoke-deployed ENV=stg` を実行する（TPL-0035、`tools/scripts/smoke-deployed.sh`）。テストは、この実行のためのユーザーをユーザープールに作る。そして、`frontend/e2e/` のシナリオのうち `@deployed` を付けたものを、そのユーザーとしてブラウザーで stg の公開の入口から実行し、ユーザーを削除する。最後に、シナリオが期待する各メールについて、送信を記録するログの行を各文脈で待つ。メールは Amazon SES のメールボックスシミュレーターへ送られる。prd のジョブは stg のジョブを必要とするので、prd はスモークテストを待ち、そのあとで承認を待つ。prd ではスモークテストを実行しない（[AWS にデプロイする](docs/guides/deploy.ja.md#スモークテスト)）。

プルリクエストでは、ワークフロー `Plan` が、読めるが変えられないロールとして、stg と prd の `make infra-plan` を実行する。

### 手元の環境

| パス | 中身 |
|---|---|
| `infra/modules/event-bus` | すべての文脈の統合イベントが通る、EventBridge のバス |
| `infra/modules/event-subscription` | 受け取る文脈1つの購読。そのキュー、デッドレターキュー、イベントを選んでキューに送るルール |
| `infra/local/` | 2つのモジュールを AWS Emulator に適用するルート。バス `contexts` と、受け取る各文脈の購読を作る。このマシンの上のエンドポイントしか受け付けない |
| `infra/subscriptions/` | 受け取る各文脈が何を購読するか。`make gen` が、文脈の AsyncAPI 文書から書く（TPL-0031）。`infra/local/` と文脈のユニットは、同じファイルを読む |
| `infra/local/aws-emulator/` | AWS Emulator のイメージの Dockerfile と、そのパッケージを確かめる公開鍵 |

`make up`・`make smoke`・`make e2e` は、`tools/scripts/aws.sh apply`（`make aws-apply`）で `infra/local/` を、エミュレーターのリージョン `us-east-1` に適用する。`make rehearse-infra` は、stg のユニットを同じエミュレーターの `ap-northeast-1` に適用し、手元のシステムには手を付けない（TPL-0017）。

<!-- init:remove:begin -->
見本で受け取る文脈は Notification だけであり、その購読はユニット `contexts/notification` と `infra/local/` が作る。
ユニット `contexts/reservation` は Reservation に Facility を呼ばせ、ユニット `web` はサーバーに両方の API を呼ばせる。Notification のグループは、8080 で何も受け入れない。

<!-- init:remove:end -->
## 決まりと、それを守らせるもの

次の決まりはどれも、変更が決まりを破るとチェックが失敗するので守られる。
`make check` はネットワークを使わずに数秒で終わる。`make check-all` は、遅いチェックや、手元の PostgreSQL と AWS Emulator を要するチェックを加えたもので、CI が実行する。

| 決まり | 守らせるもの | 失敗する場面 |
|---|---|---|
| 文脈は、ほかの文脈のパッケージを import しない（TPL-0005） | Go のコンパイラー（`internal/<context>/internal/` の下のパッケージについて）。`lint-arch` のルール `arch/context-import`（すべてのパッケージとすべてのテストについて） | `make check` |
| `module.go` のパッケージを import するのは `cmd/<context>` だけである（TPL-0005） | `lint-arch` のルール `arch/module-import` | `make check` |
| `platform/` はどの文脈も知らない（TPL-0004） | `lint-arch` のルール `arch/platform-import` | `make check` |
| OpenTelemetry の SDK・エクスポーター・プロパゲーター・計装と、X-Ray・CloudWatch・Datadog・New Relic のような監視のベンダーのキットを import するのは、`platform/` だけである。ほかのコードは、OpenTelemetry の API（`otel`・`trace`・`attribute`・`codes`）だけを使う。文脈のコードはどのベンダーも名指さない（TPL-0035） | `lint-arch` のルール `arch/telemetry-import`。`platform/` の外のすべてのパッケージが対象で、テストとコマンドも含む | `make check` |
| リクエスト、その API がほかの API を呼ぶこと、リクエストが引き起こすイベント、その発行、その処理は、1つのトレースを共有する。スパンの中で書いたログの行は、どれもトレースとスパンの ID を持つ（TPL-0035） | メモリーの中のエクスポーター（`telemetrytest`）を使う、`platform/telemetry`・`platform/logging`・`platform/outbox`・`platform/httpserver` のテスト。ほかの API の各クライアントのテスト。`platform/awsevents` と、各発行側の中継の結合テスト | `make check`、`make check-all` |
| コンテキストがある場所では、slog の呼び出しはコンテキストを渡す。その行がトレースの ID を持つためである（TPL-0035） | sloglint の `context: scope`（`lint-go`） | `make check` |
| ログの各フィールドのキーはスネークケースであり、`actor_id` のような TPL-0035 の表のフィールドに別名はない（TPL-0035） | sloglint の `key-naming-case` と `forbidden-keys`（`lint-go`） | `make check` |
| 何かを変えるユースケースは、結果とともに、誰が何をしたかの行を1つ書く。何も変えないユースケースは行を書かない（TPL-0035） | `lint-arch` のルール `arch/use-case-line`（`app` の各ユースケースと、`module.go` の外でのその呼び出しについて）。`platform/usecase` と各文脈のモジュールのテスト | `make check`、`make check-all` |
| ログは、トークンもクエリもリクエストの本文も持たない。アダプターのエラーは、渡された人のアドレスを引用しない（TPL-0035） | `platform/httpserver` のテスト（`secrets_test.go`）と、メーラーのようにアドレスを渡される各アダプターのテスト | `make check` |
| プロセスは、環境が示す送り先にだけメトリクスを送る。どのメトリクスも ID を持たない。中継は、待っているいちばん古いイベントの経過時間を報告する（TPL-0035） | メモリーの中のリーダー（`telemetrytest.Metric`）を使う、`platform/telemetry` と `platform/outbox` のテスト。各発行側の送信箱の結合テスト | `make check`、`make check-all` |
| 依存は内側を向く。`adapter` から `app`、`app` から `domain` へ向かい、アダプターどうしは import し合わない（TPL-0004） | `lint-arch` のルール `arch/layer` | `make check` |
| ドメインは I/O をせず、時計を読まない（TPL-0004） | `lint-arch` のルール `arch/domain-purity`（標準ライブラリのパッケージの許可リスト）と `arch/domain-clock`（`time.Now` などを禁じる） | `make check` |
| API の文書の各操作には、正しい型のハンドラーがある（TPL-0006） | Go のコンパイラー。oapi-codegen が生成する strict server のインターフェースを通して調べる | `make check` |
| 生成コードは、生成器がいまの正から書く内容と同じである（TPL-0007 の層2） | oapi-codegen には `gen-check-api`、sqlc には `gen-check-sqlc`、openapi-typescript には `gen-check-api-ts`（Redocly CLI がフロントエンドの並べた操作だけに絞った API の文書について） | `make check` |
| API の文書が許さないフロントエンドの呼び出しは、パス・パラメーター・本文のどれについても失敗する（TPL-0007 の層1） | TypeScript のコンパイラー。openapi-fetch が生成された `paths` から取る型で調べる（`lint-frontend-types`） | `make check` |
| API の文書にない HTTP のルートはない（TPL-0007 の層3） | `lint-arch` のルール `arch/route-registration`。ルートを登録できるのは、生成コードと `platform/httpserver` だけである | `make check` |
| API の文書に反するリクエストは、どのハンドラーにも届かない（TPL-0007） | `platform/httpserver` のリクエストの検証（kin-openapi） | 実行時 |
| 有効なトークンのないリクエストは、どのハンドラーにも届かない。文書が名指す呼び出し元の鍵が1つでも欠けた API は起動しない（TPL-0030） | `platform/httpserver` と `platform/apitoken`（golang-jwt）。そのテストが、拒否の一つひとつを証明する | 実行時、`make check` |
| API が信頼するのは、文書の `x-callers` が名指す呼び出し元（web か、自分以外の文脈）のトークンだけである。API のクライアントを持つ文脈やフロントエンドは、その文書に名指され、名指された呼び出し元はどれもクライアントを持つ（TPL-0033） | `lint-contracts` のルール `callers/required`・`callers/unknown`・`callers/own`・`callers/duplicate`。`lint-callers` のルール `callers/not-named` と `callers/no-client`。生成した一覧には `gen-check-api`。各文脈の API のテストは、文書が名指さない発行者のトークンを拒むことを確かめる | `make check` |
| クライアントは、呼び出し元が API の文書の `operationId` で並べた操作だけを持つ。フロントエンドは、並べていない操作を呼ばない（TPL-0033） | 各クライアントの一覧（`oapi-codegen.yaml` の `output-options.include-operation-ids`、または `frontend/src/lib/api/<context>.operations.yaml`）。`lint-callers` のルール `callers/no-list`・`callers/unknown-operation`・`callers/duplicate`。生成したクライアントと型には `gen-check-api` と `gen-check-api-ts`。フロントエンドの一覧にない操作の呼び出しには TypeScript のコンパイラー（`lint-frontend-types`） | `make check` |
| 別の文脈から呼ばれる文脈は、自分では文脈を呼ばない（TPL-0033） | `lint-arch` のルール `arch/one-step`。API の文書の `x-callers` が文脈を名指す文脈について、そのクライアント `adapter/<other>/oapi-codegen.yaml` を一つひとつ調べる。`x-callers` とクライアントは、どちらも `tools/internal/callers` を通して読む | `make check` |
| 文脈の間のつながりの一覧 `docs/generated/edges.md` は、クライアントの操作の一覧と AsyncAPI 文書から `make gen` が書く内容と同じである（TPL-0033） | `gen-check-edges`。一覧の中で違う最初の行を示す | `make check` |
| API の文書のどの操作も、`security: []` と示さない限りトークンを必要とし、そのときは 401 で答える（TPL-0030） | Redocly CLI のルール `rule/token-required`、`rule/token-requirement`、`rule/token-answer`（`lint-contracts`） | `make check` |
| 各応答は、ステータス・ヘッダー・本文のすべてで API の文書に合う。problem も例外ではない（TPL-0007 の層4） | API のテストのクライアント `platform/apitest`。すべての応答を kin-openapi で検証する | `make check` |
| どの problem も、リクエストのトレースの ID を `trace_id` に持つ（TPL-0008、TPL-0035） | problem を書く唯一の場所である `problem.Write`。API のテストとスモークテストで、ID のない problem を失敗させる `platform/apitest`。ID を必須にする、各 API の文書のスキーマ `Problem` | `make check`、`make check-all` |
| API の文書から生成したリクエストへの答えは、操作が宣言するステータスを持ち、文書が示すメディアタイプ・ヘッダー・本文を持つ。どのリクエストにも 5xx を返さず、文書が許すリクエストを読めないものや正しくないものとして拒まない（TPL-0007 の層5） | チェックアウトからビルドした API に対する Schemathesis（`test-api-fuzz`） | `make check-all` |
| 業務エラーにはそれぞれ専用の problem があり、problem にはそれぞれ `docs/problems/` のページがある（TPL-0008） | `problems.go` の switch に対するリンター exhaustive と、`problems_test.go` のテスト | `make check` |
| API の文書のエラーの応答は `application/problem+json` である（TPL-0008） | Redocly CLI のルール `rule/problem-details-only`（`lint-contracts`） | `make check` |
| API の文書は、バージョンでそう示さない限り、クライアントとの互換性を壊さない（TPL-0007 の層6） | oasdiff（`lint-contracts-breaking`） | `make check` |
| 文脈は、その AsyncAPI 文書が受け取るイベントを購読し、ハンドラーはそれぞれに case を持つ（TPL-0031） | イベントに行き着かない操作には `lint-events`。生成された購読と型には `gen-check-events`。ハンドラーの分岐には、リンター exhaustive（`lint-go`） | `make check` |
| イベントの個人データを受け取る文脈は、それを何日間保存するかを宣言する。キューとワーカーは、その日数に従う（TPL-0031） | 日数の宣言漏れには `lint-events`。生成された日数には `gen-check-events`。文脈のテーブルと、印のないプロパティは、レビュー | `make check` |
| 各イベントの JSON Schema は正しい形をしており、閉じておらず、スキーマに合う例を持ち、その文脈の AsyncAPI 文書のメッセージから参照される（TPL-0013） | `lint-events`。AsyncAPI 文書には Redocly CLI（`lint-contracts`） | `make check` |
| イベントの JSON Schema の変更は、そのバージョンを受け取る側を壊さない。AsyncAPI 文書が受け取っているイベントのスキーマのファイルは、削除されない（TPL-0013、TPL-0031） | `lint-events-breaking` | `make check` |
| 発行側が作る各統合イベントは、その型の JSON Schema に合う（TPL-0013） | 発行側の詰め替えのテスト（`adapter/event/events_test.go`）の `eventtest.AssertMatchesContract` | `make check` |
| ドメインイベントにはどれも詰め替えの case がある。case はそれを発行するか、文脈の中にとどめる。黙って捨てられるものはない（TPL-0013、TPL-0031） | 詰め替えのテスト。ドメインに加わった種類のイベントに見本がなければ失敗し、見本があっても case と契約がなければ失敗する。実行時には、詰め替えが変更を失敗させる | `make check`・実行時 |
| 受け取る側は、受け取るイベントのすべての例を読める（TPL-0013） | JSON Schema のすべての例をハンドラーに渡す、受け取る側のハンドラーのテスト（`internal/adapter/event/events_test.go`） | `make check` |
| 受け取る側は、読まない型のイベントにエラーを返す。そのイベントはデッドレターキューに行き着く（TPL-0031） | 受け取る側のハンドラーのテスト | `make check` |
| `app` は封筒を受け渡すだけで、イベントのデータを読まない。データの形を知るのは `adapter/event/` だけである（TPL-0031） | `lint-arch` のルール `arch/event-data`（封筒を import する `app` のすべてのパッケージについて。テストは除く） | `make check` |
| どのユースケースも操作者を入力のフィールド `Actor` として受け取り、`domain` と `app` のコードは、操作者もほかのどの値もコンテキストから読まない（TPL-0030） | `lint-arch` のルール `arch/actor-input`（最初の引数が `context.Context` である、`app` のエクスポートされた関数とメソッドについて）と `arch/actor-context`（`domain` と `app` での `platform/apitoken` の import と、コンテキストの `Value` の呼び出しについて。テストは除く） | `make check` |
| 役割を必要とする操作は、その役割を持たない人と文脈のプロセスを 403 で拒む（TPL-0030） | 役割による決まりの単体テストと、その操作の API テスト | `make check` |
| イベントは、その変更がコミットされたときに限り保存される（TPL-0013） | 変更のトランザクションの中で送信箱に書くこと。発行側のストアの結合テスト | `make check-all` |
| ユースケースは、データベースの処理を1つのトランザクションで実行し、競合のあとはやり直す。クライアントが古いバージョンを読んだ変更は、決してやり直さない（TPL-0032） | `platform/postgres.Run` と、その単体テスト、各競合を起こす結合テスト。`app/apptest` の偽物を使うユースケースのテスト。2つの変更がぶつかる、ストアの結合テスト | `make check`、`make check-all` |
| トランザクションの関数は、受け取ったストアを通してデータベースだけに触れ、2つ目のトランザクションを始めない（TPL-0032） | `lint-arch` のルール `arch/transaction-port` と `arch/transaction-nested`。関数そのものが使うポートを見つけ、関数が呼ぶ補助関数の中のポートは見ない | `make check` |
| トランザクションを開始し終了するのは `platform/postgres` だけである（TPL-0032） | `lint-arch` のルール `arch/transaction-begin`（pgx か `database/sql` を import するすべてのパッケージについて。テストは除く） | `make check` |
| 文脈のコマンドとユニットは、同じジョブを同じ方式で挙げる（TPL-0036） | `lint-arch` のルール `arch/job-list`。`cmd/<context>` のジョブの一覧を `infra/live/_units/contexts/<context>.jobs.json` と比べ、ユニットがそのファイルを読むことも確かめる | `make check` |
| ジョブを動かすユースケースは、呼び出しの事実を記録し、ジョブのロックを取る。そのため、2回目の配信は何もせず、2つの実行が重なることはない。方式 task のジョブは、実行のあいだずっとロックを持って動く（TPL-0036） | `lint-arch` のルール `arch/job-lock`。入力に `job.Invocation` を持つユースケースの本体を見る。方式 task のジョブを持つ文脈では、コマンドに `job.RunTask` の呼び出しを求める。`platform/postgres.RunJob` の統合テストと、`postgres.JobLock` の上の `job.RunTask` の統合テスト | `make check`、`make check-all` |
| ジョブのスケジュールは、その文脈のキューにだけ送るか、そのジョブのタスク定義だけを起動する。自分の再試行のポリシーと、アラームが見張るデッドレターキューを持つ。失敗したジョブのタスクは、アラームのトピックに届く（TPL-0036） | `infra/modules/job-schedules`、`context-service`、`monitoring` のテスト。失敗したジョブのルールのパターンを AWS Emulator で試す `platform/job` のテスト。リハーサル（`rehearse/alarms`） | `make check-all` |
| 2つの中継が、同じイベントを同時に発行することはない（TPL-0013） | 送信箱のクエリの `FOR UPDATE SKIP LOCKED`。重なって送信箱を読む、送信箱の結合テスト | `make check-all` |
| 中継は、1つの subject のイベントを `sequence` の順に発行する。待っているイベントが止めるのは、自分の subject のイベントだけである（TPL-0031） | 送信箱のクエリで、列 `subject` と `sequence` を見る `NOT EXISTS`。送信箱の結合テスト。これは、ブローカーが拒んだイベントと読めない行とほかの中継が押さえているイベントを試す | `make check-all` |
| 受け取る側は、各事実を1回だけ処理する。その事実のイベントが何回、どのバージョンで配信されても変わらない（TPL-0013、TPL-0031） | `platform/postgres` の受信箱。受け取る側のテーブルの上で働き、そのテーブルの中で、処理した事実の ID は一意である。受信箱のテスト。受け取る側の結合テスト。これは、繰り返しの配信と同時の配信と1つの事実の2つの封筒を試す | 実行時・`make check-all` |
| メッセージをキューから消すのは、ハンドラーが受け取ったあとだけであり、失敗し続けるメッセージはデッドレターキューに移る（TPL-0013） | `platform/awsevents.Consumer`。AWS Emulator に対するその結合テスト | `make check-all` |
| イベントは、送信箱からバスとキューを通って受け取る側まで届く（TPL-0013、TPL-0017） | `make smoke`。ただし、`backend/test/smoke/` のテストが受け取る側の処理の結果を待つときに限る | `make check-all` |
| 文脈は自分のテーブルにだけクエリを出す（TPL-0005、TPL-0009） | 文脈の `schema.sql` だけを読む sqlc。実行時のロールの権限（各文脈の結合テストが試す） | `make check`・実行時・`make check-all` |
| SQL には、ほかの文脈のスキーマの名前も、自分のスキーマの名前も書かない。外部キーで文脈をまたぐと、前者を書くことになる（TPL-0005、TPL-0009） | `lint-arch` のルール `arch/schema-reference` | `make check` |
| 各クエリはスキーマに対して prepare でき、`WHERE` のない `UPDATE` や `DELETE` はない（TPL-0011） | `sqlc vet`（`lint-sqlc`） | `make check-all` |
| スキーマの変更は、使用中のデータベースに対して安全である（TPL-0010） | ベースのコミットからの pgschema の plan に対する squawk（`lint-sql-plan`）。危険な SQL 文が通るのは、`schema-changes.allow` にレビューを経た行があるときだけである | `make check-all` |
| テーブルと列にはすべてコメントがあり、スキーマの文書は最新である（TPL-0023） | tbls（`lint-db-docs`） | `make check-all` |
| 文脈の用語集は、`domain` パッケージ（ないときは `app`）がエクスポートする型をすべて、英語と日本語の両方で挙げる（TPL-0003） | `lint-arch` のルール `arch/glossary` | `make check` |
| 中核の文脈のドメインとユースケースのテストは、そのコードのどの変更にも気づく。生き残るミュータントはなく、どの行もテストで実行される。例外は、ミュータントが等価であることを示す、レビュー済みの `equivalent-mutants.allow` の行だけである（TPL-0003、TPL-0023） | `make/go.mk` の `MUTATION_PACKAGES` にあるパッケージに対する gomutants（`test-mutation`） | `make check-all` |
| フロントエンドの純粋なロジックの単体テストは、そのロジックのどの変更にも気づく。生き残るミュータントはなく、どの行もテストで実行される。例外は、ミュータントが等価であることを示す、レビュー済みの `equivalent-mutants.allow` の行だけである（TPL-0023） | `frontend/src/` のモジュールのうち、隣に `*.test.ts` があるものに対する StrykerJS（`test-mutation-frontend`） | `make check-all` |
| フロントエンドの機能はほかの機能を import せず、`lib` は機能を import しない（TPL-0003） | ESLint。eslint-plugin-boundaries のルール `boundaries/dependencies`（`lint-frontend`） | `make check` |
| API を呼ぶのは Next.js のサーバーだけである。`server/` の下のモジュールは `server-only` を import し、そのモジュールを import するクライアントコンポーネントはない（TPL-0014） | ESLint のルール `no-restricted-syntax`（`lint-frontend`）。クライアントコンポーネントが `server-only` を import したときの `next build` | `make check`・イメージのビルド |
| フロントエンドのリンクは、存在するルートを指す | Next.js の型付きのルート。TypeScript のコンパイラーで調べる（`lint-frontend-types`） | `make check` |
| どのページも、ビルドの時点で文脈のデータを描かない | リクエストを待つ `outcome`。ページがキャッシュしないデータを `<Suspense>` の外で読んだときの `next build` | イメージのビルド |
| フロントエンドの純粋なロジック（フォーム、problem、タイムゾーンの中の時刻）は、そのテストのとおりに動く | Node のテストランナーで動く単体テスト（`test-frontend`） | `make check` |
| OpenTelemetry のパッケージと監視ベンダーのキットを import するのは `frontend/src/lib/telemetry/` と `frontend/src/instrumentation.ts` だけであり、コンソールと標準出力に書くのは `lib/telemetry/log.ts` だけである（TPL-0035） | ESLint のルール `no-restricted-imports`、`import()` に対する `no-restricted-syntax`、`no-console`、`no-restricted-properties`（`lint-frontend`） | `make check` |
| Web サーバーのリクエストと、それがする API の呼び出しは1つのトレースを共有する。画面が示すどの problem もトレースの ID を持つ。Web サーバーのログのどの行も、トークン、鍵、クッキー、クエリ、リクエストの本文を含まない（TPL-0035） | メモリーのエクスポーターと API の代役を使う `frontend/src/lib/telemetry/` の単体テストと、`lib/problem.ts` の単体テスト（`test-frontend`）。API が応えない `frontend/e2e/` のシナリオ（`e2e`） | `make check`・`make check-all` |
| サインインした人のどのリクエストにも要る設定が欠けているか誤っていると、Web サーバーは起動しない（TPL-0035） | `frontend/src/lib/settings.ts` の単体テスト（`test-frontend`） | `make check` |
| 人がブラウザーで行うことは、画面から変更の結果まで動く。拒まれた変更は画面の言葉で表示される（TPL-0008、TPL-0017） | `make e2e`。`frontend/e2e/` のシナリオを、Playwright と Chromium で手元のシステムに対して実行する | `make check-all` |
| どの文脈の API にも、VPC の外からは届かない（TPL-0014） | `infra/modules/context-service` のテスト（`validate-terraform`）。公開のロードバランサーを `infra/modules/web/main.tf` に限って認める Trivy（`scan-config`、`.trivyignore.yaml`） | `make check`・`make check-all` |
| 文脈のタスクは、VPC の外のアドレス範囲には送らない。Web のタスクがそこへ送るのは、OpenID Connect のプロバイダーへの HTTPS だけである（TPL-0014、TPL-0030） | VPC の外のアドレスを `infra/modules/web/main.tf` に限って認める、Trivy のチェック AWS-0104（`scan-config`、`.trivyignore.yaml`）。`infra/modules/web`・`context-service`・`database`・`platform` のテスト（`validate-terraform`）。`rehearse-infra` は、stg のユニットが適用したタスクのグループについて、アドレス範囲を示すルールをすべてただ 1 つの出口と比べる（`rehearse/egress`） | `make check`・`make check-all` |
| Web サーバーのクライアントはシークレットを持たない。サーバーは、シークレットを持つときはコードと一緒に送り、持たないときは送らない（TPL-0030） | `infra/modules/identity` のテスト（`validate-terraform`）。`frontend/src/lib/session/` の単体テスト（`test-frontend`） | `make check`・`make check-all` |
| クライアントが許すコールバックとサインアウトのあとのアドレスは、Web サーバーが組み立てるものと一致する。どちらも、サイトのオリジンと `callbackPath` から作る。オリジンは、モジュール `web` がそのドメインと一致させる（TPL-0030） | `infra/modules/identity` と `web` のテスト（`validate-terraform`）。`callbackPath` をコードから読み、読めなければ失敗するユニット `identity`（`validate-live`、`rehearse-infra`） | `make check-all` |
| 文脈の API が 8080 で受け入れるのは、文書が名指す呼び出し元のセキュリティグループだけである。すべてのタスクが加わるグループのルールは、このポートを指定しない（TPL-0033） | `infra/callers/` の一覧。`gen-check-api` が `x-callers` と一致させる。`infra/modules/context-service`・`web`・`platform` のテスト（`validate-terraform`）。`rehearse-infra` は、stg のユニットが適用したタスクのグループについて、8080 のルールをすべてその一覧と比べる | `make check`・`make check-all` |
| 各 VPC エンドポイントが通すのは、自分のアカウントのプリンシパルが自分のアカウントのリソースを呼ぶ要求である。Amazon S3 のゲートウェイエンドポイントは、それ以外には Amazon ECR のレイヤーのバケットの読み取りだけを通す（TPL-0033） | `infra/modules/network` のテスト（`validate-terraform`） | `make check-all` |
| ほかの呼び出し元の秘密鍵を受け取るタスクはない。API が受け取るのは、文書が名指す呼び出し元の公開鍵だけである。署名も検証もしないプロセスは、鍵を受け取らない（TPL-0030） | `infra/modules/keys`・`web`・`context-service` のテスト（`validate-terraform`） | `make check-all` |
| `key_generations.api_token` の項目は、`infra/callers/` が API を挙げる呼び出し元と一致する。世代のリストは1つか2つの世代を持ち、同じ世代を2回挙げない（TPL-0030） | `infra/modules/keys` の `generations` の検証。ユニット `keys` の plan（`rehearse-infra`、`make infra-plan`）で働く。そのテスト（`validate-terraform`） | `make check-all` |
| Terraform の plan にも state にも鍵がない（TPL-0030） | `infra/modules/keys` のエフェメラルリソースと書き込み専用の引数。そのテスト（`validate-terraform`） | `make check-all` |
| デプロイが再起動するのは、変わった文脈だけである（TPL-0014） | 元になるファイルのハッシュで付ける各イメージのタグ（`tools/scripts/images.sh`）。文脈の元になるファイルが欠けないようにする、`lint-arch` のルール `arch/context-import` | `make check` |
| stg と prd は同じユニットを持ち、どの `terragrunt.hcl` も同じファイルで、どの `env.hcl` も同じキーを設定し、どの文脈にもユニットがある（TPL-0015） | `lint-infra-live` | `make check` |
| ほかのユニットの出力をモックにして、どのユニットも組み立てて検証できる（TPL-0015） | `validate-live` | `make check-all` |
| stg のユニットはデプロイと同じ順序で AWS Emulator に適用でき、prd のユニットはそれに対して plan できる（TPL-0015、TPL-0017） | `rehearse-infra` | `make check-all` |
| どのタスクも OpenTelemetry のコレクターを必須のコンテナとして動かし、どのプロセスもその起動を待ってループバックアドレスで送る。タスクロールが X-Ray と CloudWatch について許すのは、スパンとメトリクスの送信だけである（TPL-0035） | `infra/modules/context-service` と `web` のテスト（`validate-terraform`）。`rehearse-infra` は、stg のユニットが登録したとおりに各サービスのタスク定義を読む（`rehearse/collector`） | `make check-all` |
| コレクターは設定を受け付け、プロセスから OTLP を受け取る。スパンを X-Ray に、メトリクスを CloudWatch に、各サービス向けに署名して、各エンドポイントが受け取る形で送る（TPL-0035） | `images.sh` は、ビルドしたコレクターのイメージごとに `otelcol-contrib validate` を実行する。`test-collector-image` は、イメージを通してスパンとメトリクスをエンドポイントの代役（`tools/tests/otlp-standin`）に送る。代役は、各要求のパス、ヘッダー、署名を確かめる | `make check-all`、デプロイのたび |
| 各サービス、デッドレターキュー、イベントのルールにアラームがある。どのアラームも、デプロイの失敗のルールも、暗号化されたアラームのトピックに送る。トピックとそのキーのポリシーは、CloudWatch と EventBridge に発行を許す（TPL-0035） | `infra/modules/monitoring` のテスト（`validate-terraform`）。`rehearse-infra` は、ユニットが適用したとおりの stg のアラーム、トピック、ポリシーを読む（`rehearse/alarms`） | `make check-all` |
| 稼働時間のある環境では、どのサービスもその終わりに止まり、始まりに起動する。稼働時間のない環境では、どのサービスも止まらない（TPL-0034） | `infra/modules/context-service` と `web` のテスト（`validate-terraform`）。`rehearse-infra` は、stg のスケジュールされたアクションを、ユニットが適用したとおりに読む（`rehearse/hours`）。`test-infra-hours` は、API リファレンスの形の答えに対して、このルールと `make infra-start`、`make infra-stop` を試す | `make check`、`make check-all` |
| どのユニットも、`infra/live/providers.lock.hcl` にある provider だけを入れる（TPL-0024） | `infra/live/root.hcl` の `-lockfile=readonly` | Terragrunt の実行のたび |
| データベースを準備するイメージは、スーパーユーザーではないマスターユーザーとして動き、もう一度動かしても何も変えず、各実行時のロールには自分のスキーマだけを読ませる（TPL-0009、TPL-0016） | 手元の PostgreSQL に対する `test-db-image` | `make check-all` |
| prd が変わるのは、レビュー担当者がジョブを承認したあとのワークフローを通したときだけである（TPL-0018） | GitHub Actions の外では prd を拒む `tools/scripts/infra.sh`。GitHub の環境 `prd` | 実行時 |
| prd がデプロイされるのは、stg のスモークテストが通ったあとだけである。シナリオが stg のサイトで人と同じように操作し、期待する各メールの送信を各文脈のログが記録している（TPL-0035） | ワークフロー `Deploy` の stg のジョブの `make smoke-deployed ENV=stg`。prd のジョブはこのジョブを必要とする。AWS の代役でスクリプトを試す `test-smoke-deployed`。試すのは、prd の拒否、シナリオが失敗したあとのユーザーの削除、1つの集約のメールの数え方である | stg の各デプロイ、`make check` |
| ハーネスの評価の各作業は、いまのリポジトリでは不合格になり、その解答では `make check` を含むすべての基準に合格する（TPL-0020） | エージェントなしで動かす採点（`test-evals`） | `make check-all` |

<!-- init:remove:begin -->
見本では、イベントの決まりが名指す発行側の詰め替え・ストア・テストは Reservation のものであり、受け取る側は Notification である。Notification は、受信箱の一意インデックス `notifications_fact_id_key` のもとで、各事実のメールを1回だけ送る。Facility も同じように `RoomRetired` を発行し、Reservation がそれを受け取る。Reservation は、受信箱の主キー `inbox_pkey` のもとで、廃止された部屋の予約を1回だけ取り消す。
`make smoke` は予約を作って変更し、取り消す。そして、変更ごとに1通ずつ、3通の異なるメールを Mailpit で待つ。`make e2e` のシナリオでは、人が部屋を登録して予約し、それを変更して取り消し、同じ3通のメールを受け取る。最後に、その部屋を廃止する。ほかの人が予約した部屋をスタッフが廃止し、その予約がメールとともに取り消されるシナリオもある。stg の各デプロイのあとには、それらのシナリオの最初のものが stg のサイトで同じように操作する。スモークテストは、3通のメールそれぞれの行を Notification のログで待つ。
見本だけの決まりが次のとおりある。

| 決まり | 守らせるもの | 失敗する場面 |
|---|---|---|
| 1つの部屋の確定した予約どうしは重ならない（TPL-0009） | 排他制約 `reservations_no_overlap`。Reservation の結合テストが、同時の予約で試す | 実行時・`make check-all` |
| Reservation が Facility に尋ねるのは、部屋を必要とするリクエストにつき1回、トランザクションの関数の前である。そのため、競合のあとで関数をやり直しても、もう一度は尋ねない（TPL-0032、TPL-0033） | ユースケースのテスト。ポート `RoomDirectory` の偽物に尋ねた回数を数える | `make check` |
| Facility が答えなくても、Reservation には 503 と facility-unavailable で応答する時間が残る。呼び出しのタイムアウトは、サーバーがリクエストに与える時間 `httpserver.WriteTimeout` の半分以下である（TPL-0033） | それより長いタイムアウトを拒む `facility.NewDirectory` と、そのテスト、`module.go` のテスト。503 には、予約と変更の API のテスト | `make check` |

<!-- init:remove:end -->
次の決まりを守らせるチェックはまだないので、レビューで守る。

- 文脈の業務領域の種類とその README（TPL-0003）
- 各主キーの型が `uuid` であること（TPL-0012）
- 受け取る側がそれぞれ、受け取るものを AsyncAPI 文書で宣言すること（TPL-0013）
- 上の表のイベントの決まりが挙げるテストを、発行側と受け取る側の文脈がそれぞれ持つこと。文脈にこのテストがなくても、落ちるチェックはない（TPL-0013）
- フロントエンドの機能が、自分の文脈の API だけを呼ぶこと（TPL-0003）
- 画面が、problem の title や detail を解析しないこと（TPL-0008）
- 公開の入口を作るモジュールが `infra/modules/web` だけであること（TPL-0014）
- `.trivyignore.yaml` の項目を人が承認していること（TPL-0024）
- `equivalent-mutants.allow` の行が示す証明を、人が認めていること（TPL-0023）

<!-- i18n-source: ARCHITECTURE.md sha256:d13a446914bc324ab2cc95fadf57d8e895b03d6a54c73b029a3ce54aa01f22b6 -->
