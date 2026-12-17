# event-subscription

受け取る側の文脈1つが、バス上のイベントを購読するためのモジュールである（TPL-0013）。デッドレターキューの付いた SQS のキューと、イベントを `source` と `type` で選んでそのキューに送る EventBridge のルールを作る。
ここにあるものはすべて受け取る側のものなので、受け取る側を足しても発行側は何も変わらない。

キューが受け取るのは、発行側が書いたままの CloudEvents の封筒だけである（入力パス `$.detail`）。
受け取る側が `max_receive_count` 回処理できなかったメッセージは、デッドレターキューに移る。そのため、残りのメッセージを止めることも、失われることもない。
どちらのキューも、メッセージを、最初に送られたときから数えて `retention_days` の日数だけ保存する。ただし、SQS の上限である14日を超えない。人がデッドレターキューから戻したメッセージは、SQS が日数を数え直す。

`tests/` のテストは、AWS provider のモックに対してモジュールを plan する。そのため、`make check-all` は AWS アカウントなしでこれを実行する（`validate-terraform`）。

手元の環境は、このモジュールを AWS Emulator に適用する（`infra/local/`）。AWS 上の環境も同じモジュールを使う。イベントを受け取る文脈について、モジュール [context-service](../context-service/README.ja.md) が、このモジュールを呼ぶ（TPL-0015）。

入力、出力、リソースの一覧は、terraform-docs がコードから[英語版](README.md)に書き出す。コードの中の説明は英語なので、一覧は英語版だけにある。

<!-- i18n-source: README.md sha256:b0278345d13fa4ea29db30272d081d87117832ffaf67c02c0952cae315ba9ec7 -->
