# 文書を訳す

このリポジトリは英語を正とし、どの文書にも日本語の対訳を隣に置く（TPL-0021）。
このガイドは、英語版と日本語版をそろえておく方法を説明する。

## 決まり

- `foo.md` は英語である。`foo.ja.md` はその日本語の対訳で、同じディレクトリに置く。
- 2つのファイルは同じコミットで変える。先に英語版を変える。
- 対訳の最後の行に、英語版のどのバージョンを訳したかを書く。

  ```markdown
  <!-- i18n-source: foo.md sha256:<foo.md のハッシュ> -->
  ```

  `make i18n-stamp` が、すべての対訳にこの行を書く。実行するのは日本語の本文を直したあとであり、直す前には実行しない。
- 対訳のない文書があるとき、または対訳に書かれたハッシュが英語版と違うとき、`make check` は失敗する。
- コード・コメント・コミットメッセージと、契約（OpenAPI と AsyncAPI の文書、イベントの JSON Schema）の説明は英語だけで書く。
- `.claude/` と `.github/` の下のファイルは道具への指示なので、英語だけで書く。例外は `.claude/skills/japanese-tech-writing/` の日本語の文章規範だけである。これは第三者のファイルで、元のまま置いている。
- `infra/modules/` にある Terraform のモジュールの README は、地の文だけを訳す。入力・出力・リソースの一覧は、terraform-docs がコードの中の説明から書く。その説明は英語なので、一覧は英語版にだけ置く。

## 日本語の書き方

- 常体（である）で書く。敬体（です・ます）は使わない。
- 意味を1文ずつ、自然な日本語に訳す。英語の語順や慣用句を残さない。
- `.claude/skills/japanese-tech-writing/SKILL.md` の文章規範に従う。
- 識別子・コマンド・ファイルのパス・製品名は元のまま書く。
- 日本語と英字の単語の間に半角の空白を入れるかどうかは、そのファイルの前後の書き方に合わせる。1つのファイルに2つの書き方を混ぜない。

## 用語

日本語の用語は次の表に合わせる。新しい用語は、使う前にこの表へ足す。

