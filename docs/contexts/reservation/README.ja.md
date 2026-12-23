# Reservation

Reservation は、部屋の予約を受け持つ。ある時間帯に部屋を予約し、予約を変更し、予約を取り消す。1つの部屋の確定した予約どうしが重ならないようにする。
部屋そのものは受け持たない。部屋が要るたびに Facility へ問い合わせ、写しは持たない。例外は部屋が廃止されたことの記録であり、Facility のイベントから知る。この記録が、その部屋の予約を取り消すきっかけになる。予約を主催者に知らせるのは Notification の役目であり、Notification は Reservation のイベントから予約のことを知る。まもなく始まる予約のリマインダーを主催者に送るのも、Notification の役目である。
以下の言葉は[用語集](glossary.ja.md)の言葉である。

## 業務領域の種類

中核の業務領域である。予約の決まりこそが製品をほかと分ける要素であり、それらの決まりは互いに依存する。部屋のタイムゾーンによって時間帯がどの日に属するかが決まり、その日によって利用時間が決まる。重なりは、同時に届いた2つのリクエストの間でも起こりうる。
そこで Reservation は、ポートとアダプターを備えたドメインモデルで書く（TPL-0003、TPL-0004）。
`internal/domain/` の集約 `Reservation` は、I/O をせずに決まりを適用し、現在時刻と新しい ID を引数で受け取る。`internal/app/` のユースケースは、集約が必要とするものをポートを通して読み込む。各ユースケースは、自分を実行する者であるドメインの `Actor` を入力で受け取る（TPL-0030）。操作はリクエストの呼び出し元からそれを作る。誰が部屋を予約でき、誰が予約を変えられるかの決まりが、操作者を見る（下記）。各ユースケースは、1つのトランザクションで実行する関数の中で読み、決め、保存する。別のトランザクションとの競合のあとは、関数をやり直す（TPL-0032）。

## 公開する API

[`contracts/http/reservation.openapi.yaml`](../../../contracts/http/reservation.openapi.yaml) である。

| 操作 | すること | この操作に固有の problem |
|---|---|---|
| `POST /reservations`（`bookRoom`） | 呼び出した人の名前で部屋を予約し、201 で予約を返す。`Location` にはその URL が、`ETag` にはそのバージョンが入る。`Idempotency-Key` が要る。同じキーと同じ本文で繰り返したリクエストは、最初のリクエストが作った予約を受け取る | 予約の決まり（下記）、[unknown-room](../../problems/unknown-room.ja.md)、[room-retired](../../problems/room-retired.ja.md)、[room-already-booked](../../problems/room-already-booked.ja.md)、[idempotency-key-reused](../../problems/idempotency-key-reused.ja.md)、[facility-unavailable](../../problems/facility-unavailable.ja.md) |
| `GET /reservations`（`listReservations`） | 確定した予約と取り消された予約を、始まりの順に1ページずつ一覧する。1つの部屋か、ある期間で絞り込める | [invalid-cursor](../../problems/invalid-cursor.ja.md) |
| `GET /reservations/{reservationId}`（`getReservation`） | 1つの予約を、`ETag` に入れたそのバージョンとともに返す | [reservation-not-found](../../problems/reservation-not-found.ja.md) |
| `PATCH /reservations/{reservationId}`（`rescheduleReservation`） | 確定した予約の時間帯か参加人数を変える。変えられるのは予約の主催者だけである。クライアントが読んだバージョンを `If-Match` に入れる必要がある | 予約の決まり、[not-the-organizer](../../problems/not-the-organizer.ja.md)、[reservation-cancelled](../../problems/reservation-cancelled.ja.md)、[reservation-not-found](../../problems/reservation-not-found.ja.md)、[unknown-room](../../problems/unknown-room.ja.md)、[room-retired](../../problems/room-retired.ja.md)、[room-already-booked](../../problems/room-already-booked.ja.md)、[facility-unavailable](../../problems/facility-unavailable.ja.md)、[precondition-required](../../problems/precondition-required.ja.md)、[precondition-failed](../../problems/precondition-failed.ja.md) |
| `POST /reservations/{reservationId}/cancellation`（`cancelReservation`） | 確定した予約を取り消す。取り消せるのは、予約の主催者とスタッフである。`If-Match` が要る | [not-the-organizer](../../problems/not-the-organizer.ja.md)、[cancellation-too-late](../../problems/cancellation-too-late.ja.md)、[reservation-cancelled](../../problems/reservation-cancelled.ja.md)、[reservation-not-found](../../problems/reservation-not-found.ja.md)、[precondition-required](../../problems/precondition-required.ja.md)、[precondition-failed](../../problems/precondition-failed.ja.md) |

