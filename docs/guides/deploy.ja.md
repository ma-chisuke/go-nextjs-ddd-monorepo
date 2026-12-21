# AWS にデプロイする

このガイドでは、環境のための AWS アカウントを準備し、そこにデプロイする。そのあとにワークフローが何をするかも説明する。
背景にある決定は TPL-0014 から TPL-0018 に、全体の地図は [ARCHITECTURE.ja.md](../../ARCHITECTURE.ja.md) にある。

このテンプレートは、AWS アカウントなしで作った。
ここに書いたものはすべて、[AWS アカウントなしで確かめる](#aws-アカウントなしで確かめる)のチェックを通っている。ただし、AWS にはまだ何も適用していない。
それらのチェックでは確かめられないことは、[最初の適用で確かめること](#最初の適用で確かめること)に挙げた。

## 環境とは

stg と prd は、同じユニットを持つ 2 つの AWS アカウントである。ユニットは `infra/live/<environment>/` にある。
ユニットは、`terragrunt.hcl` のあるディレクトリである。Terraform の state を 1 つ持ち、Terragrunt が、`infra/live/_units/` の定義が名指しするモジュールで適用する。

| ユニット | モジュール | 作るもの |
|---|---|---|
| `ci` | `github-oidc` | GitHub Actions が引き受けるロール |
| `network` | `network` | VPC とそのサブネット、AWS のサービスのエンドポイント、Web のタスクのための NAT ゲートウェイ |
| `registry` | `registry` | イメージのリポジトリ |
| `database` | `database` | Aurora のクラスター、各文脈のロールのシークレット、データベースを準備するタスク |
| `platform` | `platform` | ECS のクラスター、Service Connect の名前空間、イベントバスとそのアーカイブ、サービスのセキュリティグループ |
| `keys` | `keys` | Web サーバーのセッションのシークレットと、API の各呼び出し元がトークンに署名する鍵ペア |
| `contexts/<context>` | `context-service` | 1 つの文脈のサービス、ロール、ログ、セキュリティグループ、イベントの購読とそのデッドレターキュー。その文脈が行ってよい呼び出しのルール |
| `identity` | `identity` | Amazon Cognito のユーザープール（ドメインにマネージドログインを置く）、Web サーバーのクライアント、役割ごとのグループ |
| `web` | `web` | Next.js のサーバーと、公開のロードバランサーとそのアクセスログのバケット。サーバーが行ってよい呼び出しのルール |
| `monitoring` | `monitoring` | アラーム、ダッシュボード、アラームが通知するトピック（[アラーム](alarms.ja.md)） |

- 環境ごとの違いは `infra/live/<environment>/env.hcl` にあり、ほかにはない。`terragrunt.hcl` はどれも同じファイルである。2 つのツリーが食い違うと、`make check` が失敗する（`lint-infra-live`）。
- すべての環境に共通のものは `infra/live/system.hcl` にある。システムの名前、GitHub のリポジトリ、文脈の一覧である。
- provider のバージョンは `infra/live/providers.hcl` に、そのチェックサムは `providers.lock.hcl` にある。バージョンを変えたら、`make infra-lock` を実行する。
- API を誰が呼んでよいかは、その文書の `x-callers` が決める（TPL-0033）。`web` と各文脈が呼んでよい API は、`make gen` が `infra/callers/<caller>.gen.json` に書く。呼び出し元のユニットは、そこからセキュリティグループのルールを作る。文脈の API が 8080 で受け入れるのは、呼び出し元のグループだけである。すべてのタスクが加わるサービスのグループは、VPC のエンドポイントに届き、どの API も呼べない。
- 鍵は、ユニット `keys` のシークレットであり、`env.hcl` の `key_generations` が挙げる世代ごとに 1 つある（TPL-0030）。web と文脈のユニットは、各タスクに、そのタスクが読む鍵を渡す。タスクの実行ロールが読めるのは、その鍵だけである。呼び出し元は自身の秘密鍵を、API は文書が名指す呼び出し元の公開鍵を読み、web はセッションのシークレットも読む。鍵を変えるには、[鍵を入れ替える](replace-a-key.ja.md)に従う。
- Web サーバーは、ユニット `identity` のユーザープールで人をサインインさせる。Web サーバーは公開クライアントであり、シークレットを持たず、PKCE を使う（TPL-0030）。web のユニットは、プロバイダーを示す変数を `identity` の出力から読み、タスクに渡す（[モジュールの README](../../infra/modules/identity/README.ja.md)）。Web のタスクは、`env.hcl` の `nat_gateways` が作る NAT ゲートウェイを通り、インターネット越しに Amazon Cognito へ届く。文脈のタスクは、VPC の外のどこにも届かない。
- NAT ゲートウェイの料金は、時間と、通ったデータのギガバイト数で決まる。時間の料金は、タスクが動いていないあいだもかかる。アジアパシフィック（東京）では、パブリック IPv4 アドレスと合わせて、データの料金を除き、環境ごとに月 49 USD ほどになる。これは 2026 年 12 月の料金である（[Amazon VPC の料金](https://aws.amazon.com/vpc/pricing/)）。
- インターフェイスエンドポイントの料金は、ネットワークインターフェイスを置いたゾーンごとの時間と、通ったデータのギガバイト数で決まる。時間の料金は、タスクが動いていないあいだもかかる。アジアパシフィック（東京）では、2026 年 12 月に 1 時間 0.014 USD、1 GB 0.01 USD だった（[AWS PrivateLink の料金](https://aws.amazon.com/privatelink/pricing/)）。エンドポイント 1 つ、ゾーン 1 つあたり月 10 USD ほどになる。すべてのタスクのコレクターは、エンドポイント `xray` と `monitoring` を通してスパンとメトリクスを送る（TPL-0035）。この 2 つで、インターフェイスが 1 つずつの stg では月 20 USD ほど、3 つのゾーンに 1 つずつの prd では月 61 USD ほどが増える。
- スパンの料金はログとしてかかり、X-Ray が各サービスのロググループに書くギガバイト数で決まる（0.76 USD）。メトリクスの料金は、CloudWatch が OTLP によって受け取るギガバイト数で決まる（0.50 USD）。どちらもアジアパシフィック（東京）の 2026 年 12 月の料金である（[Amazon CloudWatch の料金](https://aws.amazon.com/cloudwatch/pricing/)）。使われていない環境でも、各プロセスは 1 分ごとにメトリクスを送る。また、Web サーバーは、ロードバランサーと ECS のヘルスチェックのたびにスパンを作る。`env.hcl` の `trace_sampling_ratio` により、stg はトレースをすべて残し、prd は 10 分の 1 を残す（[バックエンドと Web サーバーを観測する](observe.ja.md#aws-の中)）。
- アラームの料金は、従来のアラームが読むメトリクス 1 つにつき月 0.10 USD である。読むメトリクスは、5xx の割合のアラームで 3 つ、ほかのアラームで 1 つである。ただし、各サービスのタスクのアラームと、バスの各ルールが失ったイベントのアラームは、2 つずつ読む。PromQL のアラームは、1 つにつき月 0.10 USD と、読んだサンプル 100 万あたり 0.01 USD である。アカウントのアラームのメトリクスのうち、最初の 10 個は無料である。ダッシュボードは、アカウントの最初の 3 つを超えると月 3 USD で、トピックのキーは月 1 USD である。どれもアジアパシフィック（東京）の 2026 年 12 月の料金である（[Amazon CloudWatch の料金](https://aws.amazon.com/cloudwatch/pricing/)、[AWS KMS の料金](https://aws.amazon.com/kms/pricing/)）。タスクのアラームは Container Insights を読む。モジュール `platform` がこれを有効にし、その料金はそれ自身のメトリクスの分だけかかる（[アラーム](alarms.ja.md#fewer-tasks-than-wanted)）。
- バスのアーカイブの料金は、入ったイベントのギガバイト数（0.13 USD）と、月ごとに保存するギガバイト数（0.025 USD）で決まる。再生したイベントには、バスの新しいイベントと同じ料金がかかる（100 万あたり 1 USD）。アクセスログは、バケットへの配信が有料である。Amazon CloudWatch の料金表では 1 GB あたり 0.38 USD で、この機能の発表では無料である（どちらで見積もるかは、[バックエンドと Web サーバーを観測する](observe.ja.md#ロードバランサーのアクセスログ)が示す）。そのバケットには、保存する量（1 GB あたり月 0.025 USD）と、リクエスト（書き込み 1,000 回あたり 0.0047 USD）の料金がかかり、キーは月 1 USD である。どれもアジアパシフィック（東京）の 2026 年 12 月の料金である（[Amazon EventBridge の料金](https://aws.amazon.com/eventbridge/pricing/)、[Amazon S3 の料金](https://aws.amazon.com/s3/pricing/)、[AWS KMS の料金](https://aws.amazon.com/kms/pricing/)）。サンプルのイベントは 1 つ 1 KB ほどなので、100 万イベントはアーカイブで 0.14 USD ほどになる。アクセスログの 1 行は gzip の前で 1 KB ほどなので、100 万リクエストの行を 30 日保存しても 1 セントかそれ以下である。届けることの料金は、多くても 0.38 USD である。ターゲットのデッドレターキューは、空のあいだ料金がかからない。SQS の料金はリクエストにかかり、アラームはそのメトリクスを無料で読むからである。

<!-- init:remove:begin -->
サンプルでは、stg のアラームは 27 個のメトリクスを、prd のアラームは 28 個のメトリクスを読み、どちらにも PromQL のアラームが 2 つある。キーと合わせて、stg で月 3.90 USD ほど、prd で月 4.00 USD ほどになる。無料のメトリクスの分の 1 USD は、ここから引かれる。ダッシュボードは、アカウントの最初の 3 つに入るものとした。

<!-- init:remove:end -->
## アカウントを準備する

stg について 1 度、prd について 1 度行う。prd では、`stg` の代わりに環境の名前を書く。

1. **環境の値を埋める。** `infra/live/stg/env.hcl` の仮の値を置き換える。アカウント ID、リージョンとそのアベイラビリティーゾーン、サイトのドメイン名と Amazon Route 53 の公開ホストゾーンの ID、文脈が読む値（メールの送信元のアドレスなど）である。`infra/live/system.hcl` には、システムの名前とリポジトリを書く。システムの名前は、state のバケットの名前の先頭になる。
2. **メールを送る文脈があれば、メールの ID を検証する。** Amazon SES で、環境のリージョンについて、メールの送信元のドメインを検証し、本番アクセスを申請する。サンドボックスの中では、SES は検証済みのアドレスにしか送らない。
3. **state のバケットとロールを作る。** アカウントの管理者の権限を持つ認証情報で、次を実行する。

   ```sh
   make infra-bootstrap ENV=stg
   ```

   Terraform の state を置く S3 バケットを作り、続けてユニット `ci` を適用して、2 つのロール `github-plan` と `github-deploy` の ARN を表示する。Terraform は、適用の前に確認を求める。
4. **GitHub に伝える。** リポジトリの設定で、次を行う。
   - GitHub の環境 `stg` を作り、`main` からのデプロイだけを許可する。`prd` では、さらにレビュアーを必須にする。prd のジョブは、その人の承認を待つようになる。
   - リポジトリの変数 `AWS_REGION`、`AWS_PLAN_ROLE_ARN_STG`、`AWS_DEPLOY_ROLE_ARN_STG` を設定する（prd では、`_PRD` で終わる 2 つの変数）。これらはシークレットではない。ロールの変数を設定するまで、そのロールを使うジョブはスキップされる。

<!-- init:remove:begin -->
見本では、`env.hcl` が、Notification のメールの送信元のアドレス `mail_from` と、それを含む ID `mail_identity` を持つ。手順2で検証するのは、`mail_identity` のドメインである。

<!-- init:remove:end -->
## デプロイする

準備が済めば、`main` へのマージでデプロイされる。ワークフロー `Deploy` が `make deploy ENV=stg` を実行し、承認のあとに `make deploy ENV=prd` を実行する。
stg の最初のデプロイは、手元のマシンから実行してもよい。Docker と、そのアカウントの認証情報が要る。`make deploy ENV=prd` は、ワークフローの外では実行を拒む。

デプロイは、次の 5 つをこの順に行う（`tools/scripts/infra.sh`）。

1. ユニット `registry` を適用する。続けて、レジストリにまだないタグのイメージをビルドしてプッシュする（`tools/scripts/images.sh`）。
2. ユニット `network`、`database`、`platform` を適用する。
3. データベースを準備するタスクを実行し、その終了を待つ。タスクは、`db/bootstrap.sql` を実行し、ロールのパスワードを設定し、各文脈の `schema.sql` を pgschema で適用する。手元で `make db-up` が行うことと同じである。
4. すべてのユニットを適用する。
5. 手順 4 が始めたデプロイで、すべてのサービスが安定するまで待つ。安定しないサービスがあれば失敗する（[下](#サービスが安定するのを待つ)）。

イメージのタグは、そのイメージの元になるファイルのハッシュである。
そのため、1 つの文脈を変えると、その文脈のタスク定義だけが変わる。手順 4 が再起動するのはその文脈のサービスだけで、ほかの文脈は動き続ける。
新しいタスクが正常にならないサービスは、ECS が元に戻す（デプロイのサーキットブレーカー）。

手順 3 は、手順 4 が新しいコードを起動する前に、古いコードが動いているままスキーマを変える。
そのため、スキーマの変更は、新旧どちらのコードでも動かなければならない。先に足し、削るのは後のデプロイにする（[スキーマを変える](change-a-schema.ja.md)）。

### サービスが安定するのを待つ

ユニットの適用は、ECS がサービスの新しいタスク定義を受け取った時点で終わる。新しいタスクが動き出す前である。手順 5 は、その先を待つ（TPL-0035、`tools/scripts/infra-steady.sh`）。
手順 5 は 15 秒ごとに、環境のクラスターで ECS が挙げるサービスをすべて読む。そのため、新しいユニットのサービスにも手を加えずに済む。
サービスが安定しているのは、次の 2 つがともに成り立つときである。デプロイが 1 つだけで完了しており、求める数のタスクが動いている（タスクを求めないサービスでは 0 個）。そして、適用が始まってから、元に戻されたサービスデプロイも止められたサービスデプロイもない。
ECS が元に戻したサービスは、古いタスク定義で動き、完了したデプロイを 1 つだけ持つ。これは安定したサービスと同じ見え方である。新しいデプロイの失敗を示すのはサービスデプロイだけなので、手順 5 はそれを読んでサービスを失敗とみなす。
タスク定義が変わらなかったサービスはデプロイされず、求める数のタスクが動いていれば、すぐに安定とみなされる。別の理由でタスクが足りないサービスは、足りるまで手順を待たせ、上限で手順を失敗させる。つまり、サービスが安定していないあいだは、何も変えないデプロイも失敗する。

手順 5 が待つのは最大 15 分である。これは、モジュールのデプロイのうち、成功しうる最も遅いものより長い。そうしたデプロイでは、正常なタスクが動く前に、サーキットブレーカーが 2 つのタスクの失敗を許す。
計算と、待ち時間を延ばすべき値は、`tools/scripts/infra.sh` の `steady_seconds` の上のコメントが示す。
上限の時点でまだ進行中のサービスも、手順 5 を失敗させる。ECS はそのデプロイを続ける。

安定しないサービスがあっても、手順 5 はほかのサービスをすべて確かめてから失敗する。ワークフロー `Deploy` のジョブも失敗する。
ジョブのログには、安定しないサービスごとに、`infra: <service>:` で始まる行が並ぶ。その行が示すのは、理由とデプロイの一覧、最後の 5 つのイベント、最後に止まったタスクの止まった理由である。各コンテナの終了コードか理由も示す。
最後の行は、それらのサービスを挙げ、[A deployment failed](alarms.ja.md#a-deployment-failed) を示す。そこに、何を見ればよいかが書いてある。
失敗した手順 5 は、すべてのユニットを適用したままにする。Terraform の state は新しいタスク定義を持つが、ECS が元に戻したサービスは古いタスク定義で動く。
AWS provider は、サービスのタスク定義を ECS から読み直す。そのため、そのユニットの次の plan は、サービスを新しいタスク定義へもう一度更新すると示し、次のデプロイはそれをまた起動する。これは、provider のバージョン 6.74.0 のソースと AWS Emulator からの推論であり、最初の適用で確かめる。
したがって、手で戻すものはない。プルリクエストで原因を直すか、サービスを壊した変更を戻せば、そのマージがもう一度デプロイする。

待つのはスクリプトの手順であり、各サービスの属性 `wait_for_steady_state` ではない。この属性を使うと、サービスが安定するまで、そのユニットとその後のユニットの適用が止まる。また、失敗したデプロイは適用のエラーで終わり、そのエラーはサービスデプロイの理由しか示さない。手順 5 は、すべてのサービスを確かめ、各サービスのイベントと止まったタスクを示す。

## 最初の適用のあと

環境の最初のデプロイは、ユーザープール `<environment>-identity` を作る。
そのマネージドログインのドメインは、`<system>-<environment>-<account ID>.auth.<Region>.amazoncognito.com` である。
ほかに、Web サーバーのクライアントと、役割ごとのグループを作る。役割は、`infra/live/_units/identity.hcl` の `groups` が挙げる。
人は作らないので、最初は誰も役割を持たない。最初の人には、次の手順で、手で役割を与える。

1. **登録する。** サイトを開いてサインインを選び、マネージドログインの画面で、メールアドレスとパスワードで登録する。アドレスは、Amazon Cognito がそこに送るコードで確認する。
2. **人をグループに入れる。** 環境のアカウントの認証情報で、次を実行する。

   ```sh
   pool=$(aws cognito-idp list-user-pools --max-results 60 \
     --query "UserPools[?Name=='stg-identity'].Id" --output text)
   aws cognito-idp admin-add-user-to-group --user-pool-id "$pool" \
     --username person@example.com --group-name staff
   ```

   人はメールアドレスで指定する。サインインに使う名前がメールアドレスだからである。ユーザープールの ID は、ユニット `identity` の出力 `user_pool_id` にもある。
3. **もう一度サインインする。** Amazon Cognito は、サインインのたびに、人が入っているグループを ID トークンに並べる。Web サーバーは、サインインのときの役割を、セッションが終わるまでセッションに持つ。そのため、グループは次のサインインから効く。`admin-remove-user-from-group` でグループから外したときも同じである。

役割を持つ人も、ほかの人をグループに入れることはできない。運用者が同じ方法で入れる。
ユーザープールへの変更には、ユーザープールを作り直すものがある。たとえば、人がサインインに使う属性の変更である。新しいユーザープールには人がいない。plan では、そのユーザープールが `must be replaced` と表示される。
prd のように `env.hcl` の `deletion_protection` が true の環境では、Amazon Cognito がユーザープールの削除を拒む。そのため、そうした適用は、人を失う前に失敗する。

### ユーザープールのメール

ユーザープールのメール（登録やパスワードを忘れたときのコード）は、Amazon Cognito が自分で `no-reply@verificationemail.com` から送る。
送れるのは AWS アカウントごとに 1 日 50 通までで、AWS はこの上限を引き上げない。上限は毎日 9:00 UTC に戻る（[Quotas in Amazon Cognito](https://docs.aws.amazon.com/cognito/latest/developerguide/quotas.html)）。
これは stg と最初の試行には足りるが、製品には足りない。
AWS の文書は「For typical production environments, the default email limit is below the required delivery volume」と述べている。典型的な本番環境では、既定の上限は必要な配信量に届かない（[Email settings for Amazon Cognito user pools](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-email.html)）。
製品では、メールを Amazon SES から送る。上限は、そのアカウントの Amazon SES の上限になる。

1. Amazon SES でメールのドメインかアドレスを検証し、アカウントをサンドボックスから出す。[アカウントを準備する](#アカウントを準備する)の手順 2 が文脈のために行うことと同じである。ID は、ユーザープールのリージョンに対して Amazon Cognito が許すリージョンに置く。アジアパシフィック（東京）では、東京、米国東部（バージニア北部）、米国西部（オレゴン）、欧州（アイルランド）のどれかである。
2. `infra/modules/identity/main.tf` の `aws_cognito_user_pool` に `email_configuration` を与える。`email_sending_account = "DEVELOPER"` とし、`source_arn` に ID の ARN を、`from_email_address` にアドレスを渡す。値は `env.hcl` に新しく足す。
3. 適用する。このとき Amazon Cognito は、適用の認証情報でサービスにリンクされたロールを作る。ロール `github-deploy` には、それを作る権限がある。

## プルリクエストの plan を読む

ワークフロー `Plan` は、インフラ、文脈、フロントエンド、データベースのどれかを変えるプルリクエストで、stg と prd について `make infra-plan` を実行する。
各ジョブのログは、マージがその環境の何を変えるかを、ユニットごとに示す。
ジョブは `github-plan` としてサインインする。このロールは、読めるが、変えられない。
フォークからのプルリクエストでは plan が走らない。GitHub がトークンを渡さないからである。

## 環境を変える

| 変えるもの | 編集するファイル | そのあと |
|---|---|---|
| 1 つの環境の値（データベースのキャパシティなど） | `infra/live/<environment>/env.hcl` | どの `env.hcl` も同じキーを設定する |
| ユニットが作るもの（すべての環境で） | `infra/live/_units/<unit>.hcl`、またはそのモジュール（`infra/modules/`） | モジュールを変えたら `make gen` |
| 新しい文脈のユニット | `infra/live/_units/contexts/<context>.hcl`、各環境の同じ `terragrunt.hcl`、`system.hcl` の `contexts` | [文脈を足す](add-a-context.ja.md) |
| provider のバージョン | `infra/live/providers.hcl` | `make infra-lock` |
| タスクが AWS の外で届く先 | `infra/live/<environment>/env.hcl` の `nat_gateways` と、そのタスクのセキュリティグループのルール | `infra/modules/network` の README を見る。web 以外のグループに VPC の外のアドレスを示すルールがあると、`rehearse-infra` が失敗する（`rehearse/egress`） |
| 役割 | `infra/live/_units/identity.hcl` の `groups` と、役割を名指すコード | 新しいグループには、運用者が人を入れる（[最初の適用のあと](#最初の適用のあと)） |
| サインインのドメインや、ユーザープールのメール | `infra/modules/identity` | [モジュールの README](../../infra/modules/identity/README.ja.md) と、[ユーザープールのメール](#ユーザープールのメール)を見る |
| API を呼んでよい者 | API の文書の `x-callers` と、呼び出し元のクライアント | `infra/callers/` を書く `make gen`。[別の文脈に依存する](depend-on-a-context.ja.md)を見る。それまで API を呼ばなかった呼び出し元には、すべての `env.hcl` の `key_generations.api_token` に項目が要る |
| 鍵 | `infra/live/<environment>/env.hcl` の `key_generations` | [鍵を入れ替える](replace-a-key.ja.md)。プルリクエストを 3 つ使う |
| アラームを受け取る者 | `infra/live/<environment>/env.hcl` の `alarm_subscribers` | メールの購読者は、SNS のメールから購読を確認する（[アラーム](alarms.ja.md#通知を受け取る)） |
| アラームやしきい値 | `infra/modules/monitoring`、または `infra/live/_units/monitoring.hcl` の `thresholds` | [アラーム](alarms.ja.md#しきい値を調整する) |
| アーカイブがイベントを持つ期間、またはバケットがアクセスログを持つ期間 | `infra/live/<environment>/env.hcl` の `event_archive_retention_days` か `access_log_retention_days` | アーカイブの期間は、受け取る側の最も短い保持期間以下にする（[イベントを変える](event-changes.ja.md#個人データを保存する期間を決める)）。アクセスログの期間は、障害を調べるのに要る長さを超えないようにする（[バックエンドと Web サーバーを観測する](observe.ja.md#ロードバランサーのアクセスログ)） |

## AWS アカウントなしで確かめる

3 つのチェックが、アカウントなしで環境を動かす。CI は、インフラに触れるプルリクエストのたびに、これらを実行する。

- `make validate-terraform` は、各モジュールを検証し、そのテスト（`tests/*.tftest.hcl`）を実行する。テストは、AWS provider のモックに対して plan する。
- `make validate-live` は、Terragrunt が組み立てたとおりの各ユニットで `terraform validate` を実行する。ほかのユニットの出力は、モックで置き換える（`infra/live/mocks.hcl`）。1 つの環境で、すべての環境を代表させる。どの環境も同じユニットを持つからである。Docker は要らない。
- `make rehearse-infra` は、stg のユニットを、デプロイと同じ順序で AWS Emulator へ適用する。続けて、prd のユニットをそれに対して plan する。適用できないモジュール、ほかのユニットにない出力を読むユニット、モジュールが拒む `env.hcl` の値は、ここで失敗する。そのあと、stg のタスクのセキュリティグループについて、8080 のルールをすべて `infra/callers/` と比べる。一覧が挙げるのに通すルールがない呼び出しと、どの一覧も挙げないルールがあれば、失敗する（`rehearse/callers`）。また、それらのグループのルールが VPC の外のアドレスを示していれば、失敗する。例外は、Web のタスクからプロバイダーへの HTTPS だけである（`rehearse/egress`）。さらに、stg のサービスのタスク定義が次のどれかに当たれば、失敗する（`rehearse/collector`）。OpenTelemetry のコレクターがない。コレクターが必須のコンテナでない。プロセスがコレクターの起動を待たないか、`http://127.0.0.1:4318` のコレクターに送らない。最後に、次のどれかに当たれば失敗する（`rehearse/alarms`）。stg のサービス、デッドレターキュー、ルールにアラームがない。ルールのターゲットに、デッドレターキューか再試行のポリシーがない。ターゲットのデッドレターキューに、アラームがないか、EventBridge に送信を許さないポリシーがある。アラームが `ALARM` と `OK` でアラームのトピックに通知しない。トピックが暗号化されていない。トピックかそのキーのポリシーが、CloudWatch と EventBridge を通さない。失敗したデプロイをトピックに送るルールがない。

リハーサルはデプロイではない。エミュレーターは、Terraform が作ったものを覚えるだけで、コンテナを動かさない。そのため、リハーサルはイメージをプッシュせず、データベースも準備しない。また、3 つの入力が AWS と違う。エミュレーターは Aurora PostgreSQL をバージョン 17 までしか知らず、Amazon SES の API のエンドポイントを持たず、証明書を発行しない。証明書は、リハーサルが自分でリクエストして、ユニット `web` に渡す。
エミュレーターはセキュリティグループのルールを覚えるが、どれも強制しない。そのため、リハーサルが示すのは、ユニットがどのルールを作るかである。タスクが API に届くことや、拒まれることは示さない。
同じように、エミュレーターは各 VPC エンドポイントのポリシーを覚える。条件のアカウントはエミュレーターのアカウントになり、エンドポイントを通る要求はない。そのため、リハーサルが示すのはポリシーを適用できることであり、ポリシーが何を通すかは示さない。
エミュレーターは、ユーザープールとそのクライアントを覚えるが、ユーザープールのドメインの画面とエンドポイントを提供しない。そのため、リハーサルが示すのはユニット `identity` を適用できることであり、Amazon Cognito で人をサインインさせるチェックはない。ブラウザーのシナリオは、手元のシステムのプロバイダーで人をサインインさせる（[サービスを手元で動かす](run-locally.ja.md)）。
エミュレーターは、自分のレジストリにイメージがなければ、リハーサルのタスクをすべて止める（`CannotPullContainerError`）。そして、サーキットブレーカーがすべてのデプロイを失敗させる。そのため、リハーサルはデプロイの手順 5 を行わない。行えば、すべてのサービスで失敗するからである。代わりに、`make test-infra-steady` が、ECS の API リファレンスの形の答えで手順 5 の判定を試す。
エミュレーターは、アラームを覚えてもどれも評価しない。トピックも覚えるが、メールは送らない。そのため、リハーサルが示すのは、各アラームがあってトピックを名指すことと、ポリシーを適用できることである。アラームが鳴ることや、通知が届くことは示さない。
エミュレーターは、各ターゲットの再試行のポリシーとデッドレターキューを覚える。バスのアーカイブと、そのために EventBridge が足すルールも覚える。アクセスログのバケットと、そのキー、ポリシー、ライフサイクル、CloudWatch Logs の配信も覚える。ロードバランサーにリクエストは届かないので、エミュレーターはアクセスログを届けない。リハーサルは、ルールが届けられないイベントを送らず、何も再生しない。エミュレーターは、種類 `chart` のウィジェットを含むダッシュボードを保存し、その種類を知らないと答える。AWS provider は、この答えをエラーとみなさない。
データベースを準備するタスクは、`make test-db-image` が確かめる。イメージをビルドし、手元の PostgreSQL に対して実行する。
エミュレーターは、X-Ray と CloudWatch の OTLP のエンドポイントを提供しない。そこで `make test-collector-image` は、コレクターのイメージをビルドし、タスクと同じように動かして、スパンとメトリクスを 1 つずつ送る。2 つのエンドポイントの代役は、次のことを確かめる。コレクターがそれぞれを決まったパスへ、gzip で圧縮した protobuf で送ること。署名がそのサービスとリージョンに対して正しいこと。スパンの要求が、ロググループとストリームを示すヘッダーを持つこと。これが示すのはコレクターが何を送るかであり、AWS がそれを受け取ることではない。

## 最初の適用で確かめること

- **エンドポイントがポリシーを受け付けること。** 初めて適用する前に、ユニット `network` の各エンドポイントのサービスがエンドポイントのポリシーを受け付けるかを、AWS へ問い合わせる。`ecs-agent` と `events` については、文書に書かれていない（[モジュールの README](../../infra/modules/network/README.ja.md)）。どの行も `True` で終わらなければならない。`False` と答えるサービスはポリシーを受け付けないので、そのエンドポイントでは TPL-0033 が成り立たない。適用する前に、[テンプレートに報告する](template-feedback.ja.md)。

  ```sh
  region=ap-northeast-1 # the Region of env.hcl
  aws ec2 describe-vpc-endpoint-services --region "$region" \
    --service-names $(printf "com.amazonaws.$region.%s " s3 ecr.api ecr.dkr logs secretsmanager ecs-agent events sqs email xray monitoring) \
    --query 'ServiceDetails[].[ServiceName,VpcEndpointPolicySupported]' --output text
  ```

- **エンドポイントのポリシーのもとでのタスクの起動（TPL-0033）。** 各サービスが起動し、動き続けること。イメージを取得したこと（`ecr.api`、`ecr.dkr`、`s3` を通したレイヤーのバケット）。シークレット（データベースのシークレットと鍵）を読んだこと（`secretsmanager`）。ロググループに、プロセスと Service Connect のプロキシの行が出ていること（`logs`）。プロキシが設定を得て（`ecs-agent`）、タスクがほかの文脈の名前（`http://<context>:8080` など）を解決できること。中継がイベントを発行し、受け取る側がそれを受け取ること。サンプルでは、さらにメールを送ること（`events`、`sqs`、`email`）。
- **Amazon Cognito でのサインイン。** Web サーバーが、NAT ゲートウェイを通して、`OIDC_ISSUER_URL` の下のディスカバリー文書を読めること。人がマネージドログインの画面で登録し、コードのメールを受け取り、サインインして、クライアントが許すコールバックでサイトに戻ること。`OIDC_SIGN_OUT_URL` でのサインアウトが Amazon Cognito のセッションも終わらせ、サイトに戻ること。そのため、次のサインインではパスワードをもう一度求められる。運用者が `staff` に入れた人が、次のサインインから、クレーム `cognito:groups` を通して役割を持つこと。
- **ただ 1 つの出口。** Web のタスクが Amazon Cognito に届くこと。非公開サブネットに NAT ゲートウェイへの経路があっても、文脈のタスクは VPC の外のアドレスに接続できないこと。エミュレーターはルールを強制しない。
- **鍵。** 人が Web サーバーにサインインできること、各 API が呼び出し元の呼び出しを受け入れること。ユニット `keys` は、コードが読む形で鍵を書く。セッションのシークレットは英数字 64 文字で、トークンの鍵は P-256 の PEM、秘密鍵は PKCS #8 である。エミュレーターはタスクを起動しないので、Terraform が書いた鍵を読んだチェックはない。
- **タスクのあいだのセキュリティグループ。** 呼び出し元が、一覧の挙げる API に、Service Connect のプロキシを通して 8080 で届くこと。文書が名指さない文脈のタスクは、接続できないこと。たとえば、Notification のワーカーは Facility を呼べない。エミュレーターはルールを強制しない。
- **拒まれた呼び出しの見え方。** エンドポイントのポリシーが拒んだ呼び出しは、エンドポイントのポリシーを名指すアクセス拒否のエラーで失敗する。形は `<principal> is not authorized to perform: <action> … because no VPC endpoint policy allows the <action> action` である。この形は、IAM ユーザーガイドの [Troubleshoot access denied error messages](https://docs.aws.amazon.com/IAM/latest/UserGuide/troubleshoot_access-denied.html) が示している。ただし、ポリシーの種類を書かないサービスもある。イメージを取得できなかったタスクや、シークレットを読めなかったタスクは停止し、`aws ecs describe-tasks` の `stoppedReason` がその理由を示す。プロセスは、エラーを自分のロググループに書く。メッセージのプリンシパルとアクションから、ポリシーが想定していない呼び出しが分かる。たとえば、アカウントの外にある AWS のプリンシパルによる呼び出しである。どのプリンシパルも通すポリシーにすると、TPL-0033 が成り立たなくなる。そうせずに、メッセージを添えて[呼び出しをテンプレートに報告する](template-feedback.ja.md)。
- **Amazon SES の API のエンドポイント。** サービス名 `email` は、Amazon SES のガイドがエンドポイントのポリシーを説明する箇所で挙げている名前である。どの環境も、まだこのエンドポイントを作っていない（[モジュールの README](../../infra/modules/network/README.ja.md)）。
- **スパンとメトリクス（TPL-0035）。** まだどの環境も送ったことがない。チェックが示すのは、コレクターが代役に何を送るかであり、AWS が何を受け取るかではない（[バックエンドと Web サーバーを観測する](observe.ja.md#aws-の中)）。
  - どのタスクもコレクターとともに起動し、ロググループのストリーム `<process>-collector/` が空のままであること。そこにある行は、X-Ray か CloudWatch が拒んだ要求を、AWS が返したステータスとメッセージとともに示す。
  - スパンが、エンドポイント `xray` を通して、ストリーム `spans/<process>` に届くこと。ページを開き、[ID からトレースを探す](observe.ja.md#id-からトレースを探す)のクエリでそのトレースを探す。タスクロールが書けるのはこれらのストリームだけで、各ストリームの ARN への `logs:PutLogEvents` を持ち、`logs:CreateLogStream` は持たない。ロールがロググループへ書けないとして X-Ray がスパンを拒んだら、まずメッセージを添えてテンプレートに報告する。ステートメント `WriteSpans` の対象をロググループへ広げるのは、そのあとにする。
  - X-Ray が `traceId` をどの形で書くか。Transaction Search も X-Ray のリソースポリシーもないまま、X-Ray のコンソールが ID からトレースのタイムラインを開けるか。
  - メトリクスが、エンドポイント `monitoring` を通して届くこと。確かめるクエリは `{"outbox.oldest_event.age", "@resource.service.name"="reservation-relay"}` である。CloudWatch のコンソールの Query Studio でこれを実行すると、1 分ごとの系列が返る。ステートメント `SendMetrics` が `cloudwatch:PutMetricData` を通すのは、要求が名前空間を名指さないときだけである。OTLP の要求は名前空間を名指さない。コレクターのログに `cloudwatch:PutMetricData` のアクセス拒否があれば、AWS が OTLP の要求にキー `cloudwatch:namespace` を設定しているということである。これはテンプレートに報告する。
  - メモリのためにコレクターが止まらないこと。コンテナが `collector.memory` を超えると、`aws ecs describe-tasks` の理由に `OutOfMemoryError` が出る。
  - 請求がスパンをどう名付けるか。取り込んだログ（`DataProcessing-Bytes`）としてだけか、X-Ray のトレースの保存（`XRay-TracesStored`、アジアパシフィック（東京）で 100 万あたり 5 USD）としてもか。自分のロググループに送ったスパンについて、X-Ray のガイドはこれを書いていない。
- **トークンのサブジェクト。** プルリクエストと GitHub の環境のサブジェクトを、ロールが期待する形で AWS が受け入れるか（[モジュールの README](../../infra/modules/github-oidc/README.ja.md)）。
- **読み取り専用のロールでの plan。** `ReadOnlyAccess` だけで、すべてのリソース、とくにシークレットのバージョンを読み直せるか。
- **Aurora。** エンジンのバージョン、0 ACU での一時停止、クラスターの再開のあいだにデータベースを準備するタスクが待つ時間。
- **リーダーとフェイルオーバー。** prd のサービスが `DATABASE_READ_URL` を持って起動すること、サービスが起動し直さずにフェイルオーバーを乗り越えること。クラスターをフェイルオーバーさせるテストはない（TPL-0032）。そこで、最初のフェイルオーバーは stg で手で行う。`infra/live/stg/env.hcl` の `database_instance_count` を 2 にして、デプロイする。API にリクエストが届いているあいだに、`aws rds failover-db-cluster --db-cluster-identifier stg` を実行する。サービスが起動し直さずにまた応答すること、書き込みが新しいライターに届くことを確かめる。そのあと 1 に戻して、もう一度デプロイする。
- **証明書。** ホストゾーンを通した検証。これを実行するチェックはない。
- **ルールが届けられないイベント（TPL-0035）。** まだどの環境もそれを残したことがない。AWS Emulator は、そのイベントをすぐに届かなかったイベントのキューへ送り、本文は封筒である。AWS は本文が何かを文書に書いていない（[イベントを送り直す](redeliver-events.ja.md#メッセージがそこにある理由を読む)）。
  1. Notification のキューに、しばらくそのルールを拒ませる。コマンドは `aws sqs set-queue-attributes --queue-url <url of notification-events> --attributes Policy=''` である。
  2. stg のサイトで部屋を予約する。中継は `ReservationConfirmed` を発行するが、ルールはそれを届けられない。`NO_PERMISSIONS` は再試行されない。
  3. 数分のうちに、`stg-queue-notification-events-undelivered-messages` が `ALARM` になり、`notification-events-undelivered` がメッセージを 1 つ持つ。それを[イベントを送り直す](redeliver-events.ja.md#メッセージがそこにある理由を読む)のとおりに読み、本文が封筒か EventBridge のイベント全体かを書き留める。イベント全体なら、ガイドとモジュールにそう書けるよう、テンプレートに報告する。
  4. stg をもう一度デプロイしてポリシーを戻す。そして、イベントをアーカイブからルール `notification-events` へ送り直す。主催者はメールを 1 通受け取る。
- **アクセスログの最初のオブジェクト。** stg のサイトのページを開く。数分のうちに、`aws s3 ls --recursive s3://stg-web-access-logs-<account>/AWSLogs/` がオブジェクトを示す。それを[バックエンドと Web サーバーを観測する](observe.ja.md#ロードバランサーのアクセスログ)のとおりに読み、フィールドとその型、オブジェクトキー、gzip を確かめる。`aws s3api get-bucket-policy` はモジュールのポリシーだけを示し、ユニット `web` の次の plan は変更を示してはならない。CloudWatch Logs は、自分のステートメントがないバケットのポリシーにそれを足し、Terraform はそれをまた取り除くからである。
- **1 つのイベントの再生。** Notification が処理したイベントを含む 1 分の時間帯を、ルール `notification-events` へ再生する（[イベントを送り直す](redeliver-events.ja.md#アーカイブから再生する)）。`describe-replay` は `COMPLETED` を示す。ワーカーはそのイベントの `fact_id` について、行 `an event was handled` をもう一度書き、主催者は 2 通目のメールを受け取らない。
- **サービスが安定するのを待つ手順（TPL-0035）。** AWS で手順 5 を行ったデプロイはまだなく、リハーサルも行わない（[サービスが安定するのを待つ](#サービスが安定するのを待つ)）。
  - 成功するデプロイが手順 5 を通ること。`make deploy` のログは `infra: every service of <cluster> is steady` で終わる。手順 5 が待った時間を、その最初の行から読み取る。ジョブにかかった時間も記録する。ジョブの持ち時間は 60 分（`.github/workflows/deploy.yml` の `timeout-minutes`）で、手順 5 はそのうち 15 分を使いうる。
  - ECS が元に戻すデプロイが手順 5 を失敗させること。ブランチで、Web サーバーのコンテナのヘルスチェックを壊す。`infra/modules/web/main.tf` で、その `command` を `["CMD-SHELL", "exit 1"]` にする。ワークフローが動いていないときに、手元のマシンから `make deploy ENV=stg` を実行する。新しいタスクは正常にならず、3 つのタスクが失敗すると、サーキットブレーカーが `web` を元に戻す。15 分以内に、手順 5 は `web` の行を示して失敗しなければならない。その行は、サービスデプロイが `ROLLBACK_SUCCESSFUL` であることと、新しいデプロイの止まったタスクとその理由を示す。これは stg で初めてのロールバックでもあるので、`stg-deployment-failed` のメールも確かめられる（下）。
  - Terraform の state が、[サービスが安定するのを待つ](#サービスが安定するのを待つ)の推論どおりに振る舞うこと。ロールバックのあと、`aws ecs describe-services --cluster stg --services web --query 'services[0].taskDefinition'` は古いタスク定義を示す。ブランチからの `make infra-plan ENV=stg` は、サービス `web` を壊れたタスク定義へもう一度更新すると示す。そのあと、手元のマシンから `main` をデプロイする。手順 5 は通らなければならない。
- **アラームとそのトピック（TPL-0035）。** まだどのアラームも誰にも通知したことがない（[アラーム](alarms.ja.md)）。
  - `alarm_subscribers` の購読者が SNS のメールを受け取り、そのリンクから手で購読を確認すること。確認のあと、`aws sns list-subscriptions-by-topic --topic-arn <arn of stg-alarms>` は、`PendingConfirmation` の代わりに購読の ARN を示す。
  - アラームが、暗号化されたトピックを通して購読者に届くこと。アラームを 1 つ、手で `ALARM` にする。CloudWatch はトピックに通知し、次の評価でアラームを戻して `OK` を通知する。両方のメールが届かなければならない。

    ```sh
    aws cloudwatch set-alarm-state --alarm-name stg-web-unhealthy-targets \
      --state-value ALARM --state-reason "A test of the topic of the alarms"
    aws cloudwatch describe-alarm-history --alarm-name stg-web-unhealthy-targets \
      --history-item-type Action --max-records 5
    ```

    履歴に失敗したアクションがあり、メールが届かないなら、トピックかそのキーのポリシーが CloudWatch に発行を許していない。メッセージを添えてテンプレートに報告する。
  - 中継がいなくなるとそのアラームが鳴り、タスクを求めないときはタスクのアラームが鳴らないこと。まず、次のコマンドで stg の中継のタスクを 0 にする。`aws ecs update-service --cluster stg --service reservation-relay --desired-count 0`。そして、`stg-outbox-reservation-relay-silent` が鳴るのを待つ。鳴るまでの時間から、CloudWatch の PromQL が最後のサンプルをいつまで見ているかが分かる。その文書は、これを示していない。`stg-service-reservation-relay-tasks` は `OK` のままでなければならない。これで、Container Insights がタスクのないサービスを報告することが分かる。そのあと数を戻すか、もう一度デプロイする。
  - ECS が元に戻したデプロイの通知が、トピックへ届くこと。`aws events test-event-pattern` は、`stg-deployment-failed` のパターンがイベントに合うかを確かめる。メールは、stg で ECS が初めてデプロイを戻したとき確かめる。
  - ダッシュボード `stg` の種類 `chart` のウィジェット（各送信箱の経過時間と、要求の所要時間）が、PromQL の系列を示すこと。

<!-- i18n-source: deploy.md sha256:ef7063225141d991002fecf3bdfb7372a89e3df8e72d4ae8f112790ee7c75258 -->
