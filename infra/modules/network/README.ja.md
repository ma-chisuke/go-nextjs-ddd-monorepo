# network

1 つの環境のネットワークを作るモジュールである。VPC を作り、アベイラビリティーゾーンごとに、公開・非公開・データベースの 3 種類のサブネットを置く（TPL-0015）。

| サブネット | 置くもの | VPC の外への経路 |
|---|---|---|
| 公開 | Web フロントエンドのロードバランサー | インターネットゲートウェイ |
| 非公開 | 各文脈と Web フロントエンドのタスク | AWS のサービスには VPC エンドポイントで届く。`nat_gateways` で求めたときは、NAT ゲートウェイでインターネットに届く |
| データベース | Aurora のクラスター | なし |

インターネットから届くのは、公開サブネットに置いたものだけである。そのため、文脈の API は、置き場所によって非公開になる（TPL-0014）。

## タスクから AWS への経路

既定では、非公開サブネットの中からインターネットには出られない。
タスクは、呼び出す AWS のサービスに VPC エンドポイント（AWS PrivateLink）で届く。Amazon S3 にはゲートウェイエンドポイントを、`interface_endpoints` の各サービスにはインターフェイスエンドポイントを置く。
通信は VPC の中にとどまり、すべてのタスクが加わるセキュリティグループは VPC の外のアドレスを許可しない。許可するのは、エンドポイントのセキュリティグループ（`endpoints_security_group_id`）と Amazon S3 のプレフィックスリスト（`s3_prefix_list_id`）への HTTPS である。

AWS は、NAT ゲートウェイを、AWS のサービスに届く最も簡単な方法だと説明している。同時に、NAT ゲートウェイではタスクの通信先を絞れない、という代償も挙げている。
AWS Well-Architected Framework のセキュリティの柱は、マネージドサービスに届く既定の方法として VPC エンドポイントを勧めている。
このテンプレートは、その勧めに従う。

- インターフェイスエンドポイントは、ゾーンごとに時間単位で課金される。`interface_endpoints_in_every_zone = false` にすると、エンドポイントごとのネットワークインターフェイスが 1 つになる。費用は下がるが、そのゾーンの障害で使えなくなる。stg のような環境に向く。
- AWS の外のサービスを呼ぶタスクには、インターネットへの経路が要る。`nat_gateways` を `single` か `per-zone` にし、そのタスクのセキュリティグループで通信を許可する。テンプレートの環境は、Web のタスクのために `single` を選んでいる。Web のタスクは Amazon Cognito で人をサインインさせるが、Amazon Cognito へはインターネット越しでしか届かないからである（TPL-0030）。Web のタスクのグループは外への HTTPS を許可し（モジュール [web](../web/README.md)）、文脈のグループは引き続き VPC の外のアドレスを許可しない。
- `interface_endpoints` にないサービスには、タスクから届かない。タスクが呼ぶサービスは、一覧に足す。
- VPC の既定のセキュリティグループにはルールがない。VPC のフローログは CloudWatch Logs に送る。

次のエンドポイントは、まだ AWS に適用していない。Amazon SES の API の `email` と、AWS X-Ray と Amazon CloudWatch の `xray` と `monitoring` である。後の 2 つは、すべてのタスクのコレクターがスパンとメトリクスを送るのに使う（TPL-0035）。Amazon SES のガイドは、エンドポイントのポリシーを説明する箇所で `email` の名前を挙げている。初めて適用するときに、名前を `aws ec2 describe-vpc-endpoint-services` で確かめる。

## エンドポイントが通すもの

各エンドポイントにはポリシーがあり、自分のアカウントのプリンシパルから自分のアカウントのリソースへの要求だけを通す（TPL-0033）。
エンドポイントのポリシーは、権限を与えない。ロールのポリシーとリソースのポリシーに加えて、エンドポイントを通る要求にできることの上限を決める。
そのため、乗っ取られたタスクでも、別のアカウントのバケット・キュー・シークレットへデータを運び出せず、別のアカウントの認証情報を VPC の中から使うこともできない。