予約の決まりのうち時間帯の決まりに反すると、[period-out-of-order](../../problems/period-out-of-order.ja.md)・[period-misaligned](../../problems/period-misaligned.ja.md)・[period-too-long](../../problems/period-too-long.ja.md)・[period-in-past](../../problems/period-in-past.ja.md) のどれかで答える。参加人数と部屋の決まりに反すると、[no-attendees](../../problems/no-attendees.ja.md)・[over-capacity](../../problems/over-capacity.ja.md)・[outside-opening-hours](../../problems/outside-opening-hours.ja.md) のどれかで答える。
どの操作も、すべての API に共通する problem で答えることもある。有効なトークンのないリクエストには [unauthenticated](../../problems/unauthenticated.ja.md) で答える。ほかは [malformed-request](../../problems/malformed-request.ja.md)・[validation-error](../../problems/validation-error.ja.md)・[unsupported-media-type](../../problems/unsupported-media-type.ja.md)・[not-found](../../problems/not-found.ja.md)・[method-not-allowed](../../problems/method-not-allowed.ja.md)・[internal-error](../../problems/internal-error.ja.md) である。
予約を変える操作は、共通の problem [too-many-conflicts](../../problems/too-many-conflicts.ja.md) で答えることもある。3回の試行のどれでも、同じデータへの別の変更が割り込んだときである。
`bookRoom` は、予約が保持できない ID かメールアドレスをトークンが示す人に、共通の problem [forbidden](../../problems/forbidden.ja.md) で答える。文書が文脈を名指したなら、プロセスも同じく拒む。
この API に届くのはプライベートなネットワークからだけであり（TPL-0014）、どの操作も、誰が呼ぶかを示すトークンを必要とする（TPL-0030）。API は、文書の `x-callers` が名指す呼び出し元を信頼する。呼び出し元は、人の代わりに呼ぶ web だけである（TPL-0033）。API は、web の公開鍵を `API_TOKEN_PUBLIC_KEY_1_WEB` に持ち、鍵を入れ替える間はもう1つを `API_TOKEN_PUBLIC_KEY_2_WEB` に持つ。人のトークンは、その人のメールアドレスを示す。その人が取った予約についてのメールは、このアドレスに届く。API は、文脈のトークンやアドレスのない人のトークンを含め、ほかのリクエストに 401 で答える。
各操作は、トークンが示す操作者をユースケースに渡す。操作者は、ID、メールアドレス、役割を持つ人である。メールアドレスを含む答えはない。予約は、主催者を ID だけで示す。

## イベント

Reservation は4つの統合イベントを発行する。[`contracts/events/reservation.asyncapi.yaml`](../../../contracts/events/reservation.asyncapi.yaml) がそれらを記述し、[`contracts/events/reservation/`](../../../contracts/events/reservation/) の JSON Schema がそれぞれのデータを定める。

| イベント | Reservation が発行するとき |
|---|---|
| `reservation.ReservationConfirmed.v1` | 部屋を予約したとき |
| `reservation.ReservationRescheduled.v1` | 予約を変更するたび。新しい時間帯と参加人数に、予約のほかの値を添える |
| `reservation.ReservationCancelled.v1` | 予約を取り消したとき。人が求めたからか、部屋が廃止されたからかを `reason` が示す |
| `reservation.ReservationReminderDue.v1` | 確定した予約が30分以内に始まるとき。開始時刻ごとに1回である。ジョブ `remind-organizers`（後述）がその予約を見つける |

