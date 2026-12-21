# event-bus

EventBridge のイベントバスを作るモジュールである。すべての区切られた文脈の統合イベントは、このバスを通る（TPL-0013）。
発行側の文脈は、送信箱の中継を通して、イベントをこのバスに載せる。
受け取る側の文脈は、モジュール [event-subscription](../event-subscription/README.ja.md) で自分のルールを足す。そのため、発行側は受け取る側を知らない。

`archive_retention_days` を渡すと、モジュールはバスと同じ名前のアーカイブも作る。アーカイブはすべてのイベントをその日数だけ持ち、人がイベントをルールへ再生できるようにする（TPL-0035、[イベントを送り直す](../../../docs/guides/redeliver-events.ja.md)）。
EventBridge は、アーカイブのためにルール `Events-Archive-<name>` をバスに足す。このルールは再生したイベントを除くので、再生でイベントが二度アーカイブされることはない。AWS が管理するルールなので、アラームのリハーサルはこのルールを調べない。
アーカイブは、バスと同じく、AWS が所有するキーで暗号化される。イベントは個人データを含むので、モジュールは 0 日を拒む。EventBridge は 0 日を無期限と読むからである。
AWS 上の環境は、この日数を `env.hcl` の `event_archive_retention_days` から得る。手元の環境は日数を渡さないので、アーカイブを持たない。

`tests/` のテストは、AWS provider のモックに対してモジュールを plan する（`validate-terraform`）。

手元の環境は、このモジュールを AWS Emulator に適用する（`infra/local/`）。AWS 上の環境も同じモジュールを使う。モジュール [platform](../platform/README.ja.md) が、このモジュールを呼ぶ（TPL-0015）。

入力、出力、リソースの一覧は、terraform-docs がコードから[英語版](README.md)に書き出す。コードの中の説明は英語なので、一覧は英語版だけにある。

<!-- i18n-source: README.md sha256:44795845f41d91737ffd6c05f7561fbb9ac9e05a921c02f3046605ef43a3252e -->