モジュールは、2 つのポリシーを `data "aws_iam_policy_document"` で作る。アカウントは、入力ではなく provider から受け取る（`data "aws_caller_identity"`）。

- ポリシー `interface_endpoints` は、すべてのインターフェイスエンドポイントに付く。`interface_endpoints` に足したサービスのエンドポイントにも付く。持つのはステートメント `ThisAccountAlone` だけである。このステートメントは、どのプリンシパルにもどのアクションも許すが、2 つの条件を付ける。`aws:PrincipalAccount` と `aws:ResourceAccount` が、それぞれ自分のアカウントと `StringEquals` で一致することである。
- ポリシー `s3_endpoint` は、Amazon S3 のゲートウェイエンドポイントに付く。同じステートメントに加えて `ReadTheLayersOfImages` を持ち、`arn:aws:s3:::prod-<region>-starport-layer-bucket/*` への `s3:GetObject` だけを許す。Amazon ECR は、イメージのレイヤーを AWS のこのバケットに置く。タスクは、Amazon ECR のアカウントが署名した URL でレイヤーをダウンロードする。そのため、プリンシパルもバケットも自分のアカウントのものではない。

エンドポイントを通る呼び出しと、それぞれを通すステートメントは次のとおりである。

| エンドポイント | 呼び出すもの | ステートメント |
|---|---|---|
| `ecr.api`、`ecr.dkr` | ECS が、タスク実行ロールで、レジストリのトークンとイメージのマニフェストを得る | `ThisAccountAlone` |
| `s3` | ECS が、Amazon ECR の署名した URL で、イメージのレイヤーを得る | `ReadTheLayersOfImages` |
| `logs` | ECS が、タスク実行ロールで、プロセスと Service Connect のプロキシのログを書く | `ThisAccountAlone` |
| `secretsmanager` | ECS が、タスク実行ロールで、タスクのシークレットを読む | `ThisAccountAlone` |
| `ecs-agent` | Service Connect のプロキシが、自身の設定を得る（`ecs:Poll`）。どのプリンシパルで呼ぶかは、文書に書かれていない | `ThisAccountAlone`（そのプリンシパルが自分のアカウントのものなら） |
| `events` | 文脈の中継が、タスクロールで呼ぶ | `ThisAccountAlone` |
| `sqs` | イベントを受け取る文脈のワーカーが、タスクロールで呼ぶ | `ThisAccountAlone` |
| `email` | メールを送るプロセスが、タスクロールで呼ぶ | `ThisAccountAlone` |
| `xray` | すべてのタスクのコレクターが、タスクロールでスパンを送る（`/v1/traces` への OTLP） | `ThisAccountAlone` |
| `monitoring` | すべてのタスクのコレクターが、タスクロールでメトリクスを送る（`/v1/metrics` への OTLP） | `ThisAccountAlone` |

AWS の文書では決まらず、環境への最初の適用で分かることは次のとおりである（[AWS にデプロイする](../../../docs/guides/deploy.ja.md)）。

- Fargate の上で、Service Connect のプロキシが `ecs-agent` を通して呼ぶときのプリンシパル。それが自分のアカウントのものでなければ、ポリシーが要求を拒み、プロキシは設定を得られない。
- `ecs-agent` と `events` のエンドポイントが、ポリシーを受け付けるか。Amazon ECS のガイドは、Amazon ECS のエンドポイントのポリシーを説明するが、個々のエンドポイントを名指ししない。EventBridge のガイドは、`events` のポリシーについて何も書いていない。ほかのサービスのガイドは、どれもエンドポイントのポリシーを説明している。`aws ec2 describe-vpc-endpoint-services` の `VpcEndpointPolicySupported` が答えを示す。
- `xray` のエンドポイントが、`/v1/traces` への OTLP の要求を、X-Ray のほかの要求と同じように通すか。X-Ray のガイドは、エンドポイントとそのポリシーを説明するが、OTLP のエンドポイントを名指ししない。一方、CloudWatch のガイドは、`monitoring` のエンドポイントが `/v1/metrics` への OTLP のメトリクスを通すと書いている。
- `aws:ResourceAccount` がどのアカウントになるか。対象は、リソースを名指ししないアクション（`ecr:GetAuthorizationToken`、`xray:PutTraceSegments`、`cloudwatch:PutMetricData` など）である。IAM ユーザーガイドはこのキーを持たないアクションを挙げており、Amazon ECR のアクションはその中にない。また、AWS が `ecr.api` 向けに公開しているポリシーの例も、すべてのアクションを同じ形で組織のリソースに限っている。

