# platform

1 つの環境のすべてのサービスが共有するものを作るモジュールである（TPL-0014、TPL-0015）。ECS クラスター、サービスが互いを見つけるための名前空間、統合イベントのイベントバスとそのアーカイブ、すべてのタスクが加わるセキュリティグループを作る。

| リソース | 名前 | 用途 |
|---|---|---|
| ECS クラスター | `<environment>` | 環境のすべてのサービス。Fargate で動く |
| AWS Cloud Map の HTTP 名前空間 | `<environment>` | サービスが ECS Service Connect で互いを呼ぶときの名前 |
| EventBridge のイベントバス | `event_bus_name`（既定は `contexts`） | すべての文脈の統合イベント（TPL-0013）。モジュール [event-bus](../event-bus/README.md) で作る |
| EventBridge のアーカイブ | バスの名前 | バスのすべてのイベントを `event_archive_retention_days` のあいだ持つ。再生のため（TPL-0035） |
| セキュリティグループ | `<environment>-services` | すべてのサービスのすべてのタスク |

## 文脈が別の文脈を呼ぶ方法

文脈の API は非公開で、その前にロードバランサーは置かない。
文脈は、別の文脈を ECS Service Connect を通じてその文脈の名前で呼ぶ。アドレスは Docker Compose の中と同じで、たとえばテンプレートの見本の文脈 Facility なら `http://facility:8080` である。
Service Connect を有効にしたサービスでは、ECS が各タスクにプロキシを足す。プロキシは環境の名前空間で名前を解決し、その文脈のタスクの 1 つに接続する。接続先はラウンドロビンで選び、再試行と受動的なヘルスチェックも行う。

セキュリティグループ `<environment>-services` が許可するのは、すべてのタスクに要る通信だけである。インターフェイスエンドポイントのセキュリティグループと、Amazon S3 のプレフィックスリストへの HTTPS である。どちらもモジュール [network](../network/README.md) の出力である。タスクは、これらを通じて AWS に届く。

このグループのルールは、どれも 8080 を指定しない。8080 は、すべてのプロセスが待ち受けるポートである。そのため、このグループに加わっても、タスクは API を呼べない。
呼び出し元が API に届くのは、呼び出し元のグループと API のグループのあいだのルールによる。このルールは、呼び出し元のユニットが作る。作るのは、その呼び出し元を `x-callers` で名指す文書を持つ API ごとである（TPL-0033）。モジュール [context-service](../context-service/README.md) と [web](../web/README.md) の入力 `calls` がこれにあたる。
クライアントのプロキシは、サーバーのプロキシにコンテナポートで接続し、コンテナポートはサーバーが待ち受けるポートと同じである。そのため、タスクのあいだの呼び出しに要るルールは、これらのルールだけである。

このグループには、アドレス範囲を指定するルールがない。そのため、非公開サブネットが NAT ゲートウェイでインターネットに通じていても、このグループに加わるだけでは、タスクは AWS のサービスを除いて VPC の外のどこにも届かない。
それより多くを許すのは、Web のタスクのグループだけである。OpenID Connect のプロバイダーへの HTTPS を許す（モジュール [web](../web/README.md)、TPL-0030）。
文脈だけが必要とする通信（データベースへの接続など）は、その文脈自身のセキュリティグループで許可する（モジュール [context-service](../context-service/README.md)）。

- クラスターでは Container Insights を有効にする。Container Insights は、書き込むメトリクスとログの分だけ課金される。stg のような環境では、`container_insights = "disabled"` で無効にできる。
- 名前空間は DNS レコードを作らない。エンドポイントは ECS が各プロキシに渡すので、その名前を解決できるのは名前空間のサービスだけである。

AWS にはまだ適用していない。AWS Emulator は、モジュール network、context-service と組み合わせたこのモジュールを受け付けたが、タスクを 1 つも起動しない。そのため、プロキシが名前を解決できることまでは確かめられていない。

`tests/` のテストは、AWS provider のモックに対してモジュールを plan する。そのため、`make check-all` は AWS のアカウントなしでテストを実行する（`validate-terraform`）。

入力、出力、リソースの一覧は、terraform-docs がコードから[英語版](README.md)に書き出す。コードの中の説明は英語なので、一覧は英語版だけにある。

<!-- i18n-source: README.md sha256:b4e1a0ebb1146111a45219bf19c8d7df72655b24dfce546997e8240fbd85ded7 -->
