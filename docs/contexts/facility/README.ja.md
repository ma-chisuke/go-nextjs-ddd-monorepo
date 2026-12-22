# Facility

Facility は、人が予約できる部屋を受け持つ。部屋の名前・定員・利用時間・タイムゾーンと、使わなくなった部屋の廃止である。
ある時刻に部屋が空いているかや、誰が予約したかは受け持たない。それは Reservation が受け持つ。
以下の言葉は[用語集](glossary.ja.md)の言葉である。

## 業務領域の種類

補完の業務領域である。部屋は、誰かが一度登録して多くても一度廃止し、ほかの人が読むデータであり、決まりはわずかしかない。製品をほかと分ける要素はここにない。
そこで Facility はトランザクションスクリプトで書く（TPL-0003）。`domain` パッケージを持たず、`internal/app/` のユースケースが入力を確かめて、sqlc が生成したクエリを1つのトランザクションで動く関数の中で呼ぶ（TPL-0032）。
サービスにデータベースのリーダーがあれば、部屋の一覧はリーダーで読む。そのため、登録した直後の部屋は一覧に載らないことがある。
曜日ごとに違う利用時間のように決まりが増えたら、そのときこの文脈は Reservation と同じようなドメインモデルに移す。

## 公開する API

[`contracts/http/facility.openapi.yaml`](../../../contracts/http/facility.openapi.yaml) である。ほかの文脈は、部屋をこの API からだけ読み、データベースからは読まない。

| 操作 | すること | この操作に固有の problem |
|---|---|---|
| `POST /rooms`（`registerRoom`） | 部屋を登録し、201 と、`Location` に入れたその URL で答える。登録できるのはスタッフだけである | [forbidden](../../problems/forbidden.ja.md)、[room-name-taken](../../problems/room-name-taken.ja.md)、[invalid-opening-hours](../../problems/invalid-opening-hours.ja.md)、[unknown-time-zone](../../problems/unknown-time-zone.ja.md) |
| `GET /rooms`（`listRooms`） | 使われている部屋を名前の順に、1ページずつ一覧する。廃止された部屋はどのページにも載らない | [invalid-cursor](../../problems/invalid-cursor.ja.md) |
| `GET /rooms/{roomId}`（`getRoom`） | 1つの部屋を返す。廃止された部屋も返し、廃止した時刻を `retiredAt` に入れる | [room-not-found](../../problems/room-not-found.ja.md) |
| `POST /rooms/{roomId}/retirement`（`retireRoom`） | 部屋を廃止し、200 とその部屋で答える。廃止できるのはスタッフだけである | [forbidden](../../problems/forbidden.ja.md)、[room-not-found](../../problems/room-not-found.ja.md)、[room-retired](../../problems/room-retired.ja.md)、[too-many-conflicts](../../problems/too-many-conflicts.ja.md) |

どの操作も、すべての API に共通する problem で答えることもある。有効なトークンのないリクエストには [unauthenticated](../../problems/unauthenticated.ja.md) で答える。ほかは [malformed-request](../../problems/malformed-request.ja.md)・[validation-error](../../problems/validation-error.ja.md)・[unsupported-media-type](../../problems/unsupported-media-type.ja.md)・[not-found](../../problems/not-found.ja.md)・[method-not-allowed](../../problems/method-not-allowed.ja.md)・[internal-error](../../problems/internal-error.ja.md) である。
この API に届くのはプライベートなネットワークからだけであり（TPL-0014）、どの操作も、誰が呼ぶかを示すトークンを必要とする（TPL-0030）。API は、文書の `x-callers` が名指す呼び出し元を信頼する。呼び出し元は、人の代わりに呼ぶ web と、部屋を問い合わせるプロセスとしての Reservation である（TPL-0033）。API は、それぞれの公開鍵を `API_TOKEN_PUBLIC_KEY_1_<ISSUER>` に持ち、鍵を入れ替える間はもう1つを `API_TOKEN_PUBLIC_KEY_2_<ISSUER>` に持つ。ほかの発行者のトークンを含め、ほかのリクエストには 401 で答える。
各操作は、トークンが示す操作者をユースケースに渡す。操作者は、役割を持つ人か、Reservation のプロセスである。

## イベント

Facility は、部屋を廃止したときにイベント `facility.RoomRetired.v1` を1つ発行する。購読するイベントはない。
その契約は [`contracts/events/facility.asyncapi.yaml`](../../../contracts/events/facility.asyncapi.yaml) であり、データの JSON Schema は [`contracts/events/facility/RoomRetired.v1.json`](../../../contracts/events/facility/RoomRetired.v1.json) である。データは部屋の ID と廃止した時刻だけで、個人データを含まない。
イベントの subject は部屋であり、sequence は廃止した後の部屋のバージョンである。`rooms` の列 `version` は、部屋を登録したときに 1 で、変更のたびに 1 増える。

