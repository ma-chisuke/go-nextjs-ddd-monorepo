# web

1 つの環境の Web フロントエンドを作るモジュールである。Next.js のサーバーを Fargate の ECS サービスとして動かし、インターネットから届くただ 1 つのロードバランサーの後ろに置く（TPL-0014）。

- ロードバランサーは公開サブネットに置き、TLS 1.2 以上の HTTPS で応える。80 番ポートは HTTPS へのリダイレクトだけを返す。
- タスクは非公開サブネットに置く。パブリック IP アドレスを持たず、ロードバランサーからのリクエストだけを受け付ける。
- サーバーは、Service Connect のクライアントとして、文脈の API を `http://facility:8080` のような名前で呼ぶ。宛先は `environment_variables` で渡すので、1 つのイメージがどの環境でも動く。
- サーバーが届くのは、`calls` の API だけである（TPL-0033）。モジュールは、`calls` の API ごとに、タスクのグループからその API のグループの 8080 への送信を許す。その API のグループには、この送信を受け入れるルールを足す。ユニットは、`infra/callers/web.gen.json` が挙げる API を渡す。このファイルは、`make gen` が API の文書の `x-callers` から書く。ある API がここに載るのは、その API の文書が `web` を名指すときである。タスクは、モジュール [platform](../platform/README.md) が作るサービスのグループにも加わり、これを通じて AWS に届く。
- モジュールは `domain_name` の証明書を発行し、ホストゾーンを通して検証する。`certificate_arn` に既存の証明書を書いたときは、発行しない。ドメイン名は、ロードバランサーに向ける。
- サーバーはシークレットを持つ。セッションのシークレットと、API を呼ぶときのトークンに署名する秘密鍵である（TPL-0030）。ユニットはこれらをモジュール [keys](../keys/README.ja.md) から受け取り、`secrets` で渡す。ECS は、タスクの起動時、これらを Secrets Manager からタスクの環境へ読み込む。実行ロールが読めるのは、これらのシークレットだけである。タスク定義が持つのはその ARN であり、値は持たない。
- サーバーは、OpenID Connect のプロバイダーで人をサインインさせる。ユニットは、プロバイダーを示す変数をモジュール [identity](../identity/README.ja.md) から受け取り、`environment_variables` で渡す。その中の `WEB_ORIGIN` は、サーバーがサインインとサインアウトのアドレスを組み立てる元のオリジンである（TPL-0030）。モジュールは、`https://<domain_name>` 以外の `WEB_ORIGIN` を拒む。これはロードバランサーがサイトを提供するオリジンであり、プロバイダーのクライアントは、このオリジンから組み立てたアドレスだけを許すからである。
- タスクは、ネットワークの NAT ゲートウェイを通して、どのアドレスにも HTTPS を送れる。VPC の外へは、それ以外に何も送れない。プロバイダーにはインターネット越しにしか届かないからである（[ただ 1 つの出口](#ただ-1-つの出口)）。
- サーバーは AWS のサービスを呼ばない。サーバーの隣では、文脈のタスクと同じく OpenTelemetry のコレクターが動く。タスクロールは、コレクターに要るものだけを持つ（[コレクター](#コレクター)）。
- ロードバランサーとコンテナのヘルスチェック `/healthz` は、API を呼ばない。そのため、文脈が止まっていても、サイトは止まらない。

## ただ 1 つの公開の入口

インターネットから届くものを作るのは、このモジュールだけである。
Trivy は、インターネットに面したロードバランサーを指摘する（`AWS-0053`）。[.trivyignore.yaml](../../../.trivyignore.yaml) は、この指摘を `infra/modules/web/main.tf` に限って認めている。
ほかのファイルに書いた公開のロードバランサーは、引き続き `make check` を失敗させる。

## ただ 1 つの出口

タスクからインターネットへの送信を許すのは、このモジュールだけである。
サーバーは、OpenID Connect のプロバイダーのディスカバリー文書、鍵、トークンエンドポイントに届く必要がある。Amazon Cognito は、ユーザープールのドメインをどの VPC エンドポイントでも提供せず、そのアドレスの一覧も公開していない（TPL-0030）。
そのため、タスクのグループは `0.0.0.0/0` への TCP の 443 番ポートを許し、それ以外のポートは許さない。非公開サブネットは、モジュール [network](../network/README.ja.md) の NAT ゲートウェイを通してインターネットに届く。
Trivy は、どのアドレスへの送信も許すルールを指摘する（`AWS-0104`）。[.trivyignore.yaml](../../../.trivyignore.yaml) は、この指摘を `infra/modules/web/main.tf` に限って認めている。
ほかのファイル、たとえば文脈のファイルに書いた同じルールは、引き続き `make check` を失敗させる。stg のタスクのグループに、これ以外のアドレス範囲を指定するルールがあれば、リハーサルも失敗する（`tools/scripts/infra-egress.sh`）。

## コレクター

タスクは、OpenTelemetry のコレクター（`infra/collector`、TPL-0035）を 2 つ目のコンテナ `collector` として動かす。イメージは `collector.image` である。モジュール [context-service](../context-service/README.ja.md#コレクター) が文脈の各プロセスの隣で動かすものと同じである。

- サーバーは `OTEL_EXPORTER_OTLP_ENDPOINT` として `http://127.0.0.1:4318` を受け取り、スパンとメトリクスを OTLP/HTTP でそこへ送る。また、`OTEL_TRACES_SAMPLER` として `parentbased_traceidratio` を、`OTEL_TRACES_SAMPLER_ARG` として `trace_sampling_ratio` を受け取る。後者は、ユニットが `env.hcl` から渡す。モジュールは、`environment_variables` にこの 3 つの変数があると拒否する。
- コレクターは、それらをタスクロールで署名し、AWS X-Ray と Amazon CloudWatch に送る。経路はモジュール [network](../network/README.ja.md) のインターフェイスエンドポイント `xray` と `monitoring` で、NAT ゲートウェイは通らない。タスクのグループは 443 番ポートでインターネットに届く。しかし、VPC の中では、エンドポイントのプライベート DNS がこれらのサービスの名前に答えるからである。
- X-Ray は、スパンをサーバーのロググループ `/<environment>/web` に保存する。ストリームは、モジュールが作る `spans/web` である。
- タスクロールに許すのは、次の 3 つだけである。`xray:PutTraceSegments`、ストリーム `spans/web` への `logs:PutLogEvents`、名前空間を名指さない要求に限った `cloudwatch:PutMetricData` である。実行ロールは、リポジトリ `collector.repository_arn` からもプルできる。
- サーバーはコレクターの起動を待つ。コレクターは必須のコンテナで、コレクターが止まるとタスクも止まる。その代わり、コレクターが落ちると、隣のサーバーも止まる。ロードバランサーがタスクの登録を解除するまでにそのタスクへ送ったリクエストは、失敗することがある。
- コレクターはイメージのユーザーで動き、ルートファイルシステムは読み取り専用で、Linux ケーパビリティは 1 つも持たない。ログは、サーバーのロググループの `web-collector/` で始まるストリームに送る。タスクのメモリのうち、`collector.memory_reservation` MiB（既定は 64）を予約し、`collector.memory` MiB（既定は 128）まで使える。タスクの大きさは変えない。

## 稼働時間

ユニットが `env.hcl` から `working_hours` を渡すと（TPL-0034）、サービス `web` に 2 つのものが付く。Application Auto Scaling のスケーラブルターゲットが 1 つと、スケジュールされたアクションが 2 つである。文脈の各サービスと同じである（[context-service](../context-service/README.ja.md#稼働時間)）。`web-stop` は毎日の `end` にタスクを 0 にし、`web-start` は `days` の各曜日の `start` に `desired_count` へ戻す。
稼働時間の外では、ターゲットグループにターゲットがなく、ロードバランサーはすべてのリクエストに 503 を返す。サービスがタスクを求めない間、サイトの 5xx のアラームは、これを 1 つも数えない（[monitoring](../monitoring/README.ja.md#稼働時間)）。
`desired_count` が 0 を受け付けるのも、同じ理由による。
求めるタスク数を持つのは引き続き Terraform なので、稼働時間の外のデプロイはタスクを起動する。そのタスクは、次の稼働時間の終わりにまた止まる。

## AWS にはまだ適用していない

`make check-all` は、このモジュールを AWS Emulator に適用する。そのときの証明書は、リハーサルが自分でリクエストしたものである。エミュレーターは証明書を発行しないからである。既定の経路、つまり DNS の検証のあとに ACM が発行する証明書は、`tests/` のテストだけが、AWS provider のモックに対して確かめる。

AWS Emulator はアクセスログを届けない。そのロードバランサーにはリクエストが届かないからである。バケットの最初のオブジェクトは、最初の適用で確かめる（[AWS にデプロイする](../../../docs/guides/deploy.ja.md#最初の適用で確かめること)）。

## アクセスログ

ロードバランサーは、リクエストごとに 1 行を、バケット `<environment>-web-access-logs-<account>` に書く（TPL-0035、[バックエンドと Web サーバーを観測する](../../../docs/guides/observe.ja.md#ロードバランサーのアクセスログ)）。

- 行を届けるのは CloudWatch Logs であり、ロードバランサーの提供ログ（vended log）`ALB_ACCESS_LOGS` として届ける。1 行は 1 つの JSON オブジェクトで、gzip で圧縮される。古い方法であるロードバランサーの属性 `access_logs` は、Amazon S3 が管理するキーで暗号化したバケットにしか書けない。一方、Trivy はバケットにカスタマーマネージドキーを求める（`AWS-0132`）。CloudWatch Logs はアカウントのキーで暗号化したバケットに書けるので、バケットに例外は要らない。
- バケットは、すべての公開アクセスを遮断し、ACL を持たない（`BucketOwnerEnforced`）。バージョンを残し、キー `alias/<environment>-web-access-logs` でバケットキーを通して暗号化される。このキーはローテーションする。
- バケットのポリシーは、CloudWatch Logs のログ配信に、`AWSLogs/<account>/` の下への書き込みだけを許す。条件は、アカウントとリージョンの配信元であることである。また、TLS のないリクエストをすべて拒む。このステートメントは、CloudWatch Logs がバケットに自分で足すものと同じであり、そのため CloudWatch Logs は何も足さない。キーのポリシーは、同じ条件で、ログ配信に暗号化を許す。
- オブジェクトの期限は、`access_log_retention_days` のあとで切れる。誰かが削除または上書きしたバージョンは、その 1 日後に消える。`deletion_protection` がなければ、環境を破棄するとき、バケットはオブジェクトごと消える。
- 配信はどのフィールドも省かない。フィールドを省けるかどうかを、AWS の文書は示していない。各リクエストの URL はクエリごと残り、`/auth/callback` のサインインのコードも残る。このコードは、サーバーが持つ PKCE の検証子がなければ、誰もサインインさせない（TPL-0030）。
- ロールがログを読めるのは、バケットの `s3:GetObject` とキーの `kms:Decrypt` の両方を持つときだけである。プルリクエストを plan するロールは `ReadOnlyAccess` を持つが、ログを復号できない。

入力、出力、リソースの一覧は、terraform-docs がコードから[英語版](README.md)に書き出す。コードの中の説明は英語なので、一覧は英語版だけにある。

<!-- i18n-source: README.md sha256:e5f6880667fcf71a044d2c933249ceef95145a7a6129844b8fdc215baf34f35e -->
