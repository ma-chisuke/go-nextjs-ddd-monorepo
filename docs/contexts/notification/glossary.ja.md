# Notification の用語集

区切られた文脈 Notification で使う言葉と、コードでそれを表す識別子の一覧である。
Notification にはドメイン層がない（TPL-0003）ので、識別子はその `app` パッケージ（`backend/internal/notification/internal/app`）のものである。
このパッケージのエクスポートされた型に行がないとき、または、このパッケージがエクスポートしていないものを行が挙げているとき、`make check` は失敗する（`lint-arch`）。

| 識別子 | 用語 | 意味 |
|---|---|---|
| `Notifier` | 通知のユースケース | Notification のユースケース。Notification が Reservation から知る予約の事実を、1つにつき1通の主催者宛てのメールにする。その事実のイベントが何回、どのバージョンで配信されても、メールは1通である。 |
| `Notifier.NotifyConfirmation` | 確定を通知する | 予約が確定したというメールを主催者に送り、受信箱に記録する。その事実のメールを前に送っていれば、何も送らない。 |
| `Notifier.NotifyCancellation` | 取り消しを通知する | 予約が取り消されたというメールを主催者に送り、受信箱に記録する。その事実のメールを前に送っていれば、何も送らない。 |
| `Booking` | 予約の内容 | Notification が知る予約の中身。予約の ID、会議室の ID、時間帯、主催者であり、Reservation のイベントが伝えるとおりである。 |
| `Booking.Organizer` | 主催者 | 会議を主催する人のメールアドレス。メールはここに届く。 |
| `Confirmation` | 確定 | 予約が、その時間帯に会議室を押さえていること。参加人数も持つ。Reservation は、会議室が予約されたときと、予約が変更されたときに、予約を確定する。 |
| `Cancellation` | 取り消し | 予約が取り消され、その時間帯の会議室が空いたこと。 |
| `Message` | メール | 1人に宛てた、プレーンテキストのメッセージ。 |
| `Message.To` | 宛先 | メールを届けるメールアドレス。予約の主催者のアドレスである。 |
| `Message.Subject` | 件名 | メールが何についてのものかを示す1行。予約の確定とその開始時刻などを書く。 |
| `Message.Body` | 本文 | メールの文面。予約に何が起きたか、予約の id、会議室の id、UTC で書いた時間帯を書く。 |
| `Mailer` | メーラー | メールをメールサーバーに渡すもの。手元の環境では SMTP で Mailpit に送り、AWS では Amazon SES を呼ぶ。 |
| `Mailer.Send` | メールを送る | メールをメールサーバーに渡す。サーバーが受け取ったときに限り、メールは送ったことになる。 |

<!-- i18n-source: glossary.md sha256:24f7b299384e405617bbbdd84f0b0ce50ed9e94c2ba83e9df2addeef0396e577 -->