Facility にはドメイン層がない。そこで、ユースケースが事実 `RoomRetired` を名指しし、`internal/adapter/event/` の詰め替えがそれを封筒に変える（TPL-0031）。
`internal/adapter/postgres/` のストアは、廃止と同じトランザクションで、イベントを Facility の送信箱であるテーブル `outbox` に書く。その後で、中継 `facility relay` がイベントをイベントバスに発行する（TPL-0013）。
部屋を廃止するのは一度だけなので、1つの部屋にこのイベントは1つしかない。拒まれた廃止は、イベントを発行しない。
このイベントは Reservation が受け取る。Reservation は、まだ終わっていない、その部屋の予約を取り消し、それ以降はその部屋の予約を拒む（[Reservation](../reservation/README.ja.md#イベント)）。

- 中継は、専用のプロセス `facility relay` として動く。これは Facility のコマンドに引数 `relay` を付けたもので、API のイメージから動く。形は Reservation の中継と同じである（TPL-0014）。`platform/awsevents` を通して `EVENT_BUS_NAME` が名指す EventBridge のバスに発行し、そのバスがなければ起動しない。組み立てるのは `module.go` の `NewRelay` である。
- 配送は少なくとも1回なので、受け取る側は、扱った各イベントの `factid` を記録する（TPL-0013）。
- 中継は、発行したイベントを、保持期間（既定で7日）の後に送信箱から消す。

## 決まり

- 部屋を登録するのも廃止するのも、スタッフ（役割 `staff` を持つ人）だけである。ユースケースはほかの何よりも先に役割を確かめ、API は、役割を持たない人と文脈のプロセスに forbidden（403）で答える。部屋を読むことは、どの人にも、文脈のプロセスにもできる。
- 部屋には、ほかのどの部屋とも違う名前がある。廃止された部屋も名前を持ち続けるので、廃止された部屋の名前を新しい部屋に付けることはできない。
- 部屋を廃止するのは一度だけで、廃止は取り消せない。2度目の廃止は room-retired（409）で拒まれ、部屋は最初に廃止した時刻を持ち続ける。廃止された部屋は部屋の一覧に載らない。それでも過去の予約がその部屋を指すので、部屋のページはその部屋を見せる。
- 定員は 1 から 1000 までの整数である。
- 開く時刻は閉まる時刻より早い。そのため、日付をまたいで開いている部屋はない。
- タイムゾーンは IANA のタイムゾーンであり、開く時刻と閉まる時刻はこのタイムゾーンで読む。

名前・定員・利用時間の決まりは、データベースも `rooms` の制約として持つ。名前の一意制約は廃止された部屋の名前も含むので、廃止のために変えた制約やインデックスはない。部屋を廃止する文は使われている部屋だけを変える。そのため、同じ時に2つの廃止が来ると、2つ目は部屋がすでに廃止されているのを見る。タイムゾーンを確かめるのはユースケースだけである。

## ほかの文脈から必要とするもの

ない。

## 画面

フロントエンドは、機能 `frontend/src/features/facility/` で部屋を見せる。この機能は、Next.js のサーバーからだけこの API を呼ぶ（TPL-0014）。

| ページ | 見せるもの | 操作 |
|---|---|---|
| `/` | 部屋の一覧。名前の順に並び、それぞれが自分のページへのリンクを持つ。スタッフには、部屋を登録するページへのリンクも見せる | `listRooms`。最大100件の1ページ |
| `/rooms/new` | スタッフには、部屋を登録するフォーム。ほかの人には、部屋の登録に役割 staff が要ることを見せる。タイムゾーンは、Next.js のサーバーが知っているものから選ぶ | `registerRoom` |
| `/rooms/{roomId}` | 部屋の名前・定員・利用時間・タイムゾーン。廃止された部屋では、廃止された日時も見せる。その下に Reservation の予約があり、スタッフにはさらにその下に、部屋を廃止するリンクを見せる | `getRoom`、`retireRoom` |

- 画面は、サインインした人の役割をセッションから読み（`currentPerson()`）、決まりを `registration.ts` と `retirement.ts` から読む。それでも決めるのは API である。API が forbidden で拒んだときは、フォームがない理由をページが説明するときと同じ言葉を表示する。セッションが切れた後に送ったフォームは、まずサインインに進む。
- フォームは、room-name-taken を名前についてのメッセージとして表示する。invalid-opening-hours は閉まる時刻の項目に、unknown-time-zone はタイムゾーンの項目に表示する（`registration.ts`）。ほかの problem は、title と detail をそのまま表示する。
- 存在しない部屋では、`frontend/src/app/rooms/[roomId]/not-found.tsx` のページを表示する。
- スタッフは、2つの段階で部屋を廃止する。どちらの段階もスクリプトを使わない。リンク「Retire this room」が `?retire=1` でページを開き直す。そこには、廃止によって何が起きるかの説明と、廃止を送るボタンと、部屋を残すリンクがある。ほかの人にはリンクがなく、`?retire=1` を開くと、部屋の廃止に役割 staff が要ることを読む。廃止の後は、部屋のページに進む。
- 廃止された部屋は `/` の一覧から消える。そのページは、部屋のタイムゾーンで廃止された日時を示し、選んだ日付の予約をそれまでどおり見せる。Reservation の画面は、その部屋を予約するフォームを出さない。
- ページを読んだ後にほかの人が廃止した部屋を廃止すると、room-retired が返る。ページはそれを専用の文言で表示し、部屋の今の状態を見せる（`retirement.ts`）。

<!-- i18n-source: README.md sha256:7d9995efcaa0a8ca47af26007d58f7995943267751bb490ea28ec40cfb70c1f0 -->