ポリシーは次の文書に従う。いずれも 2026-12-19 に読んだ。

- [Control access to VPC endpoints using endpoint policies](https://docs.aws.amazon.com/vpc/latest/privatelink/vpc-endpoints-access.html)：ゲートウェイエンドポイントが受け付けるプリンシパルは `*` だけであり、ポリシーは 20,480 文字までである。
- [AWS global condition context keys](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_condition-keys.html)：`aws:PrincipalAccount` はすべての要求にあり、`aws:ResourceAccount` はほとんどのアクションの要求にある。
- [Amazon ECR interface VPC endpoints](https://docs.aws.amazon.com/AmazonECR/latest/userguide/vpc-endpoints.html)：レイヤーのバケットと、それに対する `s3:GetObject`。
- [Amazon ECS task execution IAM role](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/task_execution_IAM_role.html)：Fargate がイメージの取得、ログの書き込み、シークレットの読み取りに使うロール。
- [Amazon ECS interface VPC endpoints](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/vpc-endpoints.html)：Service Connect のプロキシが使うエンドポイントと、そこを通るアクション `ecs:Poll`。
- [Setting up VPC endpoints with Amazon SES](https://docs.aws.amazon.com/ses/latest/dg/send-email-set-up-vpc-endpoints.html)：`email` のエンドポイントのポリシーと、そこで使える `aws:PrincipalAccount`。
- [Using AWS X-Ray with VPC endpoints](https://docs.aws.amazon.com/xray/latest/devguide/xray-security-vpc-endpoint.html)：エンドポイント `xray`。アジアパシフィック（東京）にもあり、エンドポイントのポリシーを受け付ける。2026-12-20 に読んだ。
- [Using CloudWatch and CloudWatch Synthetics with interface VPC endpoints](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/cloudwatch-and-interface-VPC.html)：エンドポイント `monitoring`。アジアパシフィック（東京）にもあり、エンドポイントのポリシーを受け付ける。2026-12-20 に読んだ。
- CloudWatch の [OTLP Endpoints](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/CloudWatch-OTLPEndpoint.html)：プライベート DNS を使い、エンドポイント `monitoring` を通して OTLP のメトリクスを送れる。2026-12-20 に読んだ。
- AWS の [data perimeter policy examples](https://github.com/aws-samples/data-perimeter-policy-examples)：`ecr.api` と Amazon S3 のポリシーの例と、Amazon ECR のアカウントがレイヤーのために署名する URL。

`tests/` のテストは、AWS provider のモックに対してモジュールを plan する。そのため、`make check-all` は AWS のアカウントなしでテストを実行する（`validate-terraform`）。
テストが確かめるのは、次の 3 つである。各エンドポイントが自分のポリシーを持つこと。許可するステートメントが、どれも provider のアカウントを名指すこと。ゲートウェイエンドポイントが、それ以外にはレイヤーのバケットの読み取りだけを許すこと。
モックはポリシーを JSON に書き出さないので、テストは、モジュールが書いたとおりのステートメントを読む。そのうえで、ポリシーの取り込む文書がステートメントを置き換えたり足したりしないことも確かめる。
リハーサルは、ポリシーを AWS Emulator に適用する。エミュレーターはポリシーを覚えるが、どれも強制しない（[AWS にデプロイする](../../../docs/guides/deploy.ja.md#aws-アカウントなしで確かめる)）。

入力、出力、リソースの一覧は、terraform-docs がコードから[英語版](README.md)に書き出す。コードの中の説明は英語なので、一覧は英語版だけにある。

<!-- i18n-source: README.md sha256:7356a351e3626855d0f0badbf980b834b7f42c8b7a8f1413123d6228fac513e0 -->