- ドメインは、変更のたびにそのドメインイベントを返す。`ReservationConfirmed`、`ReservationRescheduled`、`ReservationReminderDue`、`ReservationCancelled` のどれかである。ユースケースは変更の関数の中から、ポート `app.EventMapping` 経由でドメインイベントを詰め替えに渡す。そのとき、変更の SQL 文が返した、変更のあとの予約のバージョンも渡す。詰め替えは `internal/adapter/event/` にあり、公開された契約を知る唯一のコードである（TPL-0031）。詰め替えは、ドメインイベントごとに統合イベントを0個、1個、または複数返す。統合イベントは CloudEvents の封筒である。封筒の `subject` は予約の ID である。`sequence` は渡されたバージョンである。`factid` は、その事実に新しく割り当てた ID であり、1つのドメインイベントのどの封筒も同じ値を持つ。ユースケースは封筒をイベントのストアに渡す。ストアは、変更と同じトランザクションの中でそれをテーブル `outbox` に書く（TPL-0013）。したがって、変更がコミットされればイベントも必ず保存され、コミットされなければ保存されない。拒否された変更はイベントを保存しない。同じ冪等キーで再び届いた予約のリクエストも、イベントを保存しない。
- プラットフォームの中継（`internal/platform/outbox`）は、イベントの ID の順に送信箱を読む。この順は、変更の順にほぼ一致する。中継は各イベントをブローカーに渡し、そのあとで発行済みの印を付ける。中継は予約ごとの順序を保つ。同じ予約のより前のイベント、つまり `sequence` がより低いイベントが送信箱で待っているあいだは、イベントは待つ。ほかの予約のイベントは先へ進む（TPL-0031）。そのために、送信箱は各イベントの `subject` と `sequence` を専用の列にも持つ。`module.go` の `NewRelay` が、ブローカーを受け取って中継を組み立てる。中継は同時にいくつも動かせ、各イベントは最初にそれを取った中継が発行する。
- 中継は、独立したプロセス `reservation relay` として動く。これは Reservation のコマンドに引数 `relay` を与えたもので、API と同じイメージから動く（TPL-0014）。中継は `platform/awsevents` を通して、`EVENT_BUS_NAME` が指す EventBridge のバスに発行する。そのバスがなければ、起動しない。
- 配信は少なくとも1回である。中継がイベントをブローカーに渡したあと、印を付ける前に止まると、そのイベントは同じ `id` のまま再び発行される。中継の先のバスは順序を保たないので、1つの予約のイベントが、順序を入れ替えて届くこともある。受け取る側は、処理した各イベントの `factid` を受信箱に記録する。`factid` は、1つの事実のどの封筒も持つ。順序が問題になるときは、1つの予約のイベントの `sequence` を比べる。`time` は、イベントを読む人のためのものである。
- 中継は、発行済みのイベントを、保持期間（既定では7日）が過ぎてから送信箱から消す。
- イベントを黙って捨てることはない。詰め替えに case のないドメインイベントがあれば、その変更は失敗する。文脈の中にとどまるドメインイベントには、何も発行しない case を書く。送信箱の中の読めないイベントは送信箱に残り、エラーとしてログに記録される。ブローカーが拒んだイベントも送信箱に残り、警告としてログに記録される。どちらも同じ予約のあとのイベントを止めるが、中継はほかのイベントの処理を続ける。
- 詰め替えのテストは、詰め替えが作る統合イベントをすべて、その `type` が指す JSON Schema で検証する。case のない種類のドメインイベントがあれば、このテストは失敗する。

Reservation は、ほかの文脈のイベントを1つ受け取る。同じ AsyncAPI の文書の receive の操作が、それを示す。AWS では、Reservation のユニットのルールが、そのイベントをバスから Reservation の SQS のキューへ選び出す。キューが受け取るものは、`make gen` が `infra/subscriptions/reservation.gen.json` に書く（TPL-0031）。

| イベント | Reservation がすること |
|---|---|
| `facility.RoomRetired.v1` | 部屋が廃止されたことを記録し、廃止の時刻より後に終わる、その部屋の確定した予約をそれぞれ取り消す（`RetireRoom`） |

