# AGENTS.md（frontend）

`frontend/` で作業するコーディングエージェント向けの指示であり、ルートの [AGENTS.ja.md](../AGENTS.ja.md) に足すものである。地図は [ARCHITECTURE.ja.md](../ARCHITECTURE.ja.md) にある。

## 最初に、インストールされた Next.js の文書を読む

このアプリは、Next.js 16 の App Router、React 19、TypeScript 6 で動く（`package.json`）。Next.js 16 は読み手の知っている Next.js と違うことがあり、このアプリは Cache Components、partial prefetching、型付きのルートを使う（`next.config.ts`）。
コードを書く前に、このディレクトリの `node_modules/next/dist/docs/app/` から該当するガイドを読む。これはインストールされたバージョンの文書である。`next dev` はそう指示するブロックをこのファイルに書き込むが、`next.config.ts` がそれを止めている（`agentRules: false`）。

## コマンド

| コマンド | 使いどころ |
|---|---|
| `make gen` | `src/lib/api/<context>.operations.yaml` が並べる操作の型 `src/lib/api/<context>.gen.ts` を、`contracts/http/<context>.openapi.yaml` から生成し直す（Redocly CLI と openapi-typescript）。 |
| `make test-frontend` | 単体テスト `src/**/*.test.ts` を Node のテストランナーで実行する。 |
| `make frontend-dev` | `make up` が起動した手元のシステムの API と OpenID Connect プロバイダーの代役に対して、`next dev` を <http://127.0.0.1:3000> で動かす。 |
| `make up` | 手元のシステムを起動する。フロントエンドは <http://127.0.0.1:13000> にある。 |
| `make e2e` | 手元のシステムを起動し、`e2e/` のシナリオを Playwright で Chromium に実行させる。Docker が要る。 |

- `make check` は `next build` を実行しない。ビルドするのはイメージ（`Dockerfile`）であり、`make up`・`make e2e`・`make check-all` の中で行われる。ページがリクエストのデータやキャッシュしないデータを `<Suspense>` の外で読むと、ビルドが失敗する。
- 手順は、[画面を足す](../docs/guides/add-a-screen.ja.md)・[API を変更する](../docs/guides/api-changes.ja.md)・[サービスを手元で動かす](../docs/guides/run-locally.ja.md)にある。スキルは `add-screen` である。

## `src/` の中のコードの置き場所

| コード | 置き場所 |
|---|---|
| 機能を組み合わせるページと、その `not-found.tsx` | `app/<route>/` |
| ある文脈が渡すものを、別の文脈が必要とする形にする変換 | `app/_compose/` |
| `outcome` を通した、文脈の API の呼び出し | `features/<context>/server/*.ts`。`server-only` を import する |
| 文脈のフォームのサーバー関数 | `features/<context>/actions.ts`（`"use server"`） |
| 純粋なロジック（フォームの読み取り、problem の種類ごとの文言） | `features/<context>/*.ts`。隣に `*.test.ts` を置く |
| 文脈のコンポーネント | `features/<context>/components/` |
| API のクライアントと `outcome`、フロントエンドが呼ぶ各文脈の API の操作（`operationId` で並べる）、problem、フォームの入力、タイムゾーンの中の時刻、共有のコンポーネント。OpenTelemetry と、標準出力に1行1つの JSON で書くログ（TPL-0035）、サーバーの起動時の設定の確認 | `lib/api/server/`、`lib/api/<context>.operations.yaml`、`lib/problem.ts`、`lib/input.ts`、`lib/zoned-time.ts`、`lib/components/`。`lib/telemetry/`、`instrumentation.ts`、`lib/settings.ts`、`lib/start.ts` |
| クライアントが API の呼び出しごとに署名する人のトークン。鍵は `API_TOKEN_SIGNING_KEY` にある | `lib/api/token.ts`。`lib/api/server/clients.ts` がこれで署名する |
| OpenID Connect でのサインインとセッション。純粋なロジックは `lib/session/` に、`currentPerson` とプロバイダーの呼び出しは `lib/session/server/` に置く | `lib/session/`、`app/auth/`、`proxy.ts` |

単体テストのあるモジュールは、Next.js のものを何も import せず、ほかのモジュールを拡張子 `.ts` 付きの相対パスで import する。Node がそのまま実行するからである。

## チェックが守らせる決まり

