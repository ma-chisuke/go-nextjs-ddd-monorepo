# サービスを手元で動かす

このガイドでは、手元のシステムを起動して止める。あわせて、システムの動きを見る場所を示し、その各部分をソースから動かす。
要るのは、Docker と、`make setup` で入れる道具である。

<!-- init:remove:begin -->
テンプレートの見本があれば、さらに、ブラウザーと、API を通した curl とで部屋を予約する。そして、その予約について Notification が送るメールを見る。

<!-- init:remove:end -->
## システムを起動する

```sh
make up
```

`make up` は、Docker Compose ですべてを次の順に起動する。

1. 手元のシステムのトークンの発行者の鍵ペア。このマシンで一度だけ `backend/` のコマンド `apitoken` で作り、`.cache/api-token/` に置いておく（[トークンを付けて API を呼ぶ](#トークンを付けて-api-を呼ぶ)）。
2. PostgreSQL 18。`db/bootstrap.sql` と `db/local.sql` を実行し、各文脈の `schema.sql` を適用する（`tools/scripts/db.sh up`）。
3. AWS Emulator。`infra/local/aws-emulator/Dockerfile` からビルドする（TPL-0017）。
4. イベントバス `contexts` と、イベントを受け取る各文脈のキュー（デッドレターキューとルールも含む）と、そのキューを通して動くジョブのスケジュール。Terraform が `infra/local/` からエミュレーターの中に作る（`tools/scripts/aws.sh apply`）。エミュレーターの起動後の最初の適用には、キュー1つにつき25秒ほどかかる。AWS の provider が、キューを1つ作るたびにそれだけ待つからである。変更のない適用は数秒で終わる。
5. Mailpit と、OpenID Connect プロバイダーの代役（`oidc`）と、すべての文脈のすべてのプロセスと、フロントエンド。プロセスは `backend/Dockerfile` から、フロントエンドは `frontend/Dockerfile` からビルドする。`make up` は、それぞれが正常になるまで待つ。
6. 手順3でエミュレーターが新しく起動した場合は、エミュレーターを呼ぶサービスの再起動。新しい CA を読ませるためである（[AWS Emulator が再起動したとき](#aws-emulator-が再起動したとき)）。

<!-- init:remove:begin -->
見本では、手順4が Notification と Reservation のキューと、それぞれのデッドレターキューと、Reservation のジョブ `remind-organizers` のスケジュールを作る。最初の適用には1分ほどかかる。Reservation のジョブ `summarize-usage` は方式 `task` であり、スケジュールを持たない（[ジョブを動かす](#ジョブを動かす)）。手順5のプロセスは、Facility と Reservation の API とそれぞれの中継、Reservation の受け取る側、Notification のワーカーである。受け取る側はコマンド `reservation consumer`、ワーカーはコマンド `notification` である。中継は、Facility の `facility relay` と Reservation の `reservation relay` である。

<!-- init:remove:end -->
起動には `make up` を使い、`docker compose up` だけでは起動しない。スキーマと AWS のリソースは、mise が固定した pgschema と Terraform で、ホストから適用する。中継は、自分のバスがなければ起動しない。API は、信頼する発行者の鍵がなければ起動しない。

各サービスは、ループバックアドレスでだけ待ち受ける。

| サービス | アドレス | 別のポートにする変数 |
|---|---|---|
| PostgreSQL | `127.0.0.1:15432` | `POSTGRES_PORT` |
| AWS Emulator | `https://localhost:19297` | `AWS_PORT` |
| Mailpit の Web の画面 | `http://127.0.0.1:18025` | `MAILPIT_PORT` |
| OpenID Connect プロバイダーの代役（`oidc`） | `https://oidc.localhost:18090` | `OIDC_PORT` |
| フロントエンド（`web`） | `http://127.0.0.1:13000` | `WEB_PORT` |

<!-- init:remove:begin -->
見本の API は、これらと並んで待ち受ける。

| サービス | アドレス | 別のポートにする変数 |
|---|---|---|
| Facility | `http://127.0.0.1:18081` | `FACILITY_PORT` |
| Reservation | `http://127.0.0.1:18082` | `RESERVATION_PORT` |

<!-- init:remove:end -->
文脈の API は、それぞれ自分のポートを公開する。ポートは、`compose.yaml` にあるその API のサービスが示す。中継とワーカーは、ポートを公開しない。Mailpit は、ポート 1025 の SMTP をほかのコンテナからだけ受け付ける。

公開するポートは、どれも 32768 より小さい。変数で選ぶポートも、そうするとよい。32768 以上のポートは、Linux と macOS が自分で割り当てる。外へ向かう接続にも割り当てる。そのため、PostgreSQL への接続を保っているテストが、サービスがこれから公開するポートを先に使っていることがある。そのときサービスは「address already in use」で起動に失敗する。

確認：`curl -i http://127.0.0.1:13000/healthz` が `200 OK` を返す。各 API の `/healthz` は `204 No Content` を返す。`docker compose ps` は、すべてのサービスを healthy と示す。
例外はサービス `oidc-certificate` である。これは代役の証明書を作って終了する。

<!-- init:remove:begin -->
見本では、`curl -i http://127.0.0.1:18081/healthz` と `curl -i http://127.0.0.1:18082/healthz` が、2つの API の正常性の確認である。

<!-- init:remove:end -->
## サインインする

フロントエンドのどのページも、人にまずサインインを求める（TPL-0030）。手元のシステムでの OpenID Connect のプロバイダーは代役であり、`compose.yaml` のサービス `oidc` として動く mock-oauth2-server である。この代役は、パスワードなしで、どんな名前でもサインインさせる。

1. <http://127.0.0.1:13000> を開く。フロントエンドは、ブラウザーを `https://oidc.localhost:18090` にある代役のログインページへ送る。
2. 初回は、ブラウザーが「この接続ではプライバシーが保護されません」のように警告する。代役の証明書を信頼していないからである。そのままサイトへ進む。Chrome では「詳細設定」を選び、次に「oidc.localhost にアクセスする（安全ではありません）」を選ぶ。
3. `alice@example.com` のようなメールアドレスを入れて、「Sign-in」を選ぶ。フロントエンドは開いたページを表示し、ヘッダーにそのアドレスと「Sign out」を出す。

`staff-1@example.com` のように `staff` で始まるアドレスは、役割 `staff` も持つ。代役はこれをクレーム `groups` に入れ、`OIDC_ROLES_CLAIM` がこのクレームを指す。`@` のない名前にはメールアドレスがないので、フロントエンドはそのサインインを拒む。セッションは、サインインの1時間後か、「Sign out」で終わる。

手元のシステムのフロントエンドは、代役でのシークレット `OIDC_CLIENT_SECRET` を持ち、コードと一緒に送る。AWS では、フロントエンドは Amazon Cognito の公開クライアントである。`OIDC_CLIENT_SECRET` を持たず、コードが自分のものであることは PKCE だけが証明する。PKCE は、手元でも同じように使う（[AWS にデプロイする](deploy.ja.md)）。`OIDC_SIGN_OUT_URL` があれば、AWS と同じように、フロントエンドはそこで人をサインアウトさせる。手元にはこの変数がないので、「Sign out」はブラウザーを代役のディスカバリー文書の `end_session_endpoint` へ送る。どちらの変数も、空ならフロントエンドが拒む。値を持たせないときは、変数を設定しない。

ブラウザーが警告する理由は、次のとおりである。フロントエンドが人をサインインさせるのに使うライブラリ openid-client は、プロバイダーと https でしか通信しない。そのため代役は https で応答し、その証明書はサービス `oidc-certificate` がこのマシンで作ったものである。証明書の対象は `oidc.localhost`、`localhost`、`127.0.0.1` である。フロントエンドはこの証明書を信頼する（`NODE_EXTRA_CA_CERTS`）が、ブラウザーには信頼する理由がない。ボリューム `oidc-tls` が、起動から次の起動まで（`make down` のあとも）証明書を保つ。そのためブラウザーがもう一度警告するのは、先へ進んだことをブラウザーが忘れたときか、ボリュームを消したときだけである。

フロントエンドは `localhost` ではなく `127.0.0.1` で開く。代役は、ブラウザーを `WEB_ORIGIN` が示すオリジンへ送り返す。別のアドレスで始めたサインインの Cookie は、そのオリジンには送られないので、フロントエンドは「Signing in failed」を表示する。

代役は、エンドポイントの URL を、自分に届いたアドレスから組み立てる。そのため、ブラウザーとフロントエンドは、代役に同じ名前 `oidc.localhost` で届く必要がある。フロントエンドは Compose のネットワークの別名でこの名前を引き、ブラウザーはループバックアドレスに届く。つまり、ブラウザーが `oidc.localhost` をループバックアドレスに解決できなければならない。`make e2e` のブラウザーである Chromium は、macOS でこれができる。macOS のリゾルバーが、`localhost` の下のどの名前にもループバックアドレスを答えるからである。ほかのブラウザーとシステムは確かめていない。名前が解決できないときは、`/etc/hosts` に `127.0.0.1 oidc.localhost` の行を足せば解決できる。

## トークンを付けて API を呼ぶ

API のどの操作も、誰が呼ぶかを示すトークンをヘッダー `Authorization: Bearer` に必要とする。例外は、API の文書が開いていると示す操作（`security: []`）である。ヘルスチェック `/healthz` はトークンを必要としない（TPL-0030）。フロントエンドは、呼び出しのたびに、サインインした人のトークンに署名する。curl で呼ぶときは、フロントエンドと同じく web の鍵でトークンに署名する。

```sh
make -s api-token API=<context>
```

このコマンドは、その文脈の API に宛てたトークンを表示する。トークンが示すのは、メールアドレス `someone@example.com` を持ち、役割のない人 `someone` で、1分間有効である。`PERSON=<id>` で別の人を示せる。その人のアドレスは、`EMAIL=<address>` で別のアドレスを示さない限り `<id>@example.com` になる。`ROLES=staff` で役割をカンマ区切りで与え、`LIFETIME=10m` で有効な時間を延ばせる。人のトークンは必ずアドレスを示す。どの答えも、ログのどの行も、そのアドレスを繰り返さない。リクエストのたびに新しいトークンを作る。

```sh
curl -i -H "Authorization: Bearer $(make -s api-token API=<context>)" http://127.0.0.1:<port>/<path>
```

トークンがないか、別の API に宛てたトークンであれば、答えは problem [unauthenticated](../problems/unauthenticated.ja.md) を持つ `401 Unauthorized` になる。problem は理由を示さない。理由は API のログにあり、`docker compose logs <context>` で「the request has no valid token」の行を見る。

手元のシステムの鍵は `.cache/api-token/` にある。web と、ほかの文脈の API を呼ぶ各文脈について、秘密鍵の `<issuer>.pem` と公開鍵の `<issuer>.pub.pem` がある。リポジトリのファイルは鍵を持たない。`tools/scripts/stack.sh` が鍵を一度だけ作り、環境変数でサービスに渡す。AWS の環境がシークレットを渡すのと同じ方法である。このマシンのチェックアウトはコンテナを共有し、サービスは最後に起動したチェックアウトの鍵を信頼する。別のチェックアウトで `make up` を実行したら、ここでもう一度 `make up` を実行する。そうしなければ、このチェックアウトのトークンは 401 を受け取る。

<!-- init:remove:begin -->
## ブラウザーで部屋を予約する

ブラウザーが使うサービスは、フロントエンドだけである。API を呼ぶのはフロントエンドのサーバーで、ブラウザーはそのサーバーとだけ通信する（TPL-0014）。

1. <http://127.0.0.1:13000> を開き、[サインインする](#サインインする)。アドレスは、`staff-1@example.com` のように `staff` で始まるものにする。部屋を登録するのはスタッフだけである。最初の画面は Facility の部屋の一覧である。
2. 「Register a room」を選び（画面はこれをスタッフにだけ示す）、名前・定員・利用時間・タイムゾーンを入れて部屋を登録する。続いて新しい部屋のページが開く。部屋と、そのタイムゾーンでの1日分の予約と、部屋を予約するフォームがある。
3. 「Next day」を選び、時間帯と参加人数を入れて、「Book the room」を選ぶ。予約は自分の名前で取る。フォームはそのことを、サインインに使ったアドレスとともに示す。予約についてのメールは、このアドレスに届く。続いて予約のページが開き、予約を変更するフォームと取り消すフォームがある。
4. 予約を変更し、それから取り消す。どちらのフォームも、ページが表示している予約のバージョンを送る。古くなったページ（2つ目のタブなど）からの変更にはメッセージが出て、ページは予約の今の状態を表示する。予約を変更できるのは予約を取った人だけであり、取り消せるのはその人とスタッフだけである。役割 `staff` のない別の人としてサインインすると、予約のページはどちらのフォームも示さない。
5. 部屋をもう一度予約する。それから、スタッフとして部屋のページに戻り、「Retire this room」を選び、廃止によって何が起きるかを読んでから「Retire the room」を選ぶ。部屋は最初の画面から消え、そのページは廃止された日時を示し、部屋を予約するフォームを出さない。数秒のうちに、Reservation の受け取る側が予約を取り消し、その主催者にメールが届く。

これらの変更のメールも Mailpit に届く。下の呼び出しについて[メールを見る](#メールを見る)が説明するとおりである。

## API を通して部屋を予約する

どの呼び出しも、新しいトークンを付ける（[トークンを付けて API を呼ぶ](#トークンを付けて-api-を呼ぶ)）。部屋を登録するのはスタッフの人であり、部屋を予約するのは人 `ann` である。

1. Facility に部屋を登録する。部屋を登録するのはスタッフだけなので、役割 `staff` を持つ人として呼ぶ（`ROLES=staff`）。

   ```sh
   curl -i -X POST http://127.0.0.1:18081/rooms \
     -H "Authorization: Bearer $(make -s api-token API=facility ROLES=staff)" \
     -H 'Content-Type: application/json' \
     -d '{"name":"Aoba","capacity":8,"openFrom":"09:00","openUntil":"18:00","timeZone":"Asia/Tokyo"}'
   ```

   答えは `201 Created` で、本文に部屋が、`Location` にその URL が入る。`ROLES=staff` がなければ、答えは problem [forbidden](../problems/forbidden.ja.md) を持つ `403 Forbidden` になる。部屋の ID を控える。

   ```sh
   room=<部屋の ID>
   ```

   Aoba という名前の部屋がすでにあれば、答えは problem room-name-taken を持つ `409 Conflict` になる。ほかの名前を選ぶか、`curl -H "Authorization: Bearer $(make -s api-token API=facility)" http://127.0.0.1:18081/rooms` でその部屋を探す。

2. アドレス `ann@example.com` を持つ人 `ann` として、2日後の東京の 10:00 から 11:00 まで、部屋を予約する。

   ```sh
   day=$(date -d '+2 days' +%F 2> /dev/null || date -v+2d +%F)   # GNU の date、または macOS の date
   curl -i -X POST http://127.0.0.1:18082/reservations \
     -H "Authorization: Bearer $(make -s api-token API=reservation PERSON=ann EMAIL=ann@example.com)" \
     -H 'Content-Type: application/json' \
     -H "Idempotency-Key: aoba-$day-10" \
     -d "{\"roomId\":\"$room\",\"startsAt\":\"${day}T10:00:00+09:00\",\"endsAt\":\"${day}T11:00:00+09:00\",\"attendees\":4}"
   ```

   Reservation は、自分で `reservation` として署名したトークンを付けて Facility に部屋を問い合わせ、決まりを適用して、`201 Created` で答える。本文に予約が、`Location` にその URL が、`ETag` に `"1"` が入る。Reservation は、日時を UTC で書く。予約の主催者は、トークンの人である。答えは主催者を ID で `"organizerId":"ann"` と示す。予約についてのメールはトークンのアドレスに届き、そのアドレスはどの答えにも現れない。予約の ID を控える。

   ```sh
   reservation=<予約の ID>
   ```

   同じ `Idempotency-Key` で同じリクエストをもう一度送ると、同じ予約が返り、新しい予約はできない。

3. 読んだバージョンを示して、予約を変更する。

   ```sh
   curl -i -X PATCH http://127.0.0.1:18082/reservations/$reservation \
     -H "Authorization: Bearer $(make -s api-token API=reservation PERSON=ann)" \
     -H 'Content-Type: application/json' -H 'If-Match: "1"' -d '{"attendees":6}'
   ```

   答えは `ETag: "2"` を持つ `200 OK` である。同じリクエストをもう一度送ると `412 Precondition Failed` になる。予約がもうバージョン1ではないからである。予約を変更できるのは主催者だけである。別の人のトークン（`PERSON=bob`）で送ると、リクエストがどのバージョンを示しても、答えは problem [not-the-organizer](../problems/not-the-organizer.ja.md) を持つ `403 Forbidden` になる。

4. 予約を取っていない人 `bob` として、予約を取り消す。

   ```sh
   curl -i -X POST http://127.0.0.1:18082/reservations/$reservation/cancellation \
     -H "Authorization: Bearer $(make -s api-token API=reservation PERSON=bob)" -H 'If-Match: "2"'
   ```

   答えは、problem not-the-organizer を持つ `403 Forbidden` である。予約を取り消せるのは、主催者とスタッフだからである。同じリクエストを、スタッフの人（`PERSON=sue ROLES=staff`）として送る。答えは、状態 `cancelled` と `ETag: "3"` を持つ `200 OK` である。予約の主催者は `ann` のままである。

5. Facility を止め、新しい `Idempotency-Key` で手順2の予約を繰り返す。Reservation は、problem facility-unavailable と `Retry-After: 10` を持つ `503 Service Unavailable` で答える。そのあとで、Facility をもう一度起動する。

   ```sh
   docker compose stop facility
   # 手順2の予約を、別の Idempotency-Key で送る
   docker compose start facility
   ```

<!-- init:remove:end -->
## メールを見る

手元のシステムでサービスが送るメールは Mailpit に届き、<http://127.0.0.1:18025> で見られる。

<!-- init:remove:begin -->
予約・変更・取り消しは、それぞれ Reservation の送信箱にイベントを1つ書いた。数秒のうちに、中継が各イベントをバスに発行し、Notification のルールがそれを自分のキューに送り、ワーカーが Mailpit にメールを送る。

<http://127.0.0.1:18025> を開く。`ann@example.com` 宛てのメールが、変更ごとに1通ずつ、3通ある。スタッフによる取り消しのメールも、そこに含まれる。件名は、予約のメールが `Reservation confirmed`、変更のメールが `Reservation rescheduled`、取り消しのメールが `Reservation cancelled` で始まる。手順2で繰り返した予約と、拒まれたリクエストは、メールを送っていない。

<!-- init:remove:end -->
各プロセスは、ログに1行ずつ JSON のレコードを書く。イベントを追うには、そのイベントを発行した中継と、受け取ったワーカーのログを読む。各レコードには `event_id` がある。

```sh
docker compose logs <relay> <worker>
```

<!-- init:remove:begin -->
見本では、これらは Reservation の中継と Notification のワーカーである。`docker compose logs reservation-relay notification` で読む。部屋の廃止は、Facility の中継から Reservation の受け取る側に届き、受け取る側がその部屋の予約を取り消す。取り消しのメールは、ほかのメールと同じ道をたどる。`docker compose logs facility-relay reservation-consumer` で読む。

<!-- init:remove:end -->
Mailpit はメールを一時的なファイルシステムに置くので、コンテナが止まるとメールは消える。

## キューを見る

`mise.toml` は、デプロイのために AWS のコマンドラインツール `aws` を固定している。mise が有効なシェルで（または各コマンドの前に `mise exec --` を付けて）、`tools/scripts/aws.sh` が出力する環境変数を読み込めば、`aws` をエミュレーターに向けられる。

```sh
eval "$(tools/scripts/aws.sh env)"
aws sqs list-queues
aws sqs get-queue-attributes --attribute-names ApproximateNumberOfMessages \
  --queue-url https://sqs.us-east-1.amazonaws.com/000000000000/<context>-events-dlq
aws events list-rules --event-bus-name contexts
```

この環境変数は、`AWS_ENDPOINT_URL` でエミュレーターのポートを指し、`AWS_CA_BUNDLE` で CA を指す。CA は、`make up` が `.cache/aws-emulator/ca.pem` にコピーしたものである。認証情報は仮のものを設定する。エミュレーターは署名を確かめない。エミュレーターはキューに AWS と同じ形の名前を付け（アカウントは `000000000000`）、その URL に自分のエンドポイントで答える。

文脈のワーカーが5回処理できなかったメッセージは、その文脈のデッドレターキュー `<context>-events-dlq` で待つ。ワーカーのログには、試すたびのエラーが残る。

<!-- init:remove:begin -->
見本のデッドレターキューは、`notification-events-dlq` と `reservation-events-dlq` の2つである。

<!-- init:remove:end -->
## ジョブを動かす

ジョブは、文脈の定期の処理である（TPL-0036）。AWS では、EventBridge Scheduler のスケジュールがジョブをその時刻に始める。始め方は2つの方式のどちらかである（[定期のジョブを足す](add-a-job.ja.md#方式を選ぶ)）。方式 `queue` のジョブでは、スケジュールが文脈のキューへメッセージを置き、文脈の受け取る側がジョブを動かす。方式 `task` のジョブでは、スケジュールがジョブの ECS のタスクを起動する。タスクは文脈のコマンドのモード `job <job>` を1回動かして終わる。

`make up` は、方式 `queue` のジョブのスケジュールをエミュレーターの中に作る。使うのは、AWS のユニットと同じモジュールと、同じジョブのファイル（`infra/live/_units/contexts/<context>.jobs.json`）である。エミュレーターは、各スケジュールをその時刻に呼び出す。システムが動いているあいだは、各ジョブがその時刻に動く。受け取る側が動いていない時刻の呼び出しは、キューで待つ。ジョブを、その時刻を待たずに今動かすには、次のようにする。

```sh
make job CONTEXT=<context> JOB=<job>
```

このターゲットは、ジョブのスケジュールをエミュレーターから読み、そのメッセージにある Scheduler のプレースホルダーを埋める。呼び出しが予定された時刻には、今の時刻を入れる。そして、Scheduler と同じように、メッセージを文脈のキューに置く（`tools/scripts/aws.sh job`）。受け取る側は、すぐにジョブを動かす。
同じ秒に2回動かしても、呼び出しは1つである。受け取る側は、呼び出しの事実をジョブとその時刻から作るので、受信箱が2回目を捨てる。

実行は、受け取る側のログで追う（`docker compose logs <consumer>`）。ユースケースの行は、呼び出しを示す。`event_type` は `<context>.job.<job>` で、`fact_id` は呼び出しの事実である。続く行 `the job ran` は、`job`、`scheduled_time`、同じ `fact_id` を示す。ジョブのロックがほかの実行に取られていたときは、何もしなかったことをその行に書く。その仕事は次の呼び出しが済ませる。

方式 `task` のジョブは、手元のシステムにスケジュールを持たない。AWS Emulator は ECS のタスクを動かさないからである。このジョブについて、`make job` は、compose.yaml のうち文脈の名前を持つサービスのコンテナで、ジョブのモードを動かす。`docker compose run --rm --no-deps <context> job <job>` と同じである。コンテナは文脈のイメージ（コードからビルドし直したもの）と、そのサービスの環境を持つ。ジョブの方式は、ターゲットが `<context>.jobs.json` から読む。実行の行は端末に出る。ターゲットは実行の終了状態を表示し、それが 0 でなければ失敗する。ジョブがうまく動いたか、ほかの実行がロックを持っていたときは 0、失敗したときは 1 である。1回目の直後の2回目も、また仕事をする。1回目がロックを手放しているからである。compose.yaml に自分の名前のサービスを持たない文脈（ジョブだけを持つ文脈など）は、この方法でジョブを動かすためにそのサービスが要る。

<!-- init:remove:begin -->
見本では、Reservation のジョブ `remind-organizers` が、これから30分以内に始まる確定した予約について、主催者にリマインダーを送る。次の次の15分刻みの時刻に始まる予約を作ってから（[API を通して部屋を予約する](#api-を通して部屋を予約する)）、ジョブを動かし、Reservation の受け取る側のログを読む。

```sh
make job CONTEXT=reservation JOB=remind-organizers
docker compose logs reservation-consumer
```

数秒のうちに、件名が `Reservation starts soon` で始まる主催者宛てのメールが、Mailpit に届く。もう一度動かしても、同じ開始時刻について、再びリマインダーを送ることはない。予約を変更すれば、新しい開始時刻についてリマインダーを送る。

Reservation のジョブ `summarize-usage` は方式 `task` である。このジョブは、今日より前の UTC の7日について、日ごとに各部屋の利用実績をテーブル `room_usage` に書く。ジョブを動かし、手元のシステムのデータベースでテーブルを読む。

```sh
make job CONTEXT=reservation JOB=summarize-usage
docker compose exec postgres psql --username postgres --dbname app \
  --command 'SELECT * FROM reservation.room_usage ORDER BY day, room_id'
```

実行の行は、行 `the usage of the rooms was summarized` の後の `the job ran` で終わる。前の行は、最初と最後の日と、書いた行と消した行の数を示す。それらの日の予約が変わらないあいだは、2回目の実行は何も書かず、何も消さない。予約が数えられるのは、その UTC の日が終わってからである。このガイドの予約は未来に始まるので、そうした日が過ぎるまで、テーブルは空のままである。

<!-- init:remove:end -->
## AWS Emulator が再起動したとき

AWS Emulator は状態をメモリにしか持たず、起動のたびに新しい CA を作る。そのコンテナが再起動すると、バスとキューは消え、中継とワーカーはその証明書を信頼しなくなる。中継とワーカーは、証明書やキューがないことについてのエラーをログに書き、試し直し続ける。

1. バスとキューとスケジュールを作り直し、新しい CA を `.cache/aws-emulator/ca.pem` にコピーする。

   ```sh
   make aws-apply
   ```

2. エミュレーターを呼ぶサービス、つまりその CA をマウントするサービスを再起動し、新しい CA を読ませる。

   ```sh
   docker compose restart <service>...
   ```

<!-- init:remove:begin -->
見本では、これらのサービスは `facility-relay`・`reservation-relay`・`reservation-consumer`・`notification` である。

<!-- init:remove:end -->
エミュレーターを新しく起動したときは、`make up` がこの2つの手順を行う。`docker compose restart aws` など、ほかの方法でエミュレーターが再起動したときは、手で行う。
その間、イベントは送信箱で待つので、失われない。中継は、発行できるようになった時点でそれらを発行する。
`make aws-server` は、ほかのサービスを起動せずにエミュレーターだけを起動し、その CA をコピーする。テストはこれを使い、`make test-integration`・`make smoke`・`make e2e` は動く前にエミュレーターを起動する。

`make check-all` に含まれる `make rehearse-infra` は、同じエミュレーターを別の目的に使う。stg のユニットをエミュレーターに適用し、prd のユニットをそれに対して plan する（[AWS にデプロイする](deploy.ja.md#aws-アカウントなしで確かめる)）。リハーサルはリージョン `ap-northeast-1` で動き、手元のシステムは `us-east-1` にある。キューとバスはリージョンごとに分かれているので、リハーサルは手元のシステムに手を付けない。リハーサルが作ったものは、エミュレーターが再起動するまで残る。

## API をソースから動かす

自分でビルドした API を動かすには、`go run` で手元の PostgreSQL に対して起動する。各コマンドは設定を環境変数から読む。変数の一覧は、`backend/cmd/<context>/main.go` の先頭のコメントにある。どの API も既定では `:8080` で待ち受けるので、それぞれに別のポートを与える。
`mise exec --` は、`mise.toml` で指定した Go を `PATH` に入れる。mise を有効にしたシェルでは要らない。

`make up` を実行していなければ、`make db-up` が PostgreSQL だけを起動し、スキーマを適用する。Git のワークツリーでは `make db-server` を使う。これは PostgreSQL が動いていないときだけ起動し、別のチェックアウトが起動したコンテナには手を触れない。

文脈の API は、その文脈の実行時のロールで起動する。手元のデータベースでは、ロールのパスワードはロールの名前と同じである（`db/local.sql`）。API が信頼するのは、API の文書の `x-callers` が名指す呼び出し元のトークンだけであり、ほかの発行者のトークンは信頼しない（TPL-0033）。API は、呼び出し元ごとの公開鍵を `API_TOKEN_PUBLIC_KEY_1_<CALLER>` に必要とし、それがなければ起動しない。1つの変数には鍵を1つだけ入れる。`API_TOKEN_PUBLIC_KEY_2_<CALLER>` は、鍵を入れ替える間だけ、呼び出し元の鍵をもう1つ持つ。手元のシステムは鍵を入れ替えない。web と、API を呼ぶ各文脈の鍵は `.cache/api-token/` にあり、`make up` か `make api-token` が作る。web だけが呼ぶ API なら、次のとおりである。

```sh
cd backend
DATABASE_URL='postgres://<context>_runtime:<context>_runtime@127.0.0.1:15432/app?sslmode=disable' \
API_TOKEN_PUBLIC_KEY_1_WEB="$(cat ../.cache/api-token/web.pub.pem)" \
HTTP_ADDR=127.0.0.1:8081 \
mise exec -- go run ./cmd/<context>
```

ほかの文脈の API を呼ぶ API は、その API のベース URL と、自分の秘密鍵の `API_TOKEN_SIGNING_KEY` も環境変数から読む。変数は、同じコメントにある。呼ばれる API は、呼ぶ文脈を文書の `x-callers` で名指し、その公開鍵を `API_TOKEN_PUBLIC_KEY_1_<CALLER>` で受け取る。[トークンを付けて API を呼ぶ](#トークンを付けて-api-を呼ぶ)のトークンは、これらの API に対してもそのまま使える。

中継をソースから動かすには、`tools/scripts/aws.sh` の環境変数でエミュレーターに向ける。

```sh
make aws-server aws-apply
eval "$(tools/scripts/aws.sh env)"
cd backend
DATABASE_URL='postgres://<context>_runtime:<context>_runtime@127.0.0.1:15432/app?sslmode=disable' \
EVENT_BUS_NAME=contexts \
HTTP_ADDR=127.0.0.1:8083 \
mise exec -- go run ./cmd/<context> relay
```

1つの送信箱の上で複数の中継が動けるので、この中継と `make up` の中継はイベントを分け合う。メールを送るワーカーは Mailpit に SMTP で送る必要があり、そこに届くのはコンテナだけなので、そのワーカーは `make up` で動かす。

バックエンドのどのプロセスも、`OTEL_EXPORTER_OTLP_ENDPOINT` が指すコレクターへ、トレースとメトリクスを OTLP over HTTP で送る。
自分のコレクターへ送るなら、`OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318` のように指定する。
この変数がなければ何も送らない。手元のシステムはこの状態である（TPL-0035）。
Web サーバーも同じ変数を読む（[バックエンドと Web サーバーを観測する](observe.ja.md#web-サーバー)）。

<!-- init:remove:begin -->
見本では、1つ目のターミナルで Facility を起動する。Facility の文書は web と Reservation を名指すので、両方の鍵が要る。

```sh
cd backend
DATABASE_URL='postgres://facility_runtime:facility_runtime@127.0.0.1:15432/app?sslmode=disable' \
API_TOKEN_PUBLIC_KEY_1_WEB="$(cat ../.cache/api-token/web.pub.pem)" \
API_TOKEN_PUBLIC_KEY_1_RESERVATION="$(cat ../.cache/api-token/reservation.pub.pem)" \
HTTP_ADDR=127.0.0.1:8081 \
mise exec -- go run ./cmd/facility
```

2つ目のターミナルで Reservation を起動し、Facility の場所と、呼び出しに署名する鍵を伝える。

```sh
cd backend
DATABASE_URL='postgres://reservation_runtime:reservation_runtime@127.0.0.1:15432/app?sslmode=disable' \
FACILITY_API_URL=http://127.0.0.1:8081 \
API_TOKEN_PUBLIC_KEY_1_WEB="$(cat ../.cache/api-token/web.pub.pem)" \
API_TOKEN_SIGNING_KEY="$(cat ../.cache/api-token/reservation.pem)" \
HTTP_ADDR=127.0.0.1:8082 \
mise exec -- go run ./cmd/reservation
```

[API を通して部屋を予約する](#api-を通して部屋を予約する)の呼び出しは、これらのポート `8081` と `8082` に対してもそのまま使える。`make up` の中継とワーカーが動いていれば、これらの予約のイベントも Mailpit に届く。中継は同じ送信箱を読むからである。
見本の中継は2つある。Facility の中継はロール `facility_runtime` で `go run ./cmd/facility relay` として動かす。Reservation の中継はロール `reservation_runtime` で `go run ./cmd/reservation relay` として動かす。Notification のワーカーはメールを送り、Reservation の受け取る側はエミュレーターの自分のキューを読むので、どちらも `make up` で動かす。

<!-- init:remove:end -->
## フロントエンドをソースから動かす

イメージをビルドせずにフロントエンドの変更を見るには、Next.js の開発サーバーを、手元のシステムの API に対して動かす。

```sh
make frontend-dev
```

開発サーバーは、フロントエンドを <http://127.0.0.1:3000> で配信し、ソースが変わるとページを読み込み直す。各 API は、`compose.yaml` がその API に公開するポートで呼ぶ。環境変数が別のベース URL を示していれば、そちらを呼ぶ。変数は API ごとに1つある（`make/frontend.mk`）。

開発サーバーは、手元のシステムの代役で人をサインインさせるので、代役が動いていなければならない。API に宛てたトークンには、`make up` のフロントエンドと同じく、`.cache/api-token/web.pem` にある web の鍵で署名する。サーバーは、イメージと同じく、起動するときにこれらの設定を確かめる。要るのは `SESSION_KEY_1`、`WEB_ORIGIN`、`OIDC_ISSUER_URL`、`OIDC_CLIENT_ID`、`OIDC_ROLES_CLAIM`、`API_TOKEN_SIGNING_KEY` である。`SESSION_KEY_2`、`OIDC_CLIENT_SECRET`、`OIDC_SIGN_OUT_URL` は、設定されていれば確かめる。どれかが欠けているか誤っていれば、その設定のメッセージを持つ行 `the server cannot start` を書いて終わる。`make frontend-dev` はこれらを設定する（`make/frontend.mk`）。代役には `https://127.0.0.1:18090` で届く。これはどのマシンでも解決でき、証明書の対象にも入っているアドレスである。証明書はコンテナから `.cache/oidc/ca.pem` に写して信頼する。ブラウザーはこのアドレスについても一度警告する。[サインインする](#サインインする)と同じである。

<!-- init:remove:begin -->
見本では、呼ぶ API は、[システムを起動する](#システムを起動する)の表のポートか、`FACILITY_PORT` と `RESERVATION_PORT` が示すポートにあるものである。ソースから動かした API を呼ぶには、ベース URL を設定する。`FACILITY_API_URL=http://127.0.0.1:8081 RESERVATION_API_URL=http://127.0.0.1:8082 make frontend-dev` のようにする。

<!-- init:remove:end -->
## テスト用のデータベース

`make test-integration` は、ビルドタグ `integration` の付いたテストを、同じ PostgreSQL にある専用のデータベース `app_test` で動かす。`tools/scripts/db.sh init` が、すべてのスキーマとともにこれを作る。手元のシステムはデータベース `app` を使う。そのため、動いているシステムの中継がテストの書いた送信箱のイベントを取ることはなく、テストがシステムの行に出会うこともない。

## スモークテスト、エンドツーエンドテスト、止め方

`make smoke` は、サービスが動いていなければ起動し、`backend/test/smoke/` のスモークテストを HTTP で実行する。テストは、`API_TOKEN_SIGNING_KEY` で受け取る web の鍵でトークンに署名する。スモークテストがなければ、すべてのサービスが起動して正常であることを示す。`make check-all` がこれを実行する。

`make e2e` は、同じやり方でサービスを起動し、`frontend/e2e/` のシナリオを Playwright でブラウザーに実行させる。`make check-all` はこれも実行する。ブラウザーは Chromium で、Playwright のバージョンが指すビルドを使う。シナリオのある最初の実行が、それを `.cache/ms-playwright/` にダウンロードする。`make setup` はダウンロードしない。
各シナリオは、それぞれ自分だけの人として代役でサインインする。Playwright は代役の証明書を受け入れる（`frontend/playwright.config.ts` の `ignoreHTTPSErrors`）。`frontend/e2e/sign-in.spec.ts` のシナリオは、サインインとサインアウトをし、誰も始めていないサインインへのプロバイダーの応答を開く。

```sh
make smoke
make e2e
```

2つのテストはそれぞれ、自分が起動したサービスを止め、前から動いていたサービス（`make up` のサービスなど）は残す。`make check-all` のように2つが同時に動くときは、後のテストが先のテストを待つ。

<!-- init:remove:begin -->
見本のスモークテストは、HTTP で Facility と Reservation をまたぐ予約を1件通す。そして、すべての応答を2つの API の文書と突き合わせ、その予約の3通のメールを Mailpit で待つ。続いて、まもなく始まる予約を作り、`make job` でジョブ `remind-organizers` を動かし、リマインダーを待つ。また、`make job` でジョブ `summarize-usage` を2回動かし、状態 0 と、何も書かない2回目の実行を期待する。`make e2e` の主なシナリオでは、人が部屋を登録して予約し、それを変更してから取り消し、3通のメールを受け取り、部屋を廃止する。ほかの3つのシナリオは、フォームが拒むものを送る。送るのは、予約済みの時間帯と、古くなったページからの変更と、入力していないフォームである。もう1つのシナリオは、セッションが終わったあとでフォームを送り、何も登録されないことを確かめる。部屋を廃止するシナリオは2つある。1つ目では、ほかの人が予約した部屋をスタッフが廃止する。部屋は最初の画面から消えて予約を受け付けなくなり、予約はメールとともに取り消される。廃止より前に読み込んだフォームには、画面の言葉が出る。2つ目では、もうスタッフでない人が送った廃止も、セッションが終わった後に送った廃止も、何も廃止しない。

<!-- init:remove:end -->
`make down` はすべてのコンテナを止め、PostgreSQL のデータと代役の証明書は残す。AWS Emulator の状態と Mailpit のメールは消える。PostgreSQL のデータを消すのは `make db-down` である。

## AWS Emulator を更新する

AWS Emulator のバージョンを更新する Renovate のルールはまだない（TPL-0017）。そのため、更新は `infra/local/aws-emulator/Dockerfile` を手で変えて行う。

1. Dockerfile の先頭のコメントが示す一覧で、新しいバージョンを探す。
2. `EMULATOR_VERSION` と、2つのチェックサム `EMULATOR_SHA256_ARM64` と `EMULATOR_SHA256_AMD64` を変える。各パッケージ（`aarch64` 用と `x86_64` 用）のチェックサムは、`curl --location <パッケージの URL> | shasum -a 256` で得る。パッケージの URL は、Dockerfile の `RUN` 命令にある。
3. `make up` でイメージをビルドしてエミュレーターのコンテナを作り直し、`make test-integration smoke rehearse-infra` を実行する。新しいバージョンがテンプレートの頼る動きを続けているかは、次のものでわかる。エミュレーターを呼ぶ結合テスト（`platform/awsevents` や Amazon SES へのアダプターのものなど）、スモークテスト、リハーサルである。パッケージがチェックサムや AWS の署名に合わなければ、ビルドが失敗する。

<!-- i18n-source: run-locally.md sha256:c353ad177c15e2987c6405a9777bab844e4d37845d74d7dcb052eed64f223f50 -->