| 英語 | 日本語 |
|---|---|
| template（このリポジトリ） | テンプレート |
| project、team（テンプレートをコピーした側） | 利用者、チーム |
| decision record（ADR） | 記録、ADR |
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
| relay（送信箱の） | 中継 |
| envelope（イベントの） | 封筒 |
| inbox（イベントを受け取る側の） | 受信箱 |
| fact（イベントが伝える）、fact id | 事実、事実の ID |
| open-host service | 共用サービス |
| published language | 公開された言語 |
| anticorruption layer | モデル変換装置 |
| ubiquitous language | 同じ言葉 |
| glossary | 用語集 |
| translation（文書の） | 対訳 |
| local environment | 手元の環境 |
| supply chain | サプライチェーン |
| provenance | 来歴 |
| pin（バージョンを） | 固定する |
| harness（コーディングエージェントの） | ハーネス |
| generated code | 生成コード |
| monorepo | モノレポ |
| contract（API やイベントの） | 契約 |
| source（生成したファイルの元になるファイル）、authority（2つの文面が食い違ったときに決め手になる文面） | 正 |
| user（製品の） | ユーザー |
| heuristic | 経験則 |
| tactical design pattern | 戦術的なパターン |
| active record | アクティブレコード |
| event-sourced domain model | イベントソーシングを使うドメインモデル |
| layered architecture | レイヤードアーキテクチャ |
| app layer（パッケージ `app`） | アプリケーション層 |
| mapping（層の間の） | 詰め替え |
| business error | 業務エラー |
| modular monolith | モジュラーモノリス |
| shared kernel | 共有カーネル |
| eventual consistency | 結果整合性 |
| idempotent | 冪等 |
| provider、consumer（API の） | 提供側、利用側 |
| consumer-driven contract test | コンシューマ駆動の契約テスト |
| breaking change | 互換性を壊す変更 |
| problem details（RFC 9457） | problem details（訳さない） |
| source（対訳の） | 原文 |
| deterministic check | 決定的なチェック |
| finding（チェックの） | 指摘 |
| concern（道具が受け持つ） | 関心事 |
| time budget（`make check` の） | 時間の上限 |
| evaluation（ハーネスの） | 評価 |
| lockfile | ロックファイル |
| misconfiguration | 設定ミス |
| secret（ファイルに書かれた認証情報） | 秘密情報 |
| secret（GitHub に保存したもの） | シークレット |
| required status check | 必須チェック |
| trust policy（IAM ロールの） | 信頼ポリシー |
| desired state（スキーマの） | あるべき状態 |
| publisher（イベントの） | 発行側 |
| consumer（イベントの） | 受け取る側 |
| subscribe（イベントを） | 購読する |
| at-least-once delivery | 少なくとも1回の配信 |
| dead-letter queue | デッドレターキュー |
| scheduled work | 定期の処理 |
| job（スケジュールが始める処理） | ジョブ |
| schedule（ジョブの） | スケジュール |
| invocation（スケジュールがジョブを呼び出すこと） | 呼び出し |
| visibility timeout（キューの） | 可視性タイムアウト |
| advisory lock（PostgreSQL の） | 勧告的ロック |
| reminder（まもなく始まる予約の） | リマインダー |
| ingress、entry（リクエストの） | 入口 |
| unit（Terragrunt の） | ユニット |
| ruleset（GitHub のブランチの） | ルールセット |
| pull request | プルリクエスト |
| workflow（GitHub Actions） | ワークフロー |
| environment（GitHub やデプロイ先の） | 環境 |
| push protection | プッシュ保護 |
| squash merge | スカッシュマージ |
| secret scanning（GitHub の） | シークレットスキャン |
| tool | 道具 |
| version | バージョン（「英語版」のように文書の言語を指すときは「版」） |
| linter | リンター |
| notice（動詞） | 気づく |
| fake（テストの） | 偽物 |
| self-test（`make selftest`） | 自己テスト |
| room | 部屋 |
| capacity（部屋の） | 定員 |
| opening hours | 利用時間 |
| retire（部屋を）、retirement | 廃止する、廃止 |
| retired room | 廃止された部屋 |
| time zone | タイムゾーン |
| time of day | 時刻 |
| exported（Go の） | エクスポートされた |
| reservation | 予約 |
| book（部屋を） | 予約する |
| reschedule | 変更する |
| cancel（予約を） | 取り消す |
| period（予約の） | 時間帯 |
| attendees | 参加人数 |
| organizer | 主催者 |
| confirmed（予約が） | 確定 |
| idempotency key | 冪等キー |
| core context、supporting context | 中核の文脈、補完の文脈 |
| problem（RFC 9457 の形式の1つのエラー応答） | problem（訳さない） |
| operation（API の文書の） | 操作 |
| health check | ヘルスチェック |
| access log | アクセスログ |
| trace（OpenTelemetry の）、trace id | トレース、トレースの ID |
| span（トレースの）、span id | スパン、スパンの ID |
| collector（OpenTelemetry の） | コレクター |
| metric、exporter、sampler（OpenTelemetry の） | メトリクス、エクスポーター、サンプラー |
| web server（Next.js のサーバー） | Web サーバー |
| digest（Next.js が捕まえたエラーの） | ダイジェスト |
| wire（`module.go` で文脈の部品を） | 組み立てる |
| generator（コードの） | 生成器 |
| owner role、runtime role（文脈の） | 所有者のロール、実行時のロール |
| privilege（データベースの） | 権限 |
| search path（データベースのロールの） | 検索パス |
| exclusion constraint | 排他制約 |
| scratch database | 作業用のデータベース |
| merge base | マージベース |
| integration test | 結合テスト |
| optimistic locking | 楽観的ロック |
| container image | コンテナイメージ |
| smoke test | スモークテスト |
| worktree（Git の） | ワークツリー |
| allowance（`schema-changes.allow` に書く、危険な文の） | 許可 |
| worker（リクエストに答えないプロセス） | ワーカー |
| mode（コマンドの） | モード |
| handle（イベントを） | 処理する |
| event bus | イベントバス |
| queue | キュー |
| emulator | エミュレーター |
| entry（EventBridge の `PutEvents` の） | エントリー |
| long polling（SQS の） | ロングポーリング |
| visibility timeout（SQS の） | 可視性タイムアウト |
| certificate（TLS の） | 証明書 |
| unique constraint | 一意制約 |
| unit test | 単体テスト |
| mail | メール |
| mail server | メールサーバー |
| mailer | メーラー |
| recipient（メールの） | 宛先 |
| subject（メールの） | 件名 |
| body（メールの） | 本文 |
| sender（メールの） | 差出人 |
| frontend | フロントエンド |
| screen | 画面 |
| page（アプリの、1つの URL にあるもの） | ページ |
| feature（ディレクトリ `frontend/src/features/<context>/`） | 機能 |
| form | フォーム |
| field（フォームの） | 項目 |
| hidden field（フォームの） | 隠し項目 |
| browser | ブラウザー |
| build（アプリやイメージの） | ビルド |
| server component、client component | サーバーコンポーネント、クライアントコンポーネント |
| Server Function（Next.js の） | サーバー関数 |
| stream（ページの一部を） | ストリーミングする |
| shell（ページの静的な部分） | 骨組み |
| fingerprint（予約の） | フィンガープリント |
| end-to-end test | エンドツーエンドテスト |
| scenario（エンドツーエンドテストの） | シナリオ |
| headless mode（ブラウザーの） | ヘッドレスモード |
| region（AWS の） | リージョン |
| identity（Amazon SES の） | ID |
| verify（Amazon SES の ID を） | 検証する |
| sandbox（Amazon SES の） | サンドボックス |
| throttling | スロットリング |
| configuration set（Amazon SES の） | 設定セット |
| bounce（メールの） | バウンス |
| cluster（ECS、Aurora の） | クラスター |
| container | コンテナ |
| task、task definition（ECS の） | タスク、タスク定義 |
| task execution role、task role（ECS の） | タスク実行ロール、タスクロール |
| deployment circuit breaker（ECS の） | デプロイのサーキットブレーカー |
| service deployment（ECS の） | サービスデプロイ |
| steady（ECS のサービスが） | 安定した |
| namespace（Service Connect の） | 名前空間 |
| endpoint（VPC の）。gateway endpoint、interface endpoint | エンドポイント。ゲートウェイエンドポイント、インターフェイスエンドポイント |
| public subnet、private subnet | 公開サブネット、非公開サブネット |
| load balancer | ロードバランサー |
| Availability Zone | アベイラビリティーゾーン |
| hosted zone（Amazon Route 53 の） | ホストゾーン |
| secret（Secrets Manager の） | シークレット |
| customer managed key（AWS KMS の） | カスタマーマネージドキー |
| lifecycle policy（Amazon ECR の） | ライフサイクルポリシー |
| push、pull（イメージやブランチを） | プッシュ、プル |
| promote（イメージを stg から prd へ） | 昇格させる |
| capacity（データベースの） | キャパシティ |
| connection pool | 接続プール |
| master user（Aurora の） | マスターユーザー |
| pause、resume（Aurora Serverless v2 の） | 一時停止する、再開する |
| writer、reader（Aurora のインスタンス） | ライター、リーダー |
| snapshot | スナップショット |
| plan（Terraform、pgschema の） | plan（訳さない） |
| apply（Terraform、pgschema の） | 適用する |
| state（Terraform の） | state（訳さない） |
| ephemeral resource、ephemeral value（Terraform の） | エフェメラルリソース、エフェメラルな値 |
| write-only argument（Terraform の） | 書き込み専用の引数 |
| mock（provider の、またはユニットの出力の） | モック |
| rehearsal（`make rehearse-infra`） | リハーサル |
| mutation testing、mutant | ミューテーションテスト、ミュータント |
| kill（ミュータントを）、live（ミュータントが） | 殺す、生き残る |
| equivalent mutant | 等価なミュータント |
| coverage（テストの） | カバレッジ |
| allowance（`equivalent-mutants.allow` に書く、等価なミュータントの） | 許可 |
| deterministic mode（Schemathesis の） | 決定的なモード |
| stateful phase（Schemathesis の） | ステートフルな段階 |
| link（OpenAPI 文書の操作のあいだの） | リンク |
| arm（評価の。`harness` または `bare`） | 条件 |
| task（評価の） | 作業 |
| criterion（評価の作業の） | 基準 |
| grader、grade（評価の） | 採点、採点する |
| solution（評価の作業の） | 解答 |
| record（評価の実行の） | 実行の記録（文脈から明らかなときは「記録」） |
| stretch（評価の実行の、エージェントが起こされてから次に起こされるまで） | 区間 |
| usage（エージェントを動かすアカウントの） | 利用枠 |
| sample（テンプレートに入っている区切られた文脈） | 見本 |
| region（`make init` が取り除く、ファイルの一部） | 区間 |
| starter file（`tools/init/starter/`） | スターターファイル |
| placeholder（`make init` が埋める、スターターファイルの一部） | プレースホルダー |
| issuer（トークンの） | 発行者 |
| audience（トークンの） | 宛先 |
| caller（API の） | 呼び出し元 |
| verifier（トークンの） | 検証器 |
| actor（ユースケースを実行する者） | 操作者 |
| role（staff など、人の） | 役割 |
| process（API の呼び出し元やユースケースの操作者としての、文脈の） | プロセス |
| staff（役割と、それを持つ人） | スタッフ |
| edge（2つの文脈の間の、呼び出しか、一方が他方から受け取るイベント） | つながり |
| map（文脈の間のつながりの、`docs/generated/edges.md`） | つながりの一覧 |
| copy（ほかの文脈が持つものの、そのイベントで更新する） | 写し |
| step（文脈の間の同期の呼び出しの連鎖の） | 段 |
| code owner（`CODEOWNERS`） | コードオーナー |
| platform（どの文脈も持たないもの） | 基盤 |
| metric（OpenTelemetry の）。gauge、histogram（メトリクスの種類） | メトリクス。ゲージ、ヒストグラム |
| attribute（メトリクスやスパンの） | 属性 |
| series（メトリクスの、属性の値の組1つ分） | 系列 |
| line（ログの）、field（ログの行の） | ログの行、フィールド |
| line of a use case。record of who did what | ユースケースの行。誰が何をしたかの記録 |
| outcome（ユースケースの）：succeeded、refused、failed | 結果：成功、拒否、失敗 |
| log group、log stream（CloudWatch Logs の） | ロググループ、ログストリーム |
| deletion protection（ロググループの） | 削除保護 |
| subscription filter（CloudWatch Logs の） | サブスクリプションフィルター |
| trail（CloudTrail の）。management event | 証跡。管理イベント |
| execution role（ECS のタスクの） | 実行ロール |
| telemetry（プロセスのトレースとメトリクス） | テレメトリー |
| generation（鍵の。`key_generations` の） | 世代 |
| place（鍵の世代の。1か2） | 位置 |
| signer（トークンの。web か、API を呼ぶ文脈） | 署名する側 |
| key pair、private key、public key | 鍵ペア、秘密鍵、公開鍵 |
| seal、open（セッションを） | 暗号化する、復号する |
| alarm（CloudWatch の）、dashboard | アラーム。ダッシュボード |
| topic（Amazon SNS の）、subscriber（トピックの） | トピック。購読者 |
| notify（アラームがトピックに） | 通知する |
| threshold、breach（しきい値を越える値が） | しきい値。違反する |
| pending period（PromQL のアラームの） | 保留期間 |
| missing data（アラームの） | 欠損データ |
| update（プロジェクトを、テンプレートの新しいバージョンに） | 更新 |
| start（更新の。プロジェクトが今いるバージョン） | 出発点 |
| owner（パスの） | 持ち主 |
| three-way merge | 3方向マージ |
| conflict（マージの）、conflict marker | 衝突。衝突の印 |
| working tree、index（Git の） | 作業ツリー、インデックス |
| dry run | ドライラン |

<!-- i18n-source: translation.md sha256:8a26428a7b499b2bb026b27f18091c629d1a44f6efa4da7b489bfdc1b828a5c6 -->