- 受け取る側は、独立したプロセス `reservation consumer` として動く。これは Reservation のコマンドに引数 `consumer` を与えたもので、API と同じイメージから動く。このプロセスは `platform/awsevents` を通して、`EVENTS_QUEUE_URL` が指すキューを読む。部屋を廃止したリクエストのトレースは、そのまま続く（TPL-0035）。
- `internal/adapter/event/` のハンドラーは、腐敗防止層である。ハンドラーはイベントのデータを読み、読まないプロパティは無視する。そして、部屋と廃止の時刻を、Reservation のプロセスとして `RetireRoom` に渡す（TPL-0030）。ほかの種類のイベントや、データが契約に反するイベントはエラーになり、デッドレターキューに入る。
- `RetireRoom` は、`platform/postgres` の `HandleFact` の上にある `Transactions.HandleFact` を通して、1つのトランザクションで仕事をする。このトランザクションは、`factid` をテーブル `inbox` に記録し、廃止をテーブル `retired_rooms` に記録する。そのあと、`Reservation.CancelForRetiredRoom` で予約をそれぞれ取り消す。取り消しのたびに、理由 `room-retired` を持つイベント `ReservationCancelled` を送信箱に保存する。受信箱にある事実は何も変えず、イベントも保存しない。1つの事実が同じ瞬間に2回届いても、効果は1回である。取り消しの1つが失敗すれば、事実を含めてトランザクションの何も保存せず、イベントはまた届く。
- 予約は、時計ではなくイベントの時刻で選ぶ。部屋の廃止より後で、受け取る側がイベントを処理する前に終わった予約も取り消す。
- ユースケースのログ行は、`aggregate_id` に部屋を示し、イベントの封筒を添える。何を取り消しても、行はイベントにつき1行である。ハンドラーは、取り消した予約ごとに `reservation_id` を添えた行を書く。事実がすでに処理されていたときも、1行書く。
- Facility のイベントは個人データを含まないので、文書は保持期間を宣言しない。キューはメッセージを14日間保持する。`inbox` のイベントの事実と `retired_rooms` の行を消すものはない。ジョブのタイマー（後述）が消すのは、ジョブの呼び出しの事実だけである。

## ジョブ

Reservation はジョブを2つ持つ。TPL-0036 の2つの方式に1つずつである。ジョブとは、EventBridge Scheduler のスケジュールが始める定期の処理である。
Reservation のコマンドは、リスト `jobs` にジョブをそのハンドラーとともに挙げる。[`infra/live/_units/contexts/reservation.jobs.json`](../../../infra/live/_units/contexts/reservation.jobs.json) は、各ジョブにスケジュールと方式を与える。2つが同じジョブを同じ方式で挙げていなければ、lint-arch が失敗する（`arch/job-list`）。

| ジョブ | スケジュール | すること |
|---|---|---|
| `remind-organizers` | 5分ごと。Reservation のキューを通す | 30分以内に始まる確定した予約の主催者に、それぞれリマインダーを出す。開始時刻ごとに1回である（`RemindOrganizers`） |
| `summarize-usage` | 毎晩、東京の 03:00。専用のタスクとして動く | 実行の日より前の UTC の7日について、日ごとに各部屋の利用実績をテーブル `room_usage` に書く（`SummarizeUsage`） |

### `remind-organizers`：キューを通す

