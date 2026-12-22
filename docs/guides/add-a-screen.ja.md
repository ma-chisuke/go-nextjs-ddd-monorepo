# 画面を足す

フロントエンドの画面は、1つの区切られた文脈の API が返すものを見せるか、複数の文脈を1つのページに組み合わせる。画面の上のフォームは、API が持つものを変える。
手順では、`frontend/src/` の下にある文脈 `<context>` のファイルを名指しする。各置き場所が何を持つかは [ARCHITECTURE.ja.md](../../ARCHITECTURE.ja.md#フロントエンド) にある。
小さい例は facility の機能（`features/facility/`）で、一覧・ページ・部屋を登録するフォームと、部屋の廃止からなる。部屋の廃止はスタッフだけが使え、送る前にもう一度確かめる。大きい例は reservation の機能で、冪等キーを持つフォームと、バージョンを送るフォームがある。
ここで手本に挙げるものは、テンプレートの見本の文脈である Facility・Reservation・Notification にある。`make init` が見本を取り除いたリポジトリでは、見本を読める場所をルートの `README.md` が示す。

Next.js 16 は、読み手の知っている Next.js と違うことがある。ある部分を書く前に、`frontend/node_modules/next/dist/docs/app/` からそのガイドを読む。

## 手順

1. API から始める。画面が必要とする操作が文脈の API になければ、先にそれを足す（[エンドポイントを足す](add-an-endpoint.ja.md)）。
   フロントエンドは、各 API について呼ぶ操作を `operationId` で `src/lib/api/<context>.operations.yaml` の `include-operation-ids` に並べる。形は `facility.operations.yaml` と同じである（TPL-0033）。画面が呼ぶ操作は、呼ぶ前にそれぞれ一覧へ足し、`make gen` を実行する。`make gen` は、API の文書を一覧の操作だけに絞り、その型を `src/lib/api/<context>.gen.ts` に書く。一覧にない操作を呼ぶと型チェックが失敗し、フロントエンドが並べていない操作を変えても、フロントエンドは何も変わらない。
   ある文脈の最初の画面では、その文脈のクライアントを `facilityApi` と同じ形で `src/lib/api/server/clients.ts` に足し、ベース URL を読む変数を決める。その変数を、`compose.yaml` のサービス `web` と、`make/frontend.mk` のターゲット `frontend-dev` に渡す。API の文書は `x-callers` で `web` を名指す（TPL-0033）。名指していなければ同じコミットで足す。足さなければ、API はフロントエンドのトークンを 401 で拒む。

   確認：`make check` が `gen-check-api-ts` を実行する。型が古い間（`gen/stale`）、ない間（`gen/missing`）、元の一覧か文書がない間（`gen/no-document`）、これは失敗する。`lint-callers` も実行する。これは、`web` を名指さない文書の API の型を import するモジュールで失敗する（`callers/not-named`）。一覧のない API の型を import するモジュール（`callers/no-list`）と、文書にない `operationId` を挙げる一覧（`callers/unknown-operation`）でも失敗する。

2. サーバーでデータを読む。置き場所は `src/features/<context>/server/<name>.ts` である。このモジュールは `server-only` を import し、`lib/api/server/outcome.ts` の `outcome` を通して文脈のクライアントを呼び、`Result` を返す。`Result` は、答えの値か、その problem である。`outcome` は、答えない API も problem に変える。さらにリクエストを待つので、ビルドのデータが静的なページに入ることはない。ページとその `generateMetadata` の両方が呼ぶ関数は、`getRoom` と同じく React の `cache` で包み、API に1回だけ問い合わせる。

   確認：`server/` の下のモジュールが `server-only` を import していないと、`make check` が失敗する（`lint-frontend` の `no-restricted-syntax`）。API の文書が許さない呼び出し（宣言されていないパラメーターなど）でも失敗する（`lint-frontend-types` の `TS2353`）。手順1の一覧にない操作の呼び出しでも失敗する。型にその操作のパスやメソッドがないからである（`lint-frontend-types` の `TS2345`）。

3. 純粋なロジックを `src/features/<context>/<name>.ts` に書く。フォームが持つものとサーバー関数によるその読み方、API の文書が与える型（`components["schemas"]`）でのリクエスト、problem の種類ごとに画面が言うことである。
   - フォームの各値は `lib/input.ts` で絞り込む。タイムゾーンの中の日付と時刻の変換には `lib/zoned-time.ts` を使う。
   - problem は `problemKind` で見分ける。これは `docs/problems/` にある problem のページの名前である。人が対処できる種類には、関係する項目に専用の文言を出す。それ以外の problem の不正な部分は、`problemFieldErrors` で項目に対応づける。title や detail は解析しない（TPL-0008）。通知の文言は `lib/input.ts` の `problemNotice(problem, words)` を通す。これは problem のトレースの ID を保つ（TPL-0035）。
   - Next.js のものは何も import せず、ほかのモジュールは拡張子 `.ts` 付きの相対パスで import する。Node のテストランナーが、ファイルをそのまま実行するからである。

   隣の `<name>.test.ts` で、`node:test` と `node:assert/strict` を使ってテストする。例は `registration.test.ts` である。

   確認：`make check` がテストを実行し（`test-frontend`）、どこからも使われていない export で失敗する（`lint-frontend-unused`）。

4. サーバー関数を、`"use server"` のもとの `src/features/<context>/actions.ts` に書く。サーバー関数は、フォームが表示している状態と送信の `FormData` を受け取り、次の状態を返す。
   - ほかの何よりも先に、`lib/session/server/session.ts` の `await currentPerson()` でセッションを読む。サインインしていない人は、これがサインインへ送る。
   - 手順3のロジックでフォームを読み、合わない項目があれば、その項目へのメッセージを持つ状態を返す。
   - 手順2のサーバーのモジュールを呼び、API が拒んだら、その problem の状態を返す。
   - 成功したら、`redirect` で次のページへ移るか、`next/cache` の `refresh` でページを読み直す。
   - ページが古いことを示す失敗でも、`refresh` でページを読み直し、メッセージを持つ状態を返す。ほかの変更より前に読んだページから送った変更などである。フォームがその状態を持ち続けるのは、ページが同じ場所にそのフォームを描く間である。そのため、変更によって使えなくなったフォームは、項目の代わりにメッセージを表示する。廃止された部屋を予約するフォームがそうしている（`features/reservation/components/booking-form.tsx`）。

   サーバー関数には誰でも POST できる。そのため、フォームのどの値も信用せず、想定内の失敗では例外を投げずに状態を返す。プロキシ（`src/proxy.ts`）は、セッションのないページのリクエストを早めにサインインへ送るが、POST はすべて通す。そのため、POST に対してセッションを確かめるのは、サーバー関数だけである。置き場所が `server/` の外なのは、クライアントコンポーネントであるフォームがこれを import するからである。

5. コンポーネントを `src/features/<context>/components/` に書く。
   - サーバーコンポーネントは、`await currentPerson()` のあとで手順2を通してデータを読み、problem を `lib/components/` の `ProblemNotice` で表示する。`ProblemNotice` は、problem のトレースの ID を示す。人が助けを求めるときに伝える ID である（TPL-0035）。
   - フォームはクライアントコンポーネント（`"use client"`）である。サーバー関数を `useActionState` で呼び、各項目を `Field` で描き、フォーム全体へのメッセージを `ProblemNotice` で表示し、送信が失敗したら `useFocusOnProblem` でフォーカスを移す。`noValidate` を付ける。すべての項目をサーバー関数が確かめるからである。
   - 役割が要る部分は、その役割を持つ人にだけ見せる。見せるかどうかは、`currentPerson()` の役割から手順3の純粋な関数が決める。`features/facility/retirement.ts` の `mayRetireRooms` がその例である。それでも最後に決めるのは API である。API が forbidden で拒んだときは、その部分がない理由を説明する画面の言葉を表示する（TPL-0030）。
   - 取り消せない操作は、送る前にもう一度確かめる。これにスクリプトは要らない。リンクがパラメーター付きでページを開き直し（`?retire=1` など）、ページはそのアドレスでだけ、操作を送るフォームを描く（`features/facility/components/room-retirement.tsx`）。そのため、2つ目の段階は JavaScript なしでも動く。
   - 隠し項目は、サーバー関数が必要とし、人が入力しないものを運ぶ。部屋の ID、予約のバージョン、冪等キーなどである。新しい冪等キーのようにリクエストごとに違うべき値は、`connection()` のあとでサーバーコンポーネントが作る。ビルドの時点では作らない。

   確認：クライアントコンポーネントが `server/` の下のモジュールを import すると、`make check` が失敗する（`lint-frontend` の `no-restricted-syntax`）。

6. ページを `src/app/<route>/page.tsx` に組み立てる。ページは、静的な部分をすぐに描き、リクエストのたびにデータを読む部分を、それぞれフォールバック付きの `<Suspense>` で包む。
   2つの文脈を見せるページは、それぞれを自分の機能を通して読み、一方が渡すものを `src/app/_compose/` の関数を通してもう一方に渡す。例として、`reservationRoom` は Facility の部屋を Reservation の `Room` に変える。
   存在しない ID には `notFound()` を呼び、ページの隣に `not-found.tsx` を書く。ページへのリンクには `Link` を使う。
   ページのコードが自分で API を呼ぶとき（`generateMetadata` や `<Suspense>` の中の部分など）は、手順5のコンポーネントと同じく、最初に `await currentPerson()` を呼ぶ。セッションはリクエストのデータなので、これも `<Suspense>` の中で読む。

   確認：機能がほかの機能を import すると、`make check` が失敗する（`lint-frontend` の `boundaries/dependencies`）。存在しないルートへのリンクでも失敗する（`lint-frontend-types`）。ページがリクエストのデータやキャッシュしないデータを `<Suspense>` の外で読むと、イメージのビルドが失敗する。`make check` はこのビルドを行わず、`make up` と `make e2e` が行う。

7. 新しいページか新しいフォームには、`frontend/e2e/` にシナリオを足す。人がすることを、最初の画面から変更が引き起こすことまで、`e2e/support.ts` の補助関数を使って書く。各シナリオは、最初に `signIn` で自分だけの人としてサインインし、部屋や主催者のように自分のデータを `unique` で作るので、シナリオは並んで動く。項目は `field` で探す。`field` は見えている項目を選ぶ。Next.js は、人が直前にいたページを、隠したまま文書に残しているからである。
   すでにあるページの表示を変えるだけなら、そのためのシナリオは要らない。ロジックの単体テスト（手順 3）が、それを確かめる。変更が触れるところをシナリオが読んでいるときは、そのシナリオの期待を直す。
   デプロイでも確かめるべきシナリオには、`@deployed` を付ける。すると、スモークテストが、stg の各デプロイのあと prd の前に、そのシナリオを stg のサイトで実行する（[AWS にデプロイする](deploy.ja.md#スモークテスト)）。そうしたシナリオは、`signIn` でサインインする。stg では、`signIn` はすべての役割を持つユーザーとしてマネージドログインでサインインする。メールは `expectMail` で待ち、送る文脈と、ログの行が示す集約の ID を渡す。変えるものはすべて自分で作り（専用の部屋など）、手元のシステムに頼らない（止めるサービスなど）。部分は `test.step` で名付け、stg での失敗がその部分を示すようにする。作ったものは stg に残る。シナリオがサイトを通して削除する場合は残らない。

   確認：変更が `page.tsx` を足したのに、シナリオを足しも変えもしていないと、`make check` が失敗する（`lint-new-pages`、`e2e/new-page`）。`make e2e` が、手元のシステム（Docker）に対してシナリオを実行する。失敗したシナリオは、トレースとスクリーンショットを `.cache/playwright/results/` に、レポートを `.cache/playwright/report/` に残す。

8. 文脈の README（`docs/contexts/<context>/README.md`）の画面の部分と、その対訳を更新する。そのあと `make i18n-stamp` を実行する。

9. 仕上げる。

   ```sh
   make fmt
   make check
   make e2e   # ブラウザーでのシナリオ（Docker）
   ```

## どのチェックも報告しないこと

- 何をするかを決めるために、problem の title や detail を読む画面。
- フォームの値を絞り込む前に使うサーバー関数。
- 最初に `currentPerson()` を呼ばないサーバー関数や、API を呼ぶページとコンポーネント。プロキシがサインインへ送るのはページのリクエストであり、POST は送らない。`lib/session/actions.ts` の `signOut` は、セッションを要らない唯一のサーバー関数である。
- 操作が冪等キーを受け取るのにフォームの冪等キーを送らないフォームや、操作が `If-Match` を受け取るのにページが表示したバージョンを送らないフォーム。どちらも、`features/reservation/booking.ts` と `changes.ts` の先頭のコメントが説明している。
- 文脈の README が名指ししていない画面。
- すでにあるページに足した、シナリオのない新しいフォーム。`lint-new-pages` が見るのは、新しいページだけである。

## 既知の制限

<!-- init:remove:begin -->
次の2つは、見本の画面の制限である。

- 部屋を登録するフォームのタイムゾーンの一覧は、サーバーの `Intl` から来る。これは、Facility が確かめに使う Go のタイムゾーンのデータと違うことがある。Next.js のサーバーが知らないタイムゾーンの部屋では、予約を表示しない。
- 始まった予約を変更すると、過去の時間帯と同じ種類の `period-in-past` が返る。そのため画面は、2つの原因を1つのメッセージで伝える。

ほかの制限は、どの画面にも当てはまる。

<!-- init:remove:end -->
- 本番のビルドでは、リクエストのたびにデータを読むページで JavaScript なしの送信が失敗すると、答えはページのうちストリーミングされる部分だけになる。JavaScript があるとき、および送信が成功したときは、ページ全体が返る。これは Next.js 16.4.6 で見つかったもので、Next.js にはまだ報告していない。
- 存在しないものを探すページは、ステータス 200 と `not-found.tsx` の画面で答える。探す処理が `<Suspense>` の中で動き、そのときにはステータスがもう送られているからである。
- `outcome` は答えの本文を残し、`Retry-After` のようなヘッダーを捨てる。そのため画面は、どれだけ待てばよいかを言えない。
- 単体テストは、純粋なロジックのモジュールを対象とする。コンポーネントとサーバー関数は、`make e2e` がブラウザーでテストするだけである。
- テンプレートには、デザインシステムがない。CSS は素の CSS（`app/globals.css`）で、コンポーネントライブラリは使わない。デザインシステムは、テンプレートをコピーしたチームが選ぶ。

<!-- i18n-source: add-a-screen.md sha256:cb94c93d476c581a07738925c17da95d4b139f269561238fbac0a08d1129432b -->
