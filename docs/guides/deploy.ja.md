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
- タスクの料金は、vCPU とメモリの時間で決まる。データベースの料金は、キャパシティの時間で決まる。どちらも、動いているあいだだけかかる。stg は、稼働時間の外でタスクを止める。そのあいだ、データベースは一時停止する。NAT ゲートウェイ、ロードバランサー、エンドポイントの料金は、それでも同じだけかかる。計算は[稼働時間](#稼働時間)が示す。
- NAT ゲートウェイの料金は、時間と、通ったデータのギガバイト数で決まる。時間の料金は、タスクが動いていないあいだもかかる。アジアパシフィック（東京）では、パブリック IPv4 アドレスと合わせて、データの料金を除き、環境ごとに月 49 USD ほどになる。これは 2026 年 12 月の料金である（[Amazon VPC の料金](https://aws.amazon.com/vpc/pricing/)）。
- インターフェイスエンドポイントの料金は、ネットワークインターフェイスを置いたゾーンごとの時間と、通ったデータのギガバイト数で決まる。時間の料金は、タスクが動いていないあいだもかかる。アジアパシフィック（東京）では、2026 年 12 月に 1 時間 0.014 USD、1 GB 0.01 USD だった（[AWS PrivateLink の料金](https://aws.amazon.com/privatelink/pricing/)）。エンドポイント 1 つ、ゾーン 1 つあたり月 10 USD ほどになる。すべてのタスクのコレクターは、エンドポイント `xray` と `monitoring` を通してスパンとメトリクスを送る（TPL-0035）。この 2 つで、インターフェイスが 1 つずつの stg では月 20 USD ほど、3 つのゾーンに 1 つずつの prd では月 61 USD ほどが増える。
- スパンの料金はログとしてかかり、X-Ray が各サービスのロググループに書くギガバイト数で決まる（0.76 USD）。メトリクスの料金は、CloudWatch が OTLP によって受け取るギガバイト数で決まる（0.50 USD）。どちらもアジアパシフィック（東京）の 2026 年 12 月の料金である（[Amazon CloudWatch の料金](https://aws.amazon.com/cloudwatch/pricing/)）。使われていない環境でも、各プロセスは 1 分ごとにメトリクスを送る。また、Web サーバーは、ロードバランサーと ECS のヘルスチェックのたびにスパンを作る。`env.hcl` の `trace_sampling_ratio` により、stg はトレースをすべて残し、prd は 10 分の 1 を残す（[バックエンドと Web サーバーを観測する](observe.ja.md#aws-の中)）。
- アラームの料金は、従来のアラームが読むメトリクス 1 つにつき月 0.10 USD である。読むメトリクスは、5xx の割合のアラームで 4 つ、ほかのアラームで 1 つである。ただし、各サービスのタスクのアラームと、バスの各ルールが失ったイベントのアラームは、2 つずつ読む。PromQL のアラームは、1 つにつき月 0.10 USD と、読んだサンプル 100 万あたり 0.01 USD である。アカウントのアラームのメトリクスのうち、最初の 10 個は無料である。ダッシュボードは、アカウントの最初の 3 つを超えると月 3 USD で、トピックのキーは月 1 USD である。どれもアジアパシフィック（東京）の 2026 年 12 月の料金である（[Amazon CloudWatch の料金](https://aws.amazon.com/cloudwatch/pricing/)、[AWS KMS の料金](https://aws.amazon.com/kms/pricing/)）。タスクのアラームは Container Insights を読む。モジュール `platform` がこれを有効にし、その料金はそれ自身のメトリクスの分だけかかる（[アラーム](alarms.ja.md#fewer-tasks-than-wanted)）。
- バスのアーカイブの料金は、入ったイベントのギガバイト数（0.13 USD）と、月ごとに保存するギガバイト数（0.025 USD）で決まる。再生したイベントには、バスの新しいイベントと同じ料金がかかる（100 万あたり 1 USD）。アクセスログは、バケットへの配信が有料である。Amazon CloudWatch の料金表では 1 GB あたり 0.38 USD で、この機能の発表では無料である（どちらで見積もるかは、[バックエンドと Web サーバーを観測する](observe.ja.md#ロードバランサーのアクセスログ)が示す）。そのバケットには、保存する量（1 GB あたり月 0.025 USD）と、リクエスト（書き込み 1,000 回あたり 0.0047 USD）の料金がかかり、キーは月 1 USD である。どれもアジアパシフィック（東京）の 2026 年 12 月の料金である（[Amazon EventBridge の料金](https://aws.amazon.com/eventbridge/pricing/)、[Amazon S3 の料金](https://aws.amazon.com/s3/pricing/)、[AWS KMS の料金](https://aws.amazon.com/kms/pricing/)）。サンプルのイベントは 1 つ 1 KB ほどなので、100 万イベントはアーカイブで 0.14 USD ほどになる。アクセスログの 1 行は gzip の前で 1 KB ほどなので、100 万リクエストの行を 30 日保存しても 1 セントかそれ以下である。届けることの料金は、多くても 0.38 USD である。ターゲットのデッドレターキューは、空のあいだ料金がかからない。SQS の料金はリクエストにかかり、アラームはそのメトリクスを無料で読むからである。

<!-- init:remove:begin -->
サンプルでは、stg のアラームは 28 個のメトリクスを、prd のアラームは 29 個のメトリクスを読む。PromQL のアラームは、stg に 1 つ、prd に 2 つある。キーと合わせて、stg で月 3.90 USD ほど、prd で月 4.10 USD ほどになる。無料のメトリクスの分の 1 USD は、ここから引かれる。ダッシュボードは、アカウントの最初の 3 つに入るものとした。

<!-- init:remove:end -->
## アカウントを準備する

stg について 1 度、prd について 1 度行う。prd では、`stg` の代わりに環境の名前を書く。

1. **環境の値を埋める。** `infra/live/stg/env.hcl` の仮の値を置き換える。アカウント ID、リージョンとそのアベイラビリティーゾーン、サイトのドメイン名と Amazon Route 53 の公開ホストゾーンの ID、文脈が読む値（メールの送信元のアドレスなど）である。`infra/live/system.hcl` には、システムの名前とリポジトリを書く。システムの名前は、state のバケットの名前の先頭になる。
2. **メールを送る文脈があれば、メールの ID を検証する。** Amazon SES で、環境のリージョンについて、メールの送信元のドメインを検証し、本番アクセスを申請する。サンドボックスの中では、SES は検証済みのアドレスにしか送らない。
3. **state のバケットとロールを作る。** アカウントの管理者の権限を持つ認証情報で、次を実行する。

   ```sh
   make infra-bootstrap ENV=stg
   ```

   Terraform の state を置く S3 バケットを作り、続けてユニット `ci` を適用して、ロールの ARN を表示する。`github-plan` と `github-deploy` である。stg のように `env.hcl` が `smoke_test = true` とする環境では、`github-smoke` も表示する。Terraform は、適用の前に確認を求める。
4. **GitHub に伝える。** リポジトリの設定で、次を行う。
   - GitHub の環境 `stg` を作り、`main` からのデプロイだけを許可する。`prd` では、さらにレビュアーを必須にする。prd のジョブは、その人の承認を待つようになる。
   - GitHub の環境 `stg-smoke` を作り、`main` からのデプロイだけを許可する。[スモークテスト](#スモークテスト)のジョブはこの環境で動く。ロール `github-smoke` は、この環境のジョブだけを信頼する。
   - リポジトリの変数 `AWS_REGION`、`AWS_PLAN_ROLE_ARN_STG`、`AWS_DEPLOY_ROLE_ARN_STG`、`AWS_SMOKE_ROLE_ARN_STG` を設定する。prd では、`_PRD` で終わる 2 つの変数を設定する。prd にスモークテストのロールはない。これらはシークレットではない。ロールの変数を設定するまで、そのロールを使うジョブはスキップされる。prd のジョブは stg のスモークテストを必要とする。そのため、`AWS_SMOKE_ROLE_ARN_STG` を設定するまで、prd はデプロイされない。

<!-- init:remove:begin -->
見本では、`env.hcl` が、Notification のメールの送信元のアドレス `mail_from` と、それを含む ID `mail_identity` を持つ。手順2で検証するのは、`mail_identity` のドメインである。

<!-- init:remove:end -->
## デプロイする

準備が済めば、`main` へのマージでデプロイされる。ワークフロー `Deploy` は、まず `make deploy ENV=stg` を実行する。次に、stg のスモークテスト `make smoke-deployed ENV=stg`（[下](#スモークテスト)）を専用のジョブで実行する。承認のあとに `make deploy ENV=prd` を実行する。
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

### スモークテスト

サービスが安定していても、それは起動したことを示すだけで、人が使えることまでは示さない。
そこで、stg のジョブのあとに、ジョブ `smoke stg` が `make smoke-deployed ENV=stg` を実行する。このテストは、stg の公開の入口を通して、人と同じように操作する（TPL-0035、`tools/scripts/smoke-deployed.sh`）。
prd のジョブは、この 2 つのジョブを必要とする。そのため prd は、スモークテストが通るのを待ち、そのあとで人の承認を待つ。
prd ではスモークテストを実行せず、`make smoke-deployed` も prd を拒む。このテストはユーザーを作り、シナリオも人と同じようにものを作るからである。

スモークテストは、デプロイするジョブでは動かない。
このテストは、フロントエンドの依存をインストールし、ブラウザーを動かす。どちらも、このリポジトリの誰も書いていないコードである。
そのため、テストのジョブは専用の GitHub の環境 `stg-smoke` を持ち、ロール `github-smoke` としてサインインする。このロールにできるのは、ユーザープールでのユーザーの作成と削除、stg のロググループの読み取りだけである（`infra/modules/github-oidc`）。
このジョブのトークンでは、デプロイするロールを引き受けられない。そのロールは、GitHub の環境 `stg` のジョブだけを信頼するからである。
ジョブの中で、スクリプトは認証情報を AWS CLI だけに渡す。pnpm、Playwright、ブラウザーは、認証情報なしで起動する。

ロール `github-smoke` は、Terraform の state を読めない。
そこで、stg のジョブは最後に `make smoke-inputs ENV=stg` を実行する。これは、テストに要るものをユニットの出力から読む。GitHub は、それをジョブの出力としてスモークテストのジョブへ渡す。渡すのは、サイトのアドレス、ユーザープールの ID、各文脈のロググループである。どれもシークレットではない。

テストは、次のことをこの順に行う。

1. サイトのアドレス（ユニット `web` の出力 `url`）と、ユーザープール（`identity` の出力 `user_pool_id`）を受け取る。ワークフローでは stg のジョブから受け取り、手で実行するときは state から読む。
2. サイトの `/healthz` を問い合わせる。サイトが 200 で答えなければ、テストは何も作らずに失敗する。稼働時間の外では、stg はタスクを動かしていない（[下](#スモークテストを手で実行する)）。
3. スモークテストのユーザーのうち、作られてから 1 時間を超えたものを削除する。それは、途中で止まった実行が残したものである。続けて、この実行のユーザー `success+smoke-<time>-<hex>@simulator.amazonses.com` を作る。このユーザーは確認済みで、アドレスも検証済みである。パスワードは、この実行のために作った永続的なものである。ユーザーは、ユーザープールのすべてのグループに入る。シナリオがどの役割の操作もできるようにするためである。Amazon Cognito は、このユーザーにメールを送らない。
4. `frontend/e2e/` のシナリオのうち `@deployed` を付けたものを、そのユーザーとしてサイトに対して Chromium で実行する。シナリオは Amazon Cognito のマネージドログインでサインインし、そのあとは、手元のシステムに対してと同じ操作を同じページで行う。
5. ユーザーを削除する。シナリオが失敗したときも削除する。
6. シナリオが期待するメールについて、送った文脈のログがその送信を記録するまで、最大 3 分待つ。ロググループは、ユニット `contexts/<context>` の出力 `log_group_name` である。

`@deployed` を付けたシナリオがなければ、テストは手順 2 の前に通り、何も作らない。読み込めないシナリオのファイルがあれば、テストはそこで Playwright のエラーとともに失敗する。

<!-- init:remove:begin -->
見本では、タグの付いたシナリオは 1 つである。人が部屋を登録して予約し、予約を変更してから取り消して、Notification から 3 通のメールを受け取り、部屋を廃止する。そのときには予約は取り消されているので、廃止はメールを送らない。

<!-- init:remove:end -->
メールは Amazon SES のメールボックスシミュレーターへ送られる。シミュレーターはメールを受け取るが、誰もそれを読まない。アカウントがサンドボックスにあるあいだも、Amazon SES はシミュレーター宛てのメールを受け取る（[Using the mailbox simulator manually](https://docs.aws.amazon.com/ses/latest/dg/send-an-email-from-console.html)、2026-12-22 に読んだ）。
そこで、テストは送信の記録を待つ。記録とは、文脈が変更ごとに書くユースケースの行 `use case` である（TPL-0035）。この行は、メールが扱う集約の ID を `aggregate_id` に、メールの元になった事実を `fact_id` に、結果を `outcome` に持つ。
テストは、その集約について `outcome` が `succeeded` の行を事実ごとに数え、シナリオが期待するメールと同じ数を求める。ほかの集約の行は数えない。2 回届いたイベントも、1 つと数える。
3 分の計算は、`tools/scripts/infra.sh` の `mail_seconds` の上のコメントが示す。イベントの処理が 1 回失敗し、2 回目で成功しても、3 分に収まる。

#### スモークテストが失敗したとき

ジョブ `smoke stg` は手順 `make smoke-deployed` で失敗し、prd はデプロイされない。
それでも、stg は新しいバージョンで動いている。テストはデプロイの結果を読むだけで、何も元に戻さないからである。

- **まず見る**のは、その手順のログである。Playwright は、失敗したシナリオと、その中で失敗したステップ（`sign in` や `the mails` など）をエラーとともに示す。続く行 `smoke: what the page showed when the scenario failed` は、失敗した時点のページの文言と項目を示す。メールを待ちきれずに終わったときは、集約の ID と、そのメールのうちログが記録した数と、成功しなかった行を示す。それらの行は、[行の探し方](observe.ja.md#行の探し方)の `aggregate_id` のクエリで探せる。
- **ほかには何も残らない。** AWS に対しては、Playwright はトレースを記録せず、HTML のレポートも書かない。トレースは各ページの入力欄の値をすべて持ち、サインインのパスワードもそこに入るからである。ワークフローは、ランナーから何もアップロードしない（TPL-0018）。
- **そのあと**は、[A deployment failed](alarms.ja.md#a-deployment-failed) のあとと同じく、プルリクエストで原因を直すか、サイトを壊した変更を戻す。変更が原因でないサインインの失敗もある。たとえば、マネージドログインのページが `frontend/e2e/support.ts` の想定と違うときである。それは、そのファイルで直す。

パスワードは、どのログにもリポジトリのどのファイルにもない。スクリプトはランナーの上でパスワードを作り、ランナーのユーザーだけが読めるファイルに書く。AWS CLI と Playwright には、そのファイルの名前だけを渡し、最後にファイルを削除する。GitHub Actions は、ジョブのログでパスワードを伏せる。Playwright は、自分のログに何も書かない操作でパスワードを入力する。失敗したページのスナップショットは各項目の値を持つので、サインインでの失敗を報告する前に、パスワードの項目を空にする。それでもパスワードを含む Playwright のファイルがあれば、スクリプトはそれを削除し、実行を失敗させる。

#### スモークテストを手で実行する

Terraform の state を読める stg のアカウントの認証情報と、`make setup` の道具が要る。

```sh
make smoke-deployed ENV=stg
```

稼働時間の外では、stg のタスクは止まっている。そのため、テストは `/healthz` で失敗し、何も作らない。先に `make infra-start ENV=stg` で stg を起動する（[stg を手で起動または停止する](#stg-を手で起動または停止する)）。ワークフローのデプロイのあとの実行は、時刻によらず、動いている stg に対して行われる。稼働時間の外のデプロイは、タスクを起動するからである（[稼働時間の外のデプロイ](#稼働時間の外のデプロイ)）。
手で実行するときは、サイト、ユーザープール、ロググループを、テストが自分で state から読む。ロール `github-smoke` にはそれができない。そのため、人は `make infra-plan` に使う認証情報でテストを実行する。その認証情報には、[モジュールの README](../../infra/modules/github-oidc/README.ja.md) が挙げるユーザープールのアクションも要る。
ワークフローが stg をデプロイしているあいだに手で実行しても、問題は起きない。各実行が削除するのは、自分のユーザーと、作られてから 1 時間を超えたユーザーだけであり、実行中のほかの実行のユーザーは削除しない。

#### スモークテストが stg に残すもの

- **通った実行のあと：** シナリオが作り、削除しなかったもの。ユーザーは残らない。
- **失敗した実行のあと：** 失敗したステップより前にシナリオが作ったもの。ユーザーは残らない。
- **途中で止まった実行のあと**（最後まで行かずにランナーが止まったとき）：ユーザーも残る。そのユーザーは、1 時間を超えてから始まった実行が削除するまで残る。そのパスワードは、そのランナーのファイルにしかなかった。

<!-- init:remove:begin -->
見本では、実行ごとに最後の手順で部屋を廃止するので、部屋は stg の部屋の一覧から消える。廃止された部屋とその取り消された予約は残る。部屋も予約も、削除する API がないからである。名前 `E2E room-<uuid>` は、新しい部屋には付けられない。廃止の前に失敗した実行は、部屋を一覧に残す。部屋を予約したあとで失敗した実行は、翌日の予約を確定のまま残す。Notification は、ほかの記録と同じく、各メールの記録をシミュレーターのアドレスとともに残す。

<!-- init:remove:end -->
1 回の実行の費用はわずかである。Amazon Cognito の月間アクティブユーザーが 1 人増える。これは、アカウントごとに月 10,000 人までは無料で、それを超えると 1 人 0.015 USD である（[Amazon Cognito pricing](https://aws.amazon.com/cognito/pricing/)、Essentials、2026-12-22 に読んだ）。シミュレーターへのメールは、ほかのメールと同じく 1,000 通あたり 0.10 USD で課金される（[Amazon SES pricing](https://aws.amazon.com/ses/pricing/)、2026-12-22 に読んだ）。ジョブの時間は、デプロイより 5 分ほど長くなる（推論であり、最初の適用で確かめる）。

## 稼働時間

`env.hcl` の `working_hours` は、環境のサービスが動く時間を示す（TPL-0034）。
stg は、月曜から金曜の各日、東京の時刻で 08:00–20:00 にサービスを動かす。prd は `null` を持ち、サービスが常に動く。

モジュール `web` と `context-service` は、作るすべてのサービスに 3 つのものを与える（[context-service の README](../../infra/modules/context-service/README.ja.md#稼働時間)）。
Application Auto Scaling のスケーラブルターゲット 1 つと、スケジュールされたアクション 2 つである。
`<service>-stop` は、毎日、終わりの時刻でサービスの最小と最大のキャパシティを 0 にする。`<service>-start` は、`days` の各曜日の始まりの時刻に、両方をサービスの求めるタスク数へ戻す。
新しい文脈は、書き換えなしでこれらを得る。稼働時間のない環境では、どのサービスも得ない。

稼働時間の外では、次のようになる。

- どのサービスもタスクを動かさない。ターゲットがないので、ロードバランサーはすべての要求へ 503 を返す。
- データベースは一時停止する。`min_acu = 0` の Aurora は、最後の接続が閉じた 5 分後にインスタンスを一時停止する。次の接続で再開し、それにかかる時間は 15 秒ほどである。1 日を超えて止まっていたあとは、30 秒以上かかる（[Pausing for Aurora Serverless v2](https://docs.aws.amazon.com/AmazonRDS/latest/AuroraUserGuide/aurora-serverless-v2-auto-pause.html)、2026-12-21 に読んだ）。タスクの動くあいだは、その接続プールが接続を開いたままにする。そのため、データベースは、タスクの動いていないあいだだけ一時停止する。
- イベントは待つ。中継が発行する前に止まったなら、イベントは送信箱で待つ。そうでなければ、受け取る側のキューで待つ。キューは、購読の `retention_days` のあいだイベントを保つ。中継とワーカーは、始まりの時刻にそれを受け取る。
- タスクのないサービスで鳴るはずのアラームは、何も数えないか、作られない。各アラームの動きは[アラーム](alarms.ja.md#稼働時間の外)が示す。

### stg を手で起動または停止する

稼働時間の外で stg を使うときは、手元のマシンから起動する。stg のアカウントの認証情報が要る。

```sh
make infra-start ENV=stg
```

これは、稼働時間の始まりが行うことを別の時刻に行う（`tools/scripts/infra-hours.sh`）。
クラスターの各サービスについて、まずスケーラブルターゲットへ `<service>-start` のキャパシティを設定する。次に、サービスのタスク数もその数にする。
そのあと、デプロイの手順 5 と同じく、すべてのサービスが安定するまで待つ。
タスクは、次の稼働時間の終わりまで動く。終わりは、土曜と日曜も含めて毎日来る。

`make infra-stop ENV=stg` は、終わりが行うことを行う。次の始まりまで、すべてのサービスを止める。
用が済んだ土曜の朝などに使う。そうすれば、夕方までタスクが動き続けることはなく、データベースも一時停止する。
どちらのコマンドも、prd のような稼働時間のない環境を拒む。そのサービスには、戻るべきスケジュールがないからである。
また、アクションのないサービスがあると、どちらのコマンドも変更の前に止まる。その場合は、先にデプロイする。

### 稼働時間の外のデプロイ

求めるタスク数を持つのは、引き続き Terraform である。
スケーラブルターゲットは、サービスの求めるタスク数を最小と最大のキャパシティに持つ。どちらの変更も、`ignore_changes` で隠してはいない。
稼働時間の外では、終わりのアクションが、両方とサービスのタスク数を 0 にしている。
そのため、そのときの stg の plan は、各サービスと各スケーラブルターゲットについて、`env.hcl` の数へ戻す差分を示す。ほかに変更がなくても、この差分は出る。適用は、それらを元に戻す。
したがって、稼働時間の外のデプロイは、すべてのサービスを起動する。手順 5 は、昼と同じく新しいタスクを待つ。
タスクは、次の稼働時間の終わりまで動く。22:00 にマージすれば、`make infra-stop ENV=stg` で止めない限り、stg は翌日の 20:00 まで動く。
これは、AWS provider のバージョン 6.74.0 のソースからの推測である。provider は、サービスの求めるタスク数とスケーラブルターゲットのキャパシティを AWS から読み直す。そして、どちらかが変わっていれば、その変更を送る。最初の適用で確かめる（[最初の適用で確かめること](#最初の適用で確かめること)）。
稼働時間のあいだは、スケジュールと `env.hcl` が一致する。そのため、plan にこれらの差分は出ない。

`desired_count` の変更は、これまでどおりデプロイする。稼働時間のあいだは、サービスがすぐ新しい数で動く。稼働時間の外なら、デプロイがその数でサービスを起動する。適用はアクションも更新する。そのため、次の始まりの時刻にもその数を使う。
prd にはスケーラブルターゲットがない。そのため、`desired_count` の変更はこれまでどおり効く。

### 時刻とタイムゾーン

`time_zone` は、`Asia/Tokyo` のような、IANA のデータベースのゾーンの名前である。
Application Auto Scaling は、Joda-Time の対応する IANA のタイムゾーンについて、その正規の名前を受け取る。出典は [Schedule recurring scaling actions using cron expressions](https://docs.aws.amazon.com/autoscaling/application/userguide/scheduled-scaling-using-cron-expressions.html) である（2026-12-21 に読んだ）。
夏時間のあるゾーンなら、AWS が時計に合わせてアクションを動かす。ただし、切り替えで飛ばされる時刻や繰り返される時刻にアクションがどう動くかを、文書は示していない。そのため、`start` と `end` は、それらの時間帯から外す。
アクションは、その時刻から数秒以内で、1 分の精度で動く。出典は [How scheduled scaling works](https://docs.aws.amazon.com/autoscaling/application/userguide/scheduled-scaling-policy-overview.html) である（2026-12-21 に読んだ）。サービスが同じ秒に起動したり止まったりするわけではない。
稼働時間の変更では、`env.hcl` の `working_hours` を書き換えてデプロイする。適用が、その場でアクションを更新する。

### 稼働時間の有無による stg の料金

稼働時間が止める料金は、次の 2 つである。

- タスクの料金。vCPU とメモリの時間でかかる。
- データベースのキャパシティの料金。ACU の時間でかかる。

タスクの有無によらず時間か月でかかるのは、次の料金である。NAT ゲートウェイ、ロードバランサーとそのパブリック IPv4 アドレス、インターフェイスエンドポイント、アラーム。
使用量でかかる料金もある。データベースのストレージ（1 GB あたり月 0.12 USD）、データベースの大きさを超えるバックアップ（1 GB あたり月 0.023 USD）、I/O（100 万リクエストあたり 0.24 USD）である。
NAT ゲートウェイとエンドポイントを通るデータ、ロードバランサーの LCU も、使用量でかかる。ログ、スパン、メトリクスも同じである。待機中のタスクが出すログ、スパン、メトリクスも、稼働時間の外では止まる。
稼働時間がなければ、データベースは一時停止しない。タスクが接続を開いたままにするからである。
最小が 0 ACU のインスタンスについて、動いているあいだのキャパシティは文書にない。ここの計算は、Aurora Serverless v2 の最小の刻みである 0.5 ACU として数える。最初の適用でそれを確かめる（[最初の適用で確かめること](#最初の適用で確かめること)）。

料金は、アジアパシフィック（東京）の AWS の料金表から、2026-12-21 に読んだ。料金表は `https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/<service>/current/ap-northeast-1/index.json` にある。
1 か月は 730 時間である。stg の稼働時間は、1 週間の 168 時間のうち 60 時間である。月では 730 × 60 / 168 = 260.7 時間になる。

<!-- init:remove:begin -->
サンプルの stg は、5 つのタスクを動かす。各タスクは 0.25 vCPU と 0.5 GB なので、1 時間あたり 5 × (0.25 × 0.05056 + 0.5 × 0.00553) = 0.077025 USD になる。

| 料金の対象 | 単価 | 稼働時間なし（USD／月） | 稼働時間あり |
|---|---|---|---|
| Fargate の 5 つのタスク | vCPU 時間あたり 0.05056 USD、GB 時間あたり 0.00553 USD | 0.077025 × 730 = 56.23 | 0.077025 × 260.7 = 20.08 |
| 動いているあいだ 0.5 ACU のデータベース（推測） | ACU 時間あたり 0.15 USD | 0.075 × 730 = 54.75 | 0.075 × 260.7 = 19.55 |
| NAT ゲートウェイとそのパブリック IPv4 アドレス | 1 時間あたり 0.062 USD と 0.005 USD | 0.067 × 730 = 48.91 | 48.91 |
| ロードバランサー（LCU を除く） | 1 時間あたり 0.0243 USD | 0.0243 × 730 = 17.74 | 17.74 |
| ロードバランサーのパブリック IPv4 アドレス。2 つのゾーンに 1 つずつ（推測） | 1 つにつき 1 時間あたり 0.005 USD | 2 × 0.005 × 730 = 7.30 | 7.30 |
| インターフェイスエンドポイント 10 個。ネットワークインターフェイスは各 1 つ | 1 つにつき 1 時間あたり 0.014 USD | 10 × 0.014 × 730 = 102.20 | 102.20 |
| アラームとそのトピックのキー | [環境とは](#環境とは)を見る | 3.90 | 3.90 |
| 合計 | | 291.03 | 219.68 |

したがって、稼働時間は月に 71 USD ほど、請求の 4 分の 1 ほどを減らす。219.68 USD のうち 180.05 USD は、タスクの有無によらずかかる。

<!-- init:remove:end -->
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
stg の稼働時間の外では、その plan に、各サービスと各スケーラブルターゲットを元の数へ戻す差分も出る。この差分は、プルリクエストが起こしたものではない。スケジュールが起こしたものである（[稼働時間の外のデプロイ](#稼働時間の外のデプロイ)）。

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
| サービスが動く時間 | `infra/live/<environment>/env.hcl` の `working_hours`。常に動かすなら `null` | [稼働時間](#稼働時間) |
| アラームを受け取る者 | `infra/live/<environment>/env.hcl` の `alarm_subscribers` | メールの購読者は、SNS のメールから購読を確認する（[アラーム](alarms.ja.md#通知を受け取る)） |
| アラームやしきい値 | `infra/modules/monitoring`、または `infra/live/_units/monitoring.hcl` の `thresholds` | [アラーム](alarms.ja.md#しきい値を調整する) |
| アーカイブがイベントを持つ期間、またはバケットがアクセスログを持つ期間 | `infra/live/<environment>/env.hcl` の `event_archive_retention_days` か `access_log_retention_days` | アーカイブの期間は、受け取る側の最も短い保持期間以下にする（[イベントを変える](event-changes.ja.md#個人データを保存する期間を決める)）。アクセスログの期間は、障害を調べるのに要る長さを超えないようにする（[バックエンドと Web サーバーを観測する](observe.ja.md#ロードバランサーのアクセスログ)） |

## AWS アカウントなしで確かめる

3 つのチェックが、アカウントなしで環境を動かす。CI は、インフラに触れるプルリクエストのたびに、これらを実行する。

- `make validate-terraform` は、各モジュールを検証し、そのテスト（`tests/*.tftest.hcl`）を実行する。テストは、AWS provider のモックに対して plan する。
- `make validate-live` は、Terragrunt が組み立てたとおりの各ユニットで `terraform validate` を実行する。ほかのユニットの出力は、モックで置き換える（`infra/live/mocks.hcl`）。1 つの環境で、すべての環境を代表させる。どの環境も同じユニットを持つからである。Docker は要らない。
- `make rehearse-infra` は、stg のユニットを、デプロイと同じ順序で AWS Emulator へ適用する。続けて、prd のユニットをそれに対して plan する。適用できないモジュール、ほかのユニットにない出力を読むユニット、モジュールが拒む `env.hcl` の値は、ここで失敗する。そのあと、stg のタスクのセキュリティグループについて、8080 のルールをすべて `infra/callers/` と比べる。一覧が挙げるのに通すルールがない呼び出しと、どの一覧も挙げないルールがあれば、失敗する（`rehearse/callers`）。また、それらのグループのルールが VPC の外のアドレスを示していれば、失敗する。例外は、Web のタスクからプロバイダーへの HTTPS だけである（`rehearse/egress`）。さらに、stg のサービスのタスク定義が次のどれかに当たれば、失敗する（`rehearse/collector`）。OpenTelemetry のコレクターがない。コレクターが必須のコンテナでない。プロセスがコレクターの起動を待たないか、`http://127.0.0.1:4318` のコレクターに送らない。最後に、次のどれかに当たれば失敗する（`rehearse/alarms`）。stg のサービス、デッドレターキュー、ルールにアラームがない。ルールのターゲットに、デッドレターキューか再試行のポリシーがない。ターゲットのデッドレターキューに、アラームがないか、EventBridge に送信を許さないポリシーがある。アラームが `ALARM` と `OK` でアラームのトピックに通知しない。トピックが暗号化されていない。トピックかそのキーのポリシーが、CloudWatch と EventBridge を通さない。失敗したデプロイをトピックに送るルールがない。稼働時間の 2 つのスケジュールされたアクションを持たない stg のサービスでも、失敗する。稼働時間のない環境で、それを持つサービスがあっても失敗する（`rehearse/hours`）。

リハーサルはデプロイではない。エミュレーターは、Terraform が作ったものを覚えるだけで、コンテナを動かさない。そのため、リハーサルはイメージをプッシュせず、データベースも準備しない。また、3 つの入力が AWS と違う。エミュレーターは Aurora PostgreSQL をバージョン 17 までしか知らず、Amazon SES の API のエンドポイントを持たず、証明書を発行しない。証明書は、リハーサルが自分でリクエストして、ユニット `web` に渡す。
エミュレーターはセキュリティグループのルールを覚えるが、どれも強制しない。そのため、リハーサルが示すのは、ユニットがどのルールを作るかである。タスクが API に届くことや、拒まれることは示さない。
同じように、エミュレーターは各 VPC エンドポイントのポリシーを覚える。条件のアカウントはエミュレーターのアカウントになり、エンドポイントを通る要求はない。そのため、リハーサルが示すのはポリシーを適用できることであり、ポリシーが何を通すかは示さない。
エミュレーターは、ユーザープールとそのクライアントを覚えるが、ユーザープールのドメインの画面とエンドポイントを提供しない。そのため、リハーサルが示すのはユニット `identity` を適用できることであり、Amazon Cognito で人をサインインさせるチェックはない。ブラウザーのシナリオは、手元のシステムのプロバイダーで人をサインインさせる（[サービスを手元で動かす](run-locally.ja.md)）。
エミュレーターは、自分のレジストリにイメージがなければ、リハーサルのタスクをすべて止める（`CannotPullContainerError`）。そして、サーキットブレーカーがすべてのデプロイを失敗させる。そのため、リハーサルはデプロイの手順 5 を行わない。行えば、すべてのサービスで失敗するからである。代わりに、`make test-infra-steady` が、ECS の API リファレンスの形の答えで手順 5 の判定を試す。
エミュレーターは、稼働時間のスケーラブルターゲットとスケジュールされたアクションを覚える。ただし、アクションをその時刻に動かすことはない。そのため、リハーサルで分かるのは、各サービスが両方のアクションを持つことである。それらがサービスを止めたり起動したりすることは示さない。`make test-infra-hours` は、Application Auto Scaling の API リファレンスの形の答えに対して、`make infra-start` と `make infra-stop` を試す。
エミュレーターは、アラームを覚えてもどれも評価しない。トピックも覚えるが、メールは送らない。そのため、リハーサルが示すのは、各アラームがあってトピックを名指すことと、ポリシーを適用できることである。アラームが鳴ることや、通知が届くことは示さない。
エミュレーターは、各ターゲットの再試行のポリシーとデッドレターキューを覚える。バスのアーカイブと、そのために EventBridge が足すルールも覚える。アクセスログのバケットと、そのキー、ポリシー、ライフサイクル、CloudWatch Logs の配信も覚える。ロードバランサーにリクエストは届かないので、エミュレーターはアクセスログを届けない。リハーサルは、ルールが届けられないイベントを送らず、何も再生しない。エミュレーターは、種類 `chart` のウィジェットを含むダッシュボードを保存し、その種類を知らないと答える。AWS provider は、この答えをエラーとみなさない。
データベースを準備するタスクは、`make test-db-image` が確かめる。イメージをビルドし、手元の PostgreSQL に対して実行する。
エミュレーターは、X-Ray と CloudWatch の OTLP のエンドポイントを提供しない。そこで `make test-collector-image` は、コレクターのイメージをビルドし、タスクと同じように動かして、スパンとメトリクスを 1 つずつ送る。2 つのエンドポイントの代役は、次のことを確かめる。コレクターがそれぞれを決まったパスへ、gzip で圧縮した protobuf で送ること。署名がそのサービスとリージョンに対して正しいこと。スパンの要求が、ロググループとストリームを示すヘッダーを持つこと。これが示すのはコレクターが何を送るかであり、AWS がそれを受け取ることではない。
`@deployed` を付けたシナリオは、`make e2e` で手元のシステムに対して動き、2 つを除くすべてのステップを通る。除く 1 つ目はサインインで、マネージドログインではなく代役のプロバイダーで行う。2 つ目はメールで、AWS ではログの行を待つところを、手元では Mailpit が受け取る。[スモークテスト](#スモークテスト)の残りは、`make test-smoke-deployed` が AWS CLI、pnpm、curl の代役で試す。代役は、Amazon Cognito と CloudWatch Logs の API リファレンスの形で答える。試すのは、prd の拒否と、シナリオが失敗したあとでもユーザーを削除することである。途中で止まった実行が残したユーザー、パスワードを含む Playwright のファイル、メールの数え方も試す。メールの数には、ほかの集約の行を数えない。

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
- **Aurora。** エンジンのバージョンと、クラスターの再開のあいだにデータベースを準備するタスクが待つ時間。一時停止は、下の稼働時間の項目で確かめる。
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
- **スモークテスト（TPL-0035）。** まだどの実行も AWS に届いたことがない（[スモークテスト](#スモークテスト)）。
  - スクリプトで動かすブラウザーが、マネージドログインでサインインできること。ページは、`frontend/e2e/support.ts` の `signInAtManagedLogin` が読む形でなければならない。つまり、ラベルが `Email…` の項目、ラベルが `Password` の項目、ボタン `Sign in` が 1 つのページにある。永続的なパスワードを持ち、アドレスが検証済みで MFA のないユーザーには、そのあとに別のページが出ない。これらのラベルは推論である。根拠は、ユーザー名とパスワードを入力して **Sign in** を選ぶという [The login endpoint](https://docs.aws.amazon.com/cognito/latest/developerguide/login-endpoint.html) の記述である（2026-12-22 に読んだ）。ページのクラスは生成されたもので、ページを読んだチェックはない。ステップ `sign in at the managed login of Amazon Cognito` が失敗したら、ログのページのスナップショットが、ページの求めるものを示す。`frontend/e2e/support.ts` のラベルを、それに合わせて変える。ロボットでないことの証明を求めるページ（AWS WAF のものなど）は、テストを止める。AWS WAF はマネージドログインを保護できるが、モジュール `identity` は加えていない。そうしたページが出たら、[テンプレートに報告する](template-feedback.ja.md)。
  - アカウントが Amazon SES のサンドボックスにあるあいだも、メールを送る文脈（見本の Notification など）がメールボックスシミュレーターへ送れること。そのワーカーのロールが送れるのは、`mail_identity` からのメールだけである。各メールの行 `use case` は `succeeded` でなければならない。`failed` の行のあとには、同じ `event_id` の行 `an event was not handled and comes again` が続き、Amazon SES のエラーを示す。シミュレーターの ID に対する `ses:SendEmail` のアクセス拒否であれば、サンドボックスが宛先も確かめている。[Controlling access to Amazon SES](https://docs.aws.amazon.com/ses/latest/dg/control-user-access.html) は、サンドボックスが一部のポリシーを妨げうるとしか書いていない。その場合は、テンプレートに報告する。
  - ジョブ `smoke stg` が、GitHub の環境 `stg-smoke` から `github-smoke` としてサインインすること。このロールで、テストのすべての呼び出しができること。アクセスのエラーは、ポリシーに足りないアクションを示す（`infra/modules/github-oidc`）。ポリシーは、アカウントのユーザープールと、名前が `/stg/` で始まるロググループを、ARN の形で指定している。それを AWS が求めるものと比べたチェックはない。
  - stg のジョブの 3 つの出力が、ジョブ `smoke stg` に届くこと。1 つでも空なら、その手順は `come together` の行を出してすぐ失敗する。GitHub は、シークレットを見つけた出力を捨てる。3 つの出力に、シークレットはない。
  - メールを待った時間。行 `smoke: waiting for the mails` から読み取り、上限の 3 分と比べる。ジョブ `smoke stg` の全体にかかった時間も記録する。このジョブの持ち時間は 20 分である（`.github/workflows/deploy.yml` の `timeout-minutes`）。
  - 稼働時間の外に手で実行すると、`make infra-start ENV=stg` を示す行とともに `/healthz` で失敗し、ユーザーを作らないこと。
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
  - 求めるタスクのないサービスについて、タスクのアラームが鳴らないこと。これは、稼働時間により毎晩確かめられる（下を見る）。stg には、中継が黙ったときのアラーム（[A silent relay](alarms.ja.md#a-silent-relay)）がない（TPL-0034）。CloudWatch の PromQL が最後のサンプルを見続ける時間は、文書に示されていない。stg ではそれを確かめられず、prd の中継が止まるまで分からない。
  - ECS が元に戻したデプロイの通知が、トピックへ届くこと。`aws events test-event-pattern` は、`stg-deployment-failed` のパターンがイベントに合うかを確かめる。メールは、stg で ECS が初めてデプロイを戻したとき確かめる。
  - ダッシュボード `stg` の種類 `chart` のウィジェット（各送信箱の経過時間と、要求の所要時間）が、PromQL の系列を示すこと。
- **稼働時間（TPL-0034）。** スケジュールされたアクションは、まだ AWS で動いたことがない。エミュレーターもアクションを動かさない（[稼働時間](#稼働時間)）。
  - 最初の適用が、ECS のための Application Auto Scaling のサービスリンクロールを作ったこと。ロール `github-deploy` はこれを作れる。`aws iam get-role --role-name AWSServiceRoleForApplicationAutoScaling_ECSService` で確かめる。
  - 終わりの時刻がすべてのサービスを止めること。平日の 20:00 のあと、次のコマンドで 2 つのことを確かめる。`<service>-stop` の活動が `Successful` であること。どのサービスも、求めるタスクと動くタスクが 0 であること。

    ```sh
    aws application-autoscaling describe-scaling-activities --service-namespace ecs \
      --resource-id service/stg/web --max-items 2 \
      --query 'ScalingActivities[].[StartTime,StatusCode,Description]' --output text
    aws ecs describe-services --cluster stg \
      --services $(aws ecs list-services --cluster stg --query serviceArns --output text) \
      --query 'services[].[serviceName,desiredCount,runningCount]' --output text
    ```

    次の平日の 08:00 のあと、同じコマンドは `<service>-start` の活動と `env.hcl` の数を示す。土曜の 20:00 にも、終わりのアクションが動く。
  - データベースが一時停止すること。終わりの数分後、インスタンスのイベントに 2 つのメッセージが出る。"Initiated pause for the DB instance."（RDS-EVENT-0370）と、"Successfully paused the DB instance."（RDS-EVENT-0372）である。始まりの時刻のあとは、次の 2 つが出る。"Initiated resume for the DB instance."（RDS-EVENT-0373）と、"Successfully resumed the DB instance."（RDS-EVENT-0374）である。メッセージの出典は [Amazon RDS event categories and event messages for Aurora](https://docs.aws.amazon.com/AmazonRDS/latest/AuroraUserGuide/USER_Events.Messages.html) である（2026-12-21 に読んだ）。"Pause was canceled for the DB instance."（RDS-EVENT-0371）は、接続が開いたまま残ったことを示す。誰がその接続を持っているのか探す。

    ```sh
    aws rds describe-events --source-type db-instance --source-identifier stg-1 --duration 1440 \
      --query 'Events[].[Date,Message]' --output text
    ```

    一時停止のあいだ、`ACUUtilization` と `ServerlessDatabaseCapacity` は 0 である。2027 年 1 月 5 日の夜のように、東京の 20:00 から 08:00 までの一夜を調べる。最初のいくつかを除き、`ACUUtilization` の各期間の最大は 0 でなければならない。

    ```sh
    aws cloudwatch get-metric-statistics --namespace AWS/RDS --metric-name ACUUtilization \
      --dimensions Name=DBInstanceIdentifier,Value=stg-1 --statistics Maximum --period 900 \
      --start-time 2027-01-05T11:00:00Z --end-time 2027-01-05T23:00:00Z --output text
    ```

    稼働日の `ServerlessDatabaseCapacity` の最小を同じコマンドで読むと、動いているインスタンスのキャパシティが分かる。[料金](#稼働時間の有無による-stg-の料金)の計算は、これを 0.5 ACU とした。
  - Container Insights がタスクのないサービスを報告すること。どの `stg-service-<service>-tasks` も、一晩 `OK` のままであること。毎晩 `ALARM` になるなら、タスクを求めないサービスの数を Container Insights が報告していない。そして、アラームはそれを違反として数えている。[テンプレートに報告する](template-feedback.ja.md)。
  - CloudWatch が `stg-web-server-errors` の式を受け取ること。この式は `IF` と `FILL` を使う。また、稼働時間の外の 503 のあいだ、このアラームが `OK` のままであること。20:00 のあとにサイトを開き、5 分より長く再読み込みする。そして、`aws cloudwatch describe-alarm-history --alarm-name stg-web-server-errors --max-records 5` を読む。
  - 20:00 のあとの plan が、各サービスと各スケーラブルターゲットについて、0 から元の数への更新だけを示すこと。`make infra-plan ENV=stg` で確かめる。次に、20:00 のあとのデプロイで、すべてのサービスが起動すること。そして、手順 5 がタスクを待ち、通ること。[稼働時間の外のデプロイ](#稼働時間の外のデプロイ)の推測どおりかを確かめる。
  - 進行中のデプロイに終わりの時刻が来たときの動き。Application Auto Scaling は「Amazon ECS のデプロイが進行中のあいだ、スケールインの処理を止める」。出典は [Automatically scale your Amazon ECS service](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-auto-scaling.html) である（2026-12-21 に読んだ）。そのとき終わりのアクションの扱いは、文書に書かれていない。デプロイの完了を待つのか、次の終わりまで失われるのかは分からない。20:00 をまたいだデプロイのあとは、終わりのときと同じコマンドで、各サービスの数が分かる。まだタスクを動かしているサービスは、`make infra-stop ENV=stg` で止めない限り、次の終わりまで動く。

<!-- i18n-source: deploy.md sha256:c0f4fc28bc5d4a881be0a491f59435be0be55bbf01ad60fa405594cea8b81693 -->