- スケジュールは、Reservation の SQS のキューにメッセージを置く。メッセージは種類 `reservation.job.remind-organizers` のイベントの封筒であり、呼び出しが予定された時刻を持つ（TPL-0036 の1つめの方式）。Reservation の受け取る側は、イベントを読むのと同じキューからこれを読み、`platform/job` を通して `internal/adapter/jobs/` のジョブのハンドラーに渡す。リストにないジョブはエラーになり、デッドレターキューに入る。
- ハンドラーは、Reservation のプロセスとして、呼び出しを `RemindOrganizers` に渡す（TPL-0030）。ユースケースは、`platform/postgres` の `RunJob` の上にある `Transactions.RunJob` を通して、1つのトランザクションで仕事をする。このトランザクションは、呼び出しの事実をテーブル `inbox` に記録し、ジョブのロックを取る。事実は、ジョブと予定された時刻から `platform/job` が作る。ロックは、トランザクションの勧告的ロックである。再び届いた呼び出しは何も変えない。ほかの実行がロックを持っているあいだの実行は、何もせず、エラーなしで終わる。その呼び出しは処理済みとなり、次の呼び出しが仕事をする。
- ユースケースは、確定した予約のうち、今より後で今から `ReminderNotice`（30分）以内に始まるものを早い順に選ぶ。ただし、その開始時刻のリマインダーを主催者がすでに受けた予約は除く。1回の実行でリマインダーを出すのは100件までである（`app.RemindersPerRun`）。残りは次の実行を待ち、ハンドラーは、上限で止まったことを1行で示す。ユースケースは、呼び出しが予定された時刻ではなく、時計で決める。
- リマインダーはそれぞれ予約の変更（`Reservation.Remind`）である。この変更は、主催者にリマインダーを出した開始時刻を列 `reminded_for` に保存し、イベント `ReservationReminderDue` を送信箱に保存する。リマインダーの後に変更された予約は別の時刻に始まるので、新しい開始時刻について再び時期を迎える。リマインダーの1つが失敗すれば、事実を含めてトランザクションの何も保存せず、呼び出しはまた届く。
- ユースケースのログ行は集約を示さず、イベントの封筒を示すのと同じ形で呼び出しを示す。何にリマインダーを出しても、行は呼び出しにつき1行である。ハンドラーは、主催者にリマインダーの時期が来た予約ごとに、`reservation_id` を添えた行を書く。`platform/job` は、呼び出しごとに、`job`・`scheduled_time`・実行の終わり方を添えた行を書く。
- 受け取る側は、1時間に1回動くタイマーも持つ。タイマーは、ジョブの呼び出しの事実（種類 `reservation.job.<job>`）のうち、処理してから `job.InvocationRetention`（29日）を過ぎたものを `inbox` から消す。29日の内訳は、Scheduler の再試行の1日と、キューとそのデッドレターキューでの14日と、人がメッセージを戻したあとの14日である。メッセージを戻すと、保持期間が数え直されるからである。それより後に、その呼び出しが届くことはない（`platform/job`）。イベントの事実は残す。タイマーは実行ごとに、ユースケース `DeleteInvocations` の行と、消した行の数を示す行を書く。
- 手元でも、AWS Emulator がスケジュールを5分ごとに呼び出す。[サービスを手元で動かす](../../guides/run-locally.ja.md#ジョブを動かす)のとおり、`make job CONTEXT=reservation JOB=remind-organizers` を使えば、ジョブをすぐ動かせる。

### `summarize-usage`：専用のタスクとして動く

- スケジュールは、タスク定義 `<environment>-reservation-job-summarize-usage` から、ECS のタスクをこのジョブ専用に起動する（TPL-0036 の2つめの方式）。このタスク定義は、Reservation のコマンドを `job summarize-usage` として動かす。モード `job` は、`platform/job` の `job.RunTask` を通してジョブを1回動かし、そのあとタスクは終わる。`job.RunTask` は、実行のあいだずっとジョブのロックを持つ。このロックは、セッションの勧告的ロックである（`postgres.JobLock`）。ほかの実行がロックを持つあいだの実行は、何もせずに状態 0 で終わり、次の夜の実行が仕事をする。タスクが受け取るのは `DATABASE_URL` だけであり、タスクは API を呼ばない。東京の 03:00 は、stg の稼働時間の外にある（TPL-0034）。それでも、タスクはサービスではないので、スケジュールはタスクを起動する。
- ハンドラーは、Reservation のプロセスとして、実行の始まった時刻を `SummarizeUsage` に渡す（TPL-0030）。スケジュールは、呼び出しが予定された時刻をタスクに伝えないからである。ユースケースは、`Transactions.Run` を通して、1つの文で仕事をする。この文は、実行の日より前の UTC の7日（`app.UsageDays`）の各日について、部屋ごとの利用実績をテーブル `room_usage` に書く。書くのは、その日に始まる確定した予約の数と、それらが部屋を押さえる分数と、数を書いた実行の始まった時刻である。実行の日はまだ終わっていないので、その日の行はまだない。
- 予約は、翌日に終わるときも、始まる UTC の日に丸ごと数える。Reservation は部屋のタイムゾーンを持たない。持つのは Facility であり、ジョブのタスクは、それを尋ねる API を呼ばない。そのため、東京の部屋で 09:00 より前に始まる予約は、前の日に数える。
- 2回目の実行も、失われた夜の後の実行も、同じ行を書く。文が行を変えるのは数が違うときだけであり、行は、その数を書いた実行の時刻を保つ。7日のうち、予約がすべて取り消された日は行を失う。確定した予約のない日には行がない。
- ある日の利用実績は、その日が終わった後にも変わりうる。部屋の廃止は、廃止の後に終わる予約をそれぞれ取り消し、前の日に始まった予約も取り消す。取り消すのは、受け取る側が廃止のイベントを処理するときである。イベントは、週末など稼働時間の外では、キューで待つ。また、失敗した実行や始まらなかった実行は、一晩を失う。7日は、休日を含む週末と、失敗したジョブに人が気づいて直すまでの時間を含む。それより古い日の行は、その日を最後に書いた実行の内容を保つ。
- テーブルを読むものはない。エンドポイントも画面もイベントもない。このジョブは、夜に動く長い仕事のサンプルである。チームは、ここに必要なものを作る。たとえば、スタッフ向けの部屋の利用の報告や、画面に出す部屋ごとの数字である。行を消すものもない。
- ユースケースのログ行は集約を示さない。ハンドラーは、実行がまとめた最初と最後の日と、書いた行と消した行の数を添えた行を書く。`platform/job` は、実行ごとに、`job`・`scheduled_time`・実行の終わり方を添えた行を書く。`scheduled_time` は、実行の始まった時刻である。失敗した実行は状態 1 で終わる。モジュール monitoring のルール `<environment>-job-failed` は、止まったタスクの状態の変化をアラームのトピックへ送る（[アラーム](../../guides/alarms.ja.md)）。
- 手元では、このジョブをスケジュールするものはない。[サービスを手元で動かす](../../guides/run-locally.ja.md#ジョブを動かす)のとおり、`make job CONTEXT=reservation JOB=summarize-usage` を使えば、サービス `reservation` のコンテナでジョブをすぐ動かせる。

## 決まり

- 予約は、主催者（サインインして予約をした人）が、ある参加人数のために、1つの部屋をある時間帯だけ押さえたものである。予約は確定しているか、取り消されているかのどちらかである。
- 主催者は、255文字以下のその人の ID と、予約を取った時点のその人のメールアドレスからなる。予約についてのメールは、このアドレスに届く。プロセスは予約できない。人がサインインして予約するようになる前の予約は、アドレスだけを持ち、主催者の ID を持たない。
- 予約を変更できるのは、主催者だけである。予約を取り消せるのは、主催者と、スタッフ（役割 `staff` を持つ人）である。スタッフは、ほかの人が取った予約も取り消せる。プロセスは、どちらもできない。主催者の ID のない予約は、誰も変更できず、取り消せるのはスタッフだけである。予約を読むことと一覧することは、どの呼び出し元にもできる。
- 誰が予約を変えられるかの決まりは、その予約についてのほかのどの決まりよりも先に確かめる。ユースケースは、予約を読んだらすぐ、バージョン、状態、時間帯より先にこの決まりを確かめる。したがって、予約を変えられない呼び出し元は、示したバージョンや予約の状態にかかわらず not-the-organizer を受け取る。
- 時間帯は始まりより後に終わり、15分刻みの時刻に始まって終わり、長くても4時間で、過去には始まらない。始まりを含み終わりを含まないので、ある予約が終わる時刻に次の予約を始められる。
- 参加人数は1人以上で、部屋の定員に収まる。
- 時間帯は、部屋のタイムゾーンで読んだ、ある1日の利用時間の中に収まる。
- 廃止された部屋は、時間帯と参加人数にかかわらず予約できず、その部屋の予約も変更できない。ドメインは、時間帯と参加人数を見る前に room-retired で拒む。部屋がいつ廃止されたかは Facility が伝える。Reservation がイベントを処理したあとは、`retired_rooms` の記録も伝える。この記録は、Facility が廃止の前に答えていたときにも、リクエストを拒む。すでに取り消した予約なら、そのことを先に伝える。
- Facility が部屋を廃止すると、Reservation は、廃止の時刻より後に終わる、その部屋の確定した予約をそれぞれ取り消す。始まった予約や、30分以内に始まる予約も取り消す。誰も取り消しを求めていないので、期限は当てはまらない。取り消しのイベントは理由を示し、そのあとも部屋は空かない。廃止の時刻までに終わった予約と、取り消した予約は、そのまま残る。
- 予約や変更と、その部屋の廃止とが、互いを見落とすことはない。ユースケースは、部屋の記録を読んで決める前に、部屋を押さえる（`RoomStore.Hold`）。これは、部屋のキーに対するトランザクションの共有の勧告的ロック（advisory lock）である。`RetireRoom` は、廃止を記録して予約を選ぶ前に、同じロックを排他で取る（`RoomStore.Retire`）。したがって、廃止がコミットされたあとは、廃止の時刻より後に終わる確定した予約はその部屋になく、予約や変更があとから保存することもない。1つの部屋の予約どうしは同時に部屋を押さえられ、待つのはその部屋の廃止だけである。
- 1つの部屋の確定した予約どうしは重ならない。まずユースケースが確かめ、同じ瞬間に保存しようとした2つのリクエストの間では、排他制約 `reservations_no_overlap` が決める。
- 変更した予約は、新しい予約と同じ決まりに従う。取り消した予約は、変更も、もう一度の取り消しもできない。
- 予約は、始まる30分前まで取り消せる。取り消した時点から、その時間帯の部屋は空く。
- 確定した予約の主催者は、予約が始まる前の30分以内に、その開始時刻のリマインダーを1回受ける。その後に変更された予約なら、新しい開始時刻のリマインダーを再び受ける。取り消した予約と、始まった予約には、リマインダーを出さない。
- どの変更も、読んだときの予約のバージョンを示し、それ以降に予約が変わっていれば失敗する（楽観的ロック）。
- ユースケースの中では、書き込みの時点で予約が読んだときから変わっていれば、読み取りからやり直す。実行は3回までである。クライアントが読んだバージョンは毎回比べるので、古いバージョンに対する変更は拒まれ、決してやり直されない。
- 同じ冪等キーと同じ内容で再び届いた予約のリクエストは、何も新しく予約せず、最初の予約を受け取る。内容が違えば失敗する。

数値はドメインの定数である。`internal/domain/period.go` には `PeriodStep`・`LongestPeriod`・`CancellationNotice` がある。`internal/domain/reservation.go` には `ReminderNotice` がある。`internal/domain/organizer.go` には `LongestPersonID`・`LongestEmail` がある。誰が予約を変えられるかの決まりは、`Reservation` のメソッド `MayReschedule` と `MayCancel` である。役割は、`internal/domain/actor.go` の `RoleStaff` である。

## ほかの文脈から必要とするもの

Reservation は、予約と変更のたびに、部屋の定員・利用時間・タイムゾーンと、部屋が廃止されたかどうかを必要とする。これらは Facility が持つ。

- `internal/app/` のポート `RoomDirectory` が、Reservation に必要なものを Reservation 自身の言葉で表す。
- アダプター `internal/adapter/facility/` がこのポートを実装する。`contracts/http/facility.openapi.yaml` から oapi-codegen が生成したクライアントで、`GET /rooms/{roomId}` を呼ぶ。Facility の部屋は `domain.Room` に変換する。Facility が部屋を廃止していれば、`retiredAt` の時刻も移す。そのため、Facility の型がアダプターの外に出ることはない（TPL-0005）。
- Facility の problem である room-not-found は [unknown-room](../../problems/unknown-room.ja.md) になる。Facility の失敗、使えない答え、3秒以内に答えがないことは、`Retry-After` 付きの [facility-unavailable](../../problems/facility-unavailable.ja.md) になる。
- ユースケースが尋ねるのは、1つのリクエストにつき1回、トランザクションの関数の前である。この関数は、競合のあとでやり直す（TPL-0032）。予約のリクエストが冪等キーを付けて再び来たときは、尋ねない。呼び出しのタイムアウトは、サーバーがリクエストに応答のために与える時間（`httpserver.WriteTimeout`、30秒）の半分以下である。`NewDirectory` はそれより長いタイムアウトを拒む。そのため、Facility が答えなくても、リクエストには 503 を返す時間が残る（TPL-0033）。
- Reservation が Facility を呼んでよいのは、自分の API の文書が web だけを名指すからである。別の文脈から呼ばれる文脈は、自分では文脈を呼ばない（TPL-0033、`arch/one-step`）。
- コマンドは、Facility のベース URL を `FACILITY_API_URL` から読む。アダプターが呼び出しのたびに Reservation のプロセスのトークンに署名する秘密鍵は、`API_TOKEN_SIGNING_KEY` から読む。Facility は、それを発行者 `reservation` として信頼する（TPL-0030）。トークンが拒まれたとき（401）も、facility-unavailable になる。
- アダプターのテストは、Facility の偽物を相手に動く。偽物は、アダプターが送る各リクエストと、偽物自身が返す各答えを、Facility の API の文書に照らして検証する。そのため、アダプターが追従していない変更がその文書に入ると、このテストが失敗する。

## 画面

フロントエンドは、機能 `frontend/src/features/reservation/` で部屋を予約する。この機能は、Next.js のサーバーからだけこの API を呼ぶ（TPL-0014）。機能は、部屋を自分の言葉で知る（`room.ts`）。ページが Facility から部屋を得て、`frontend/src/app/_compose/` がそれをその言葉に変える。ここで `adapter/facility` がすることと同じである。

| ページ | 見せるもの | 操作 |
|---|---|---|
| `/rooms/{roomId}` | 部屋のタイムゾーンでの、ある日付の予約。前後の日付へのリンクと、その日付に部屋を予約するフォームがある。ただし、廃止された部屋にはフォームがない。サインインした人の予約には印が付く | `listReservations`、`bookRoom` |
| `/reservations/{reservationId}` | 予約とその部屋。部屋が廃止されていれば、そう印を付ける。確定している間は、予約を変更するフォームと取り消すフォームがあり、それぞれ使える人にだけ見せる。廃止された部屋の予約は変更できない | `getReservation`、`rescheduleReservation`、`cancelReservation` |

- 人は、部屋のタイムゾーンで時間帯を読み、入力する。`period.ts` がそれを API の日時に変え、そのタイムゾーンの時計が飛ばす時刻であれば、そう伝える。
- 予約するフォームには、主催者の項目がない。サインインした人がどのメールアドレスで予約するかを示す。
- ページは、サインインした人が予約の主催者かどうかを示し、誰のメールアドレスも見せない。予約のページは、それぞれのフォームを使える人にだけ見せる（`organizer.ts`）。それでも決めるのは API であり、API が拒めば、not-the-organizer の文言を表示する。
- 予約するフォームは、フォームを描くときに Next.js のサーバーが作る `Idempotency-Key` を送る。フォームは、そのキーと、そのキーで送った予約のフィンガープリントを持ち続ける。同じ予約をもう一度送っても予約は1回だけで、同じフォームから別の予約を送ると新しいキーになる（`booking.ts`）。
- 変更するフォームと取り消すフォームは、ページが表示したバージョンを `If-Match` で送る。precondition-failed か reservation-cancelled のときは、ページがメッセージと予約の今の状態を表示する（`changes.ts`）。
- 部屋が廃止されたことを、画面はこの文脈の写しからではなく Facility から知る。ページが部屋を読み、`app/_compose/` が `room.ts` の `retired` に変える。部屋の廃止より前に読んだページから予約や変更を送ると、room-retired が返る。フォームはそれを専用の文言で表示し、ページは部屋の今の状態を見せる。
- 人が対処できる problem の種類には、それぞれ専用の文言がある。関係する項目があれば、文言はその項目に出る（`problems.ts`）。ほかの problem は、title と detail をそのまま表示する。

<!-- i18n-source: README.md sha256:441b84e5b1fa77a8fee9318b963851b215bc87a96e0b34b79bf56bb5c4c34852 -->