- `boundaries/dependencies`：機能はほかの機能を import せず、`lib` は機能を import しない。それらを組み合わせるのはページである。（TPL-0003）
- `no-restricted-syntax`：`server/` の下のモジュールは `server-only` を import し、クライアントコンポーネントは `server/` の下のモジュールを import しない。API を呼ぶのは Next.js のサーバーだけである。（TPL-0014）`no-restricted-imports`：OpenTelemetry のパッケージや監視ベンダーのキットを import するのは、`lib/telemetry/` と `instrumentation.ts` だけである。`no-console` と `no-restricted-properties`：コンソールや標準出力に書くのは、`lib/telemetry/log.ts` だけである。（TPL-0035）
- `gen-check-api-ts`：`src/lib/api/*.gen.ts` は `make gen` が書く内容と同じである。手で編集しない。（TPL-0006、TPL-0007）
- `lint-frontend-types`：API の文書が許さない呼び出しや、存在しないルートへのリンクがあると `tsc` が失敗する。（TPL-0007）フロントエンドは、API について呼ぶ操作を並べる。並べる先は `src/lib/api/<context>.operations.yaml` で、項目は文書の `operationId` である。その API の型はそれらの操作だけを持つので、一覧にない操作を呼んでも `tsc` が失敗する。画面が呼ぶ前に操作を一覧へ足し、`make gen` を実行する。一覧は `lint-callers` が調べる（`callers/no-list`・`callers/unknown-operation`・`callers/duplicate`）。（TPL-0033）
- `lint-frontend-unused`：どこからも使われていないファイル・export・依存を置かない。
- `test-frontend` と、`make check-all` の `e2e`・`test-mutation-frontend`：純粋なロジックには、そのどの変更にも気づく単体テストがある。画面の振る舞いはブラウザーでテストする。（TPL-0023）
- `lint-new-pages`：`page.tsx` を足す変更は、`e2e/` のシナリオを足すか変える。（TPL-0023）

## レビューが守らせる決まり

- どのサーバー関数も、API を呼ぶどのページとコンポーネントも、ほかの何よりも先に `lib/session/server/session.ts` の `await currentPerson()` を呼ぶ。プロキシは、セッションのないページのリクエストをサインインへ送るが、POST はそのまま通す。`lib/session/actions.ts` の `signOut` は、セッションを要らない唯一のサーバー関数である。セッションを終わらせる関数だからである。（TPL-0030）
- 役割を必要とするもの（部屋を登録するフォームなど）は、その役割を持つ人にだけ画面が示す。示すかどうかは、サインインした人の役割を受け取る機能の純粋な関数で決め、その関数には単体テストを付ける。役割の名前は、機能の1つの定数にする。テンプレートの見本の機能 `features/facility/` の `registration.ts` がその例である。それでもサーバー関数は API を呼び、決めるのは API である。API が forbidden で拒んだときは、その人に許されていないことを画面が説明するときと同じ言葉で表示する。1つの対象について一部の人にだけ許されること（予約を変更するフォームと取り消すフォームなど）も、同じように示す。示すかどうかは、対象と人を受け取る純粋な関数で決める。`features/reservation/` の `organizer.ts` がその例である。そのとき API が拒むのは、文脈の problem である。（TPL-0030）
- API の呼び出しは、どれも `lib/api/server/clients.ts` のクライアントを通す。クライアントは、呼ぶ API に宛てた人の新しいトークンに署名する。プロバイダーのトークンや、人を名指すヘッダーを API に送るコードは置かない。（TPL-0030）
- 画面は、problem を `problemKind` で見分け、不正な部分を `problemFieldErrors` で項目に対応づける。title や detail を解析しない。（TPL-0008）problem は `ProblemNotice` で表示する。これは伝えるための ID を示す。画面が problem に独自の文言を付けるときは、ID を保つ `problemNotice(problem, words)` を通す。（TPL-0035）
- サーバー関数は、`FormData` の各値を `lib/input.ts` で絞り込み、想定内の失敗では例外を投げずに状態を返す。
- 操作が冪等キーを受け取るフォームはフォームの冪等キーを送り、操作が `If-Match` を受け取るフォームはページが表示したバージョンを送る。テンプレートの見本の機能 `features/reservation/` が両方を行う。その `booking.ts` と `changes.ts` の先頭のコメントを読む。
- すでにあるページに足す新しいフォームには、`e2e/` のシナリオがある。ページの表示を変えるだけなら、ロジックの単体テストがあればよく、そのためのシナリオは要らない。
- CSS は `app/globals.css` の素の CSS で書き、コンポーネントライブラリも日付のライブラリも使わない。既知の制限は、ガイド[画面を足す](../docs/guides/add-a-screen.ja.md#既知の制限)にある。

<!-- i18n-source: AGENTS.md sha256:432cea412a64c744e0225a275dd6f0b4d4f0911bc69ed8c8dac0b534812e6c84 -->
