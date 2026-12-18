# problem の一覧

リクエストが失敗すると、このリポジトリの API は RFC 9457 の形式の problem（`application/problem+json`）を返す。
problem の `type` は URI であり、このディレクトリのページを指す。
ページには、その problem の意味と、クライアントにできる対処を書く。

どの problem も、リクエストのトレースの ID をメンバー `trace_id` に持つ。小文字の16進数32文字で、たとえば `4bf92f3577b34da6a3ce929d0e0e4736` である。
サービスがそのリクエストについて書いたログの行は、どれもフィールド `trace_id` に同じ ID を持つ（TPL-0035）。
problem を知らせる人はこの ID を添え、サービスの運用者はこの ID でリクエストを探す。

コードが返しうる problem は、種類ごとのページを必ずここに持つ。ページが欠けていると、テストが失敗する（TPL-0008）。

<!-- i18n-source: README.md sha256:5be33d18818027f4eed7264470df924daf61e0bd0db8cdda3c3732257f1383a4 -->
