# Translate a document

English is the source language of this repository, and every document has a Japanese translation next to it (TPL-0021).
This guide tells you how to keep the two in step.

## Rules

- `foo.md` is English. `foo.ja.md` is its Japanese translation and sits in the same directory.
- Change both files in the same commit. Change the English file first.
- The last line of a translation records which version of the English file it translates:

  ```markdown
  <!-- i18n-source: foo.md sha256:<hash of foo.md> -->
  ```

  `make i18n-stamp` writes this line for every translation. Run it after you have brought the Japanese text up to date, never before.
- `make check` fails when a document has no translation, or when the hash in a translation differs from the English file.
- Code, comments, commit messages, and the descriptions in the contracts (OpenAPI and AsyncAPI documents, and the JSON Schemas of events) are in English only.
- Files under `.claude/` and `.github/` are instructions for tools, and are in English only. The one exception is the Japanese writing norm in `.claude/skills/japanese-tech-writing/`, a third-party file kept as it is.
- The README of a Terraform module in `infra/modules/` has a translation of its prose only. terraform-docs writes the lists of inputs, outputs, and resources from the descriptions in the code, which are in English, so those lists are in the English file only.

## How to write the Japanese text

- Write in the plain style (である), not in the polite style (です・ます).
- Translate the meaning, sentence by sentence, into natural Japanese. Do not keep English word order or English idioms.
- Follow the writing rules in `.claude/skills/japanese-tech-writing/SKILL.md`.
- Keep identifiers, commands, file paths, and product names as they are.
- Put a half-width space between Japanese text and a word in Latin letters only where the surrounding text of the file already does so; do not mix the two styles in one file.

## Terms

Use these Japanese terms. The table grows when a new term appears; add the term here before you use it.

