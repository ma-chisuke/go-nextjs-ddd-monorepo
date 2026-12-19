# Facility

Facility は、人が予約できる部屋を受け持つ。部屋の名前・定員・利用時間・タイムゾーンである。
ある時刻に部屋が空いているかや、誰が予約したかは受け持たない。それは Reservation が受け持つ。
以下の言葉は[用語集](glossary.ja.md)の言葉である。

## 業務領域の種類

補完の業務領域である。部屋は、誰かが一度登録してほかの人が読むデータであり、決まりは2つしかない。製品をほかと分ける要素はここにない。
そこで Facility はトランザクションスクリプトで書く（TPL-0003）。`domain` パッケージを持たず、`internal/app/` のユースケースが入力を確かめて、sqlc が生成したクエリを1つのトランザクションで動く関数の中で呼ぶ（TPL-0032）。
サービスにデータベースのリーダーがあれば、部屋の一覧はリーダーで読む。そのため、登録した直後の部屋は一覧に載らないことがある。
曜日ごとに違う利用時間のように決まりが増えたら、そのときこの文脈は Reservation と同じようなドメインモデルに移す。

## 公開する API

[`contracts/http/facility.openapi.yaml`](../../../contracts/http/facility.openapi.yaml) である。ほかの文脈は、部屋をこの API からだけ読み、データベースからは読まない。

| 操作 | すること | この操作に固有の problem |
|---|---|---|
| `POST /rooms`（`registerRoom`） | 部屋を登録し、201 と、`Location` に入れたその URL で答える。登録できるのはスタッフだけである | [forbidden](../../problems/forbidden.ja.md)、[room-name-taken](../../problems/room-name-taken.ja.md)、[invalid-opening-hours](../../problems/invalid-opening-hours.ja.md)、[unknown-time-zone](../../problems/unknown-time-zone.ja.md) |
| `GET /rooms`（`listRooms`） | 部屋を名前の順に、1ページずつ一覧する | [invalid-cursor](../../problems/invalid-cursor.ja.md) |
| `GET /rooms/{roomId}`（`getRoom`） | 1つの部屋を返す | [room-not-found](../../problems/room-not-found.ja.md) |

どの操作も、すべての API に共通する problem で答えることもある。有効なトークンのないリクエストには [unauthenticated](../../problems/unauthenticated.ja.md) で答える。ほかは [malformed-request](../../problems/malformed-request.ja.md)・[validation-error](../../problems/validation-error.ja.md)・[unsupported-media-type](../../problems/unsupported-media-type.ja.md)・[not-found](../../problems/not-found.ja.md)・[method-not-allowed](../../problems/method-not-allowed.ja.md)・[internal-error](../../problems/internal-error.ja.md) である。
この API に届くのはプライベートなネットワークからだけであり（TPL-0014）、どの操作も、誰が呼ぶかを示すトークンを必要とする（TPL-0030）。API は、文書の `x-callers` が名指す呼び出し元を信頼する。呼び出し元は、人の代わりに呼ぶ web と、部屋を問い合わせるプロセスとしての Reservation である（TPL-0033）。API は、それぞれの公開鍵を `API_TOKEN_PUBLIC_KEY_1_<ISSUER>` に持ち、鍵を入れ替える間はもう1つを `API_TOKEN_PUBLIC_KEY_2_<ISSUER>` に持つ。ほかの発行者のトークンを含め、ほかのリクエストには 401 で答える。
各操作は、トークンが示す操作者をユースケースに渡す。操作者は、役割を持つ人か、Reservation のプロセスである。

## イベント

Facility はイベントを発行せず、購読もしない。

## 決まり

- 部屋を登録するのは、スタッフ（役割 `staff` を持つ人）だけである。ユースケースはほかの何よりも先に役割を確かめ、API は、役割を持たない人と文脈のプロセスに forbidden（403）で答える。部屋を読むことは、どの人にも、文脈のプロセスにもできる。
- 部屋には、ほかのどの部屋とも違う名前がある。
- 定員は 1 から 1000 までの整数である。
- 開く時刻は閉まる時刻より早い。そのため、日付をまたいで開いている部屋はない。
- タイムゾーンは IANA のタイムゾーンであり、開く時刻と閉まる時刻はこのタイムゾーンで読む。

最初の3つの決まりは、データベースも `rooms` の制約として持つ。タイムゾーンを確かめるのはユースケースだけである。

## ほかの文脈から必要とするもの

ない。

## 画面

フロントエンドは、機能 `frontend/src/features/facility/` で部屋を見せる。この機能は、Next.js のサーバーからだけこの API を呼ぶ（TPL-0014）。

| ページ | 見せるもの | 操作 |
|---|---|---|
| `/` | 部屋の一覧。名前の順に並び、それぞれが自分のページへのリンクを持つ。スタッフには、部屋を登録するページへのリンクも見せる | `listRooms`。最大100件の1ページ |
| `/rooms/new` | スタッフには、部屋を登録するフォーム。ほかの人には、部屋の登録に役割 staff が要ることを見せる。タイムゾーンは、Next.js のサーバーが知っているものから選ぶ | `registerRoom` |
| `/rooms/{roomId}` | 部屋の名前・定員・利用時間・タイムゾーン。その下に Reservation の予約がある | `getRoom` |

- 画面は、サインインした人の役割をセッションから読み（`currentPerson()`）、決まりを `registration.ts` から読む。それでも決めるのは API である。API が forbidden で拒んだときは、フォームがない理由をページが説明するときと同じ言葉を表示する。
- フォームは、room-name-taken を名前についてのメッセージとして表示する。invalid-opening-hours は閉まる時刻の項目に、unknown-time-zone はタイムゾーンの項目に表示する（`registration.ts`）。ほかの problem は、title と detail をそのまま表示する。
- 存在しない部屋では、`frontend/src/app/rooms/[roomId]/not-found.tsx` のページを表示する。

<!-- i18n-source: README.md sha256:a202260a8902fd4da44a557ea339604a4fbaad0fd9e009a17c401df99c8eae23 -->
