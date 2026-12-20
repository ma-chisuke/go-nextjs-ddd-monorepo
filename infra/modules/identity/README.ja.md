# identity

1 つの環境の OpenID Connect のプロバイダーを作るモジュールである（TPL-0030）。マネージドログインを持つ Amazon Cognito のユーザープールを、Amazon Cognito のプレフィックスドメインに置き、その中に Web サーバーのクライアントを作る。

| リソース | 何か |
|---|---|
| ユーザープール `<environment>-identity` | サインインする人を持つ。マネージドログインが要るプラン Essentials を使う。`deletion_protection` が true のときは、削除を拒む |
| ドメイン `<domain_prefix>.auth.<Region>.amazoncognito.com` | マネージドログインが画面を出す場所。サインイン、登録、アドレスの確認、パスワードを忘れたときの画面を出す |
| クライアント `web` | Web サーバーのクライアント。公開クライアントで、シークレットを持たず、認可コードフローを使う |
| クライアントのスタイル | Amazon Cognito のスタイル。マネージドログインは、スタイルのないクライアントには画面を出さない。Amazon Cognito は、API で作ったクライアントにスタイルを付けない |
| `groups` の項目ごとのグループ | `staff` のような役割 |

## 人がすること

- 人は、マネージドログインの画面で、メールアドレスとパスワードで登録する。アドレスは、Amazon Cognito がそこに送るコードで確認する。サインインでは、このアドレスを名前として使う。大文字と小文字は区別しない。
- パスワードを忘れた人は、確認済みのアドレスでコードを受け取る。
- どのグループにも入っていない人は、役割を持たない。人をグループに入れるのは運用者の手作業である（[AWS にデプロイする](../../../docs/guides/deploy.ja.md#最初の適用のあと)）。このモジュールは人を作らない。
- Amazon Cognito は、人が入っているグループを ID トークンのクレーム `cognito:groups` に並べる。どのグループにも入っていない人には、このクレームを付けない。Web サーバーは、そうした人を役割のない人として読む。人が入ったグループは、次のサインインから効く。

## Web のタスクが受け取るもの

出力 `environment_variables` は、プロバイダーを示す Web のタスクの変数を持つ。web のユニットは、これをモジュール [web](../web/README.ja.md) に渡す。

| 変数 | 値 |
|---|---|
| `OIDC_ISSUER_URL` | ユーザープールの発行者 `https://cognito-idp.<Region>.amazonaws.com/<ユーザープールの ID>`。ディスカバリー文書は、この下にある |
| `OIDC_CLIENT_ID` | クライアント `web` の ID |
| `OIDC_ROLES_CLAIM` | `cognito:groups` |
| `OIDC_SIGN_OUT_URL` | `https://<domain>/logout?client_id=<クライアントの ID>&logout_uri=<エンコードしたオリジン>`。Amazon Cognito のログアウトエンドポイントは、OpenID Connect の `post_logout_redirect_uri` の代わりに `logout_uri` を受け取る。そのため、モジュールがアドレス全体を組み立て、Web サーバーはそのアドレスへそのまま人を送る |
| `WEB_ORIGIN` | `web_origin` |

`OIDC_CLIENT_SECRET` はない。クライアントは公開クライアントであり、コードが自分のものであることは PKCE が証明する。

## クライアントが許すアドレス

クライアントが許すコールバックは、`web_origin` に `callback_path` を続けた 1 つだけである。サインアウトのあとのアドレスとして許すのも、`web_origin` そのもの 1 つだけである。
Amazon Cognito は、許したコールバックと 1 文字でも違う `redirect_uri` のサインインを拒む。そのため、Web サーバーは同じアドレスを組み立てなければならない。
Web サーバーは、このアドレスを `WEB_ORIGIN` と、`frontend/src/lib/session/cookies.ts` の `callbackPath` から組み立てる。`WEB_ORIGIN` は、モジュールが同じ入力から渡す。`callbackPath` は、ユニットが読んで `callback_path` にする。
モジュール web は、`https://<domain_name>` 以外の `WEB_ORIGIN` を拒む。これは、そのロードバランサーがサイトを提供するオリジンである。ユニットは、`web_origin` を同じドメイン名から組み立てる。

## プロバイダーへの経路

Web のタスクがユーザープールのドメインと発行者の下のエンドポイントに届くのは、インターネット越しだけである。
AWS の文書は「VPC endpoints don't accept requests for user pool domains」と述べている（[Amazon Cognito と AWS PrivateLink](https://docs.aws.amazon.com/cognito/latest/developerguide/vpc-interface-endpoints.html)）。VPC エンドポイントは、ユーザープールのドメインへの要求を受け付けない。Amazon Cognito は、ドメインのアドレスの一覧も公開していない。
そのため、非公開サブネットには NAT ゲートウェイを置き（モジュール [network](../network/README.ja.md)）、Web のタスクのグループはどのアドレスへの HTTPS も許す（モジュール [web](../web/README.ja.md#ただ-1-つの出口)）。
文脈のグループは、VPC の外のアドレスを許さない。

## メール

ユーザープールのメールは、Amazon Cognito が自分で `no-reply@verificationemail.com` から送る。送れる数には、アカウントごとに 1 日の上限がある。
これは stg と最初の試行には足りるが、製品には足りない。上限と、Amazon SES から送るために製品が変えることは、[AWS にデプロイする](../../../docs/guides/deploy.ja.md#ユーザープールのメール)が示す。

## 自分のドメイン

このモジュールは、マネージドログインを Amazon Cognito のプレフィックスドメインに置く。これにはチームの持ち物が何も要らない。
`id.example.com` のような自分のドメインを使う利用者は、モジュールを次のように変える。

1. ドメインの証明書を、ユーザープールのリージョンにかかわらず、AWS Certificate Manager の米国東部（バージニア北部）でリクエストする。ドメインは Amazon CloudFront のディストリビューションを通して提供されるからである。そのため、モジュールには `us-east-1` の provider が要る。
2. `aws_cognito_user_pool_domain` の `domain` にドメイン名全体を、`certificate_arn` に証明書を渡す。
3. `example.com` のような親ドメインに A レコードがあることを確かめる。Amazon Cognito は、親ドメインが名前解決できないカスタムドメインを拒む。
4. ホストゾーンのエイリアスレコードで、ドメインをディストリビューション（ドメインの `cloudfront_distribution`）に向ける。
5. `OIDC_SIGN_OUT_URL` を新しいドメインから組み立てる。発行者は `cognito-idp` の下のままなので、`OIDC_ISSUER_URL` は変わらない。

各手順は、[Using your own domain for managed login](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-add-custom-domain.html) が説明している。

## AWS にはまだ適用していない

`make rehearse-infra` は、このモジュールを stg の値で AWS Emulator に適用し、prd の値で plan する。
エミュレーターはユーザープールのドメインのエンドポイントを提供しないので、ユーザープールで人をサインインさせたチェックはまだない。最初の適用で確かめることの一覧は、[AWS にデプロイする](../../../docs/guides/deploy.ja.md#最初の適用で確かめること)が示す。

入力、出力、リソースの一覧は、terraform-docs がコードから[英語版](README.md)に書き出す。コードの中の説明は英語なので、一覧は英語版だけにある。

<!-- i18n-source: README.md sha256:6481a477e8028462aba878bc6f0c829b175bff744535070bd1cd215ce008e3be -->