| English | Japanese |
|---|---|
| template (this repository) | テンプレート |
| project, team (who copied the template) | 利用者、チーム |
| decision record (ADR) | 記録、ADR |
| check | チェック |
| bounded context | 区切られた文脈（2回目からは「文脈」） |
| core subdomain | 中核の業務領域 |
| supporting subdomain | 補完の業務領域 |
| generic subdomain | 一般の業務領域 |
| domain model | ドメインモデル |
| transaction script | トランザクションスクリプト |
| ports and adapters | ポートとアダプター |
| aggregate | 集約 |
| value object | 値オブジェクト |
| domain event | ドメインイベント |
| integration event | 統合イベント |
| use case | ユースケース |
| outbox | 送信箱 |
| relay (of the outbox) | 中継 |
| envelope (of an event) | 封筒 |
| inbox (of a consumer of events) | 受信箱 |
| fact (that an event reports), fact id | 事実、事実の ID |
| open-host service | 共用サービス |
| published language | 公開された言語 |
| anticorruption layer | モデル変換装置 |
| ubiquitous language | 同じ言葉 |
| glossary | 用語集 |
| translation (of a document) | 対訳 |
| local environment | 手元の環境 |
| supply chain | サプライチェーン |
| provenance | 来歴 |
| pin (a version) | 固定する |
| harness (for coding agents) | ハーネス |
| generated code | 生成コード |
| monorepo | モノレポ |
| contract (of an API or an event) | 契約 |
| source (the file that generated files come from), authority (the text that decides when two texts disagree) | 正 |
| user (of the product) | ユーザー |
| heuristic | 経験則 |
| tactical design pattern | 戦術的なパターン |
| active record | アクティブレコード |
| event-sourced domain model | イベントソーシングを使うドメインモデル |
| layered architecture | レイヤードアーキテクチャ |
| app layer (package `app`) | アプリケーション層 |
| mapping (between layers) | 詰め替え |
| business error | 業務エラー |
| modular monolith | モジュラーモノリス |
| shared kernel | 共有カーネル |
| eventual consistency | 結果整合性 |
| idempotent | 冪等 |
| provider, consumer (of an API) | 提供側、利用側 |
| consumer-driven contract test | コンシューマ駆動の契約テスト |
| breaking change | 互換性を壊す変更 |
| problem details (RFC 9457) | problem details (not translated) |
| source (of a translation) | 原文 |
| deterministic check | 決定的なチェック |
| finding (of a check) | 指摘 |
| concern (that a tool covers) | 関心事 |
| time budget (of `make check`) | 時間の上限 |
| evaluation (of the harness) | 評価 |
| lockfile | ロックファイル |
| misconfiguration | 設定ミス |
| secret (a credential in a file) | 秘密情報 |
| secret (stored on GitHub) | シークレット |
| required status check | 必須チェック |
| trust policy (of an IAM role) | 信頼ポリシー |
| desired state (of a schema) | あるべき状態 |
| publisher (of an event) | 発行側 |
| consumer (of an event) | 受け取る側 |
| subscribe (to an event) | 購読する |
| at-least-once delivery | 少なくとも1回の配信 |
| dead-letter queue | デッドレターキュー |
| scheduled work | 定期の処理 |
| job (work that a schedule starts) | ジョブ |
| schedule (of a job) | スケジュール |
| invocation (of a job by its schedule) | 呼び出し |
| visibility timeout (of a queue) | 可視性タイムアウト |
| advisory lock (PostgreSQL) | 勧告的ロック |
| reminder (of a reservation that starts soon) | リマインダー |
| ingress, entry (of requests) | 入口 |
| unit (of Terragrunt) | ユニット |
| ruleset (of a branch on GitHub) | ルールセット |
| pull request | プルリクエスト |
| workflow (GitHub Actions) | ワークフロー |
| environment (GitHub or deployment) | 環境 |
| push protection | プッシュ保護 |
| squash merge | スカッシュマージ |
| secret scanning (GitHub) | シークレットスキャン |
| tool | 道具 |
| version | バージョン（「英語版」のように文書の言語を指すときは「版」） |
| linter | リンター |
| notice (verb) | 気づく |
| fake (in a test) | 偽物 |
| self-test (`make selftest`) | 自己テスト |
| room | 部屋 |
| capacity (of a room) | 定員 |
| opening hours | 利用時間 |
| retire (a room), retirement | 廃止する、廃止 |
| retired room | 廃止された部屋 |
| time zone | タイムゾーン |
| time of day | 時刻 |
| exported (Go) | エクスポートされた |
| reservation | 予約 |
| book (a room) | 予約する |
| reschedule | 変更する |
| cancel (a reservation) | 取り消す |
| period (of a reservation) | 時間帯 |
| attendees | 参加人数 |
| organizer | 主催者 |
| confirmed (reservation) | 確定 |
| idempotency key | 冪等キー |
| core context, supporting context | 中核の文脈、補完の文脈 |
| problem (one error response in the form of RFC 9457) | problem (not translated) |
| operation (of an API document) | 操作 |
| health check | ヘルスチェック |
| access log | アクセスログ |
| trace (of OpenTelemetry), trace id | トレース、トレースの ID |
| span (of a trace), span id | スパン、スパンの ID |
| collector (of OpenTelemetry) | コレクター |
| metric, exporter, sampler (of OpenTelemetry) | メトリクス、エクスポーター、サンプラー |
| web server (the server of Next.js) | Web サーバー |
| digest (of an error that Next.js caught) | ダイジェスト |
| wire (the parts of a context, in `module.go`) | 組み立てる |
| generator (of code) | 生成器 |
| owner role, runtime role (of a context) | 所有者のロール、実行時のロール |
| privilege (in the database) | 権限 |
| search path (of a database role) | 検索パス |
| exclusion constraint | 排他制約 |
| scratch database | 作業用のデータベース |
| merge base | マージベース |
| integration test | 結合テスト |
| optimistic locking | 楽観的ロック |
| container image | コンテナイメージ |
| smoke test | スモークテスト |
| worktree (Git) | ワークツリー |
| allowance (of a dangerous statement, in `schema-changes.allow`) | 許可 |
| worker (a process that serves no requests) | ワーカー |
| mode (of a command) | モード |
| handle (an event) | 処理する |
| event bus | イベントバス |
| queue | キュー |
| emulator | エミュレーター |
| entry (of EventBridge, in `PutEvents`) | エントリー |
| long polling (SQS) | ロングポーリング |
| visibility timeout (SQS) | 可視性タイムアウト |
| certificate (TLS) | 証明書 |
| unique constraint | 一意制約 |
| unit test | 単体テスト |
| mail | メール |
| mail server | メールサーバー |
| mailer | メーラー |
| recipient (of a mail) | 宛先 |
| subject (of a mail) | 件名 |
| body (of a mail) | 本文 |
| sender (of a mail) | 差出人 |
| frontend | フロントエンド |
| screen | 画面 |
| page (of the app, at one URL) | ページ |
| feature (a directory `frontend/src/features/<context>/`) | 機能 |
| form | フォーム |
| field (of a form) | 項目 |
| hidden field (of a form) | 隠し項目 |
| browser | ブラウザー |
| build (of the app or of an image) | ビルド |
| server component, client component | サーバーコンポーネント、クライアントコンポーネント |
| Server Function (Next.js) | サーバー関数 |
| stream (a part of a page) | ストリーミングする |
| shell (the static part of a page) | 骨組み |
| fingerprint (of a booking) | フィンガープリント |
| end-to-end test | エンドツーエンドテスト |
| scenario (of the end-to-end test) | シナリオ |
| headless mode (of a browser) | ヘッドレスモード |
| region (AWS) | リージョン |
| identity (of Amazon SES) | ID |
| verify (an identity of Amazon SES) | 検証する |
| sandbox (of Amazon SES) | サンドボックス |
| throttling | スロットリング |
| configuration set (of Amazon SES) | 設定セット |
| bounce (of a mail) | バウンス |
| cluster (ECS, Aurora) | クラスター |
| container | コンテナ |
| task, task definition (ECS) | タスク、タスク定義 |
| task execution role, task role (ECS) | タスク実行ロール、タスクロール |
| deployment circuit breaker (ECS) | デプロイのサーキットブレーカー |
| service deployment (ECS) | サービスデプロイ |
| steady (of a service of ECS) | 安定した |
| namespace (of Service Connect) | 名前空間 |
| endpoint (VPC); gateway endpoint, interface endpoint | エンドポイント。ゲートウェイエンドポイント、インターフェイスエンドポイント |
| public subnet, private subnet | 公開サブネット、非公開サブネット |
| load balancer | ロードバランサー |
| Availability Zone | アベイラビリティーゾーン |
| hosted zone (Amazon Route 53) | ホストゾーン |
| secret (in Secrets Manager) | シークレット |
| customer managed key (AWS KMS) | カスタマーマネージドキー |
| lifecycle policy (Amazon ECR) | ライフサイクルポリシー |
| push, pull (an image or a branch) | プッシュ、プル |
| promote (an image, from stg to prd) | 昇格させる |
| capacity (of a database) | キャパシティ |
| connection pool | 接続プール |
| master user (Aurora) | マスターユーザー |
| pause, resume (Aurora Serverless v2) | 一時停止する、再開する |
| writer, reader (instances of Aurora) | ライター、リーダー |
| snapshot | スナップショット |
| plan (Terraform, pgschema) | plan (not translated) |
| apply (Terraform, pgschema) | 適用する |
| state (of Terraform) | state (not translated) |
| ephemeral resource, ephemeral value (Terraform) | エフェメラルリソース、エフェメラルな値 |
| write-only argument (Terraform) | 書き込み専用の引数 |
| mock (of a provider, or of the outputs of a unit) | モック |
| rehearsal (`make rehearse-infra`) | リハーサル |
| mutation testing, mutant | ミューテーションテスト、ミュータント |
| kill (a mutant), live (of a mutant) | 殺す、生き残る |
| equivalent mutant | 等価なミュータント |
| coverage (of the tests) | カバレッジ |
| allowance (of an equivalent mutant, in `equivalent-mutants.allow`) | 許可 |
| deterministic mode (of Schemathesis) | 決定的なモード |
| stateful phase (of Schemathesis) | ステートフルな段階 |
| link (between operations of an OpenAPI document) | リンク |
| arm (of the evaluation: `harness` or `bare`) | 条件 |
| task (of the evaluation) | 作業 |
| criterion (of a task of the evaluation) | 基準 |
| grader, grade (of the evaluation) | 採点、採点する |
| solution (of a task of the evaluation) | 解答 |
| record (of a run of the evaluation) | 実行の記録（文脈から明らかなときは「記録」） |
| stretch (of a run of the evaluation, from one wake of the agent to the next) | 区間 |
| usage (of the account that runs an agent) | 利用枠 |
| sample (the bounded contexts that the template ships) | 見本 |
| region (of a file, that `make init` removes) | 区間 |
| starter file (`tools/init/starter/`) | スターターファイル |
| placeholder (of a starter file, that `make init` fills in) | プレースホルダー |
| issuer (of a token) | 発行者 |
| audience (of a token) | 宛先 |
| caller (of an API) | 呼び出し元 |
| verifier (of tokens) | 検証器 |
| actor (who runs a use case) | 操作者 |
| role (of a person, such as staff) | 役割 |
| process (of a context, as the caller of an API or the actor of a use case) | プロセス |
| staff (the role, and the people who have it) | スタッフ |
| edge (between two contexts: a call, or an event that one receives from another) | つながり |
| map (of the edges between the contexts, `docs/generated/edges.md`) | つながりの一覧 |
| copy (of what another context holds, which its events feed) | 写し |
| step (of a chain of synchronous calls between contexts) | 段 |
| code owner (`CODEOWNERS`) | コードオーナー |
| platform (what no context owns) | 基盤 |
| metric (of OpenTelemetry); gauge, histogram (kinds of metric) | メトリクス。ゲージ、ヒストグラム |
| attribute (of a metric or a span) | 属性 |
| series (of a metric: one set of values of its attributes) | 系列 |
| line (of a log), field (of a line of a log) | ログの行、フィールド |
| line of a use case; record of who did what | ユースケースの行。誰が何をしたかの記録 |
| outcome (of a use case): succeeded, refused, failed | 結果：成功、拒否、失敗 |
| log group, log stream (of CloudWatch Logs) | ロググループ、ログストリーム |
| deletion protection (of a log group) | 削除保護 |
| subscription filter (of CloudWatch Logs) | サブスクリプションフィルター |
| trail (of CloudTrail); management event | 証跡。管理イベント |
| execution role (of a task of ECS) | 実行ロール |
| telemetry (the traces and the metrics of a process) | テレメトリー |
| generation (of a key, in `key_generations`) | 世代 |
| place (of a generation of a key: 1 or 2) | 位置 |
| signer (of tokens: web, or a context that calls an API) | 署名する側 |
| key pair, private key, public key | 鍵ペア、秘密鍵、公開鍵 |
| seal, open (a session) | 暗号化する、復号する |
| alarm (of CloudWatch); dashboard | アラーム。ダッシュボード |
| topic (of Amazon SNS); subscriber (of a topic) | トピック。購読者 |
| notify (an alarm notifies a topic) | 通知する |
| threshold; breach (a value that crosses the threshold) | しきい値。違反する |
| pending period (of a PromQL alarm) | 保留期間 |
| missing data (of an alarm) | 欠損データ |
| update (of a project to a later version of the template) | 更新 |
| start (of an update: the version that a project is on) | 出発点 |
| owner (of a path) | 持ち主 |
| three-way merge | 3方向マージ |
| conflict (of a merge); conflict marker | 衝突。衝突の印 |
| working tree, index (Git) | 作業ツリー、インデックス |
| dry run | ドライラン |
