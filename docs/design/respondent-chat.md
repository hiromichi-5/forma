# 回答者とのメールチャット

## 目的

担当者がチケットの画面から回答者へメールを送り、回答者がそのメールに返信すると、返信が同じチケットのタイムラインに表示されるようにする。回答者はformaにログインせず、普段のメールソフトだけでやり取りできる。

### Non Goals

- 添付ファイル本体の保存と表示。受信した添付はファイル名とサイズだけを記録する
- 担当者からの添付ファイル送信
- 回答者による配信停止の手段
- メンバーごとの既読管理
- 受信メールのHTML表示
- 送信メッセージのレートリミット

## 背景

- メール送信の基盤は `repository.EmailSender` と `infra/resend` にある。返信先はプロセス全体で1つの固定値 `RESEND_REPLY_TO_ADDRESS` である
- 回答者のメールアドレスは `tickets.respondent_email` に保存される。Google Formsがメールアドレスを収集していないフォームでは `NULL` になる
- フロントエンドの `response-detail.tsx` には、メッセージと変更履歴を時系列に並べる `ChatTimeline` がある。メッセージを供給するAPIはまだない
- チケットの更新はSSEで他の閲覧者へ配信している。詳細は `docs/design/sse-ticket-realtime.md` を参照

### Resendの仕様

設計の前提にしたResendの仕様を示す。

| 項目 | 仕様 |
| --- | --- |
| 受信の単位 | 受信を有効にしたドメイン宛のメールを、ローカルパートを問わずすべて受け取る |
| `email.received` Webhook | メールのID、差出人、宛先、件名、`message_id`、添付のメタデータだけを含む。本文とヘッダはAPIで取得する |
| 受信メールの保持 | 30日。Webhookの受け口が落ちていても保存される |
| Webhookの署名 | svix方式。共有シークレットによるHMACで、リクエストがResendから送られたことを検証できる |
| Webhookの配信 | at-least-onceで、順序は保証されない。200以外の応答には再送される |
| 送信メールの `message_id` | Resendが採番する。送信APIの応答には含まれず、`email.sent` などのWebhookで受け取る |
| 送信時のタグ | 送信時に指定した `tags` は、配信状態のWebhookのペイロードに含まれる |
| 送信抑止 | ハードバウンスしたアドレスには、以後の送信が抑止される |
| 利用枠 | 受信メールも送信と同じ枠で数える |

### 参考にした方式

- GitLabのReply by emailとPostmarkのInboundは、どちらも `Reply-To` のアドレスに識別子を埋め込み、受信時に宛先から対象を特定する。本設計もこの方式を採る
- Gmailは、件名が一致し、`In-Reply-To` と `References` に元メールの `Message-ID` が含まれるメールを、同じスレッドにまとめる
- RFC 3834は、自動応答に `Auto-Submitted` ヘッダを付けることを定めている

## 概要

`ticket_messages` テーブルを新設し、担当者が送ったメールと回答者から届いたメールを、どちらも1行のメッセージとして保存する。

担当者が送るメールには、チケットごとに固有の返信用アドレス `reply+<トークン>@<受信用ドメイン>` を `Reply-To` として付ける。回答者が返信すると、メールはResendに届き、Resendが `POST /v1/webhooks/resend` を呼ぶ。バックエンドは署名を検証し、ResendのAPIから本文を取得し、宛先のトークンからチケットを特定して保存する。保存後、SSEで閲覧中の画面へ知らせる。

同じWebhookで配信状態のイベントも受け取る。`email.sent` でResendが採番した `message_id` を保存し、次に送るメールの `In-Reply-To` と `References` に使う。`email.bounced` などのイベントで、届かなかったメッセージを画面に表示する。

送信は、既存の通知と同じくコミット後に同期で行う。先に `sending` 状態の行を保存してから送るので、送信に失敗したメッセージは `failed` として残り、画面から再送できる。

```text
[担当者]                [バックエンド]                [Resend]              [回答者]
   │ POST messages          │                            │                     │
   │───────────────────────▶│ sendingで保存               │                     │
   │                        │ 送信 ─────────────────────▶│ 配送 ──────────────▶│
   │◀───────────────────────│ sentに更新                  │                     │
   │                        │◀──────── email.sent ───────│                     │
   │                        │ message_idを保存            │                     │
   │                        │                            │◀────── 返信 ────────│
   │                        │◀────── email.received ─────│                     │
   │                        │ 本文を取得して保存           │                     │
   │◀──── SSE ──────────────│                            │                     │
```

## 設計詳細

### 返信用アドレス

チケットごとに、推測できない返信用トークンを1つ持つ。

- トークンは128ビットの乱数を、小文字の16進32文字で表したものにする。アドレスを小文字に変換するメールソフトがあっても照合できるよう、大文字を使わない
- 返信用アドレスは `reply+<トークン>@<受信用ドメイン>` とする。受信用ドメインは、既存のメール受信と衝突しないよう、専用のサブドメインにする
- トークンに有効期限は設けない。チケットを削除するとトークンも無効になる

Resendはドメイン宛のメールをすべて受け取るので、`+` 以降を特別に解釈する機能には依存しない。バックエンドが宛先の文字列からトークンを取り出す。

### データモデル

```sql
CREATE TYPE message_direction AS ENUM ('outbound', 'inbound');
CREATE TYPE message_status AS ENUM (
  'sending', 'sent', 'delivered', 'failed', 'bounced', 'received'
);

ALTER TABLE tickets
  ADD COLUMN reply_token TEXT NOT NULL,
  ADD COLUMN awaiting_reply BOOLEAN NOT NULL DEFAULT FALSE,
  ADD CONSTRAINT tickets_reply_token_unique UNIQUE (reply_token);

CREATE TABLE ticket_messages (
  id UUID PRIMARY KEY,
  ticket_id UUID NOT NULL,
  direction message_direction NOT NULL,
  status message_status NOT NULL,
  sender_user_id UUID,
  sender_name TEXT NOT NULL,
  from_address TEXT NOT NULL,
  to_address TEXT NOT NULL,
  subject TEXT NOT NULL,
  body_text TEXT NOT NULL,
  body_html TEXT,
  message_id TEXT,
  resend_email_id TEXT,
  is_auto_reply BOOLEAN NOT NULL DEFAULT FALSE,
  sender_mismatch BOOLEAN NOT NULL DEFAULT FALSE,
  attachments JSONB NOT NULL DEFAULT '[]',
  failure_reason TEXT,
  send_attempts INTEGER NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

  CONSTRAINT ticket_messages_ticket_fk
    FOREIGN KEY (ticket_id) REFERENCES tickets(id) ON DELETE CASCADE,
  CONSTRAINT ticket_messages_user_fk
    FOREIGN KEY (sender_user_id) REFERENCES users(id) ON DELETE SET NULL,
  CONSTRAINT ticket_messages_resend_email_id_unique UNIQUE (resend_email_id)
);

CREATE INDEX ticket_messages_ticket_created_at
  ON ticket_messages(ticket_id, created_at);
CREATE INDEX ticket_messages_message_id
  ON ticket_messages(message_id);
```

- 既存チケットの `reply_token` はマイグレーションの中で埋める
- `tickets.awaiting_reply` は、回答者の返信に担当者がまだ返信していない状態を表す。自動返信でない受信メッセージを保存した時に `TRUE` にし、担当者が送信メッセージを作成した時に `FALSE` にする。チケット一覧の「返信あり」の表示に使う
- `sender_name` には、送信メッセージなら送信時点の担当者の表示名を、受信メッセージなら差出人の表示名を写す。`ticket_histories.changed_by_name` と同じく、ユーザーが削除されても表示できるようにするためである
- `message_id` はメールの `Message-ID` ヘッダの値である。送信メッセージでは、`email.sent` を受け取るまで `NULL` になる
- `resend_email_id` はResendが付けたメールのIDである。一意制約は、Webhookが重複して届いた時に同じメールを二重に保存しないために設ける
- `body_html` は受信したHTMLを保存する。表示には使わない
- `attachments` は、受信した添付の `filename`、`content_type`、`size` の配列である

### メッセージの状態

| 状態 | 意味 | 順位 |
| --- | --- | --- |
| `sending` | 行を保存し、Resendへ送る前または送っている最中 | 0 |
| `sent` | Resendが送信を受け付けた | 1 |
| `delivered` | 相手のメールサーバーが受け取った | 2 |
| `failed` | Resendへの送信に失敗した。またはResendが送信を取りやめた | 3 |
| `bounced` | 相手のメールサーバーが恒久的に拒否した | 3 |
| `received` | 受信メッセージ。変化しない | — |

Webhookは順不同で届くので、送信メッセージの状態は順位が上がる方向にだけ更新する。`delivered` の後に `sent` が届いても状態を戻さない。再送だけは例外で、`failed` を `sending` に戻す。

### 送信

`POST /v1/tickets/:ticket_id/messages` の処理は次の順に進む。

1. トランザクションの中で、`sending` 状態の行を作成し、`tickets.awaiting_reply` を `FALSE` にする
2. コミット後にResendへ送信する。ADR-004の「トランザクション内に外部I/Oを含めない」原則に従う
3. 成功したら `sent` に、失敗したら `failed` に更新する
4. SSEで配信し、メッセージを201で返す

送信に失敗した場合もエラー応答にはせず、`failed` 状態のメッセージを201で返す。メッセージは保存済みであり、フロントエンドがタイムラインに再送ボタンを表示できるようにするためである。

回答者のメールソフトがやり取りを1つのスレッドにまとめられるよう、次のように送る。

- 差出人の表示名はフォーム名にする。担当者の名前は回答者に見せない
- 件名はチケットごとに固定する。最初の送信メッセージの件名を使い続け、2通目以降は先頭に `Re:` と空白を付ける。通知メールへの返信のように、受信メッセージが先にあっても、その件名は使わない
- `In-Reply-To` には、そのチケットで `message_id` が判明している最新のメッセージの値を入れる。`References` には、判明している値を古い順に並べる

回答者には、画面で担当者が書いた短い文がそのままメールで届く。何の連絡か分かるよう、本文の前に「<回答日>に<フォーム名>へご回答いただいた内容について、担当者からメッセージが届きました。」と書き、本文の後に返信の案内を書く。回答日は日本時間の日付で表す。前置きと案内はメールのテンプレートにだけあり、`ticket_messages` には担当者が書いた本文だけを保存する。

配信状態のWebhookを `ticket_messages` の行と結びつけられるよう、送信時にメッセージのIDをタグとして付ける。Webhookは、送信APIの応答を保存するより先に届く場合があり、Resendが付けたメールのIDだけでは対応する行を特定できないためである。

送信APIがタイムアウトした後に実際には送信されていた場合に二重に送らないよう、冪等キーを付ける。

再送は `POST /v1/tickets/:ticket_id/messages/:message_id/resend` で行う。`failed` 状態の送信メッセージだけを対象とする。`bounced` は対象にしない。バウンスしたアドレスにはResendが送信を抑止するので、再送しても届かないためである。

### 通知メールの返信先

`docs/design/respondent-notification.md` の通知メールも、`Reply-To` をチケットの返信用アドレスに変える。回答者がステータス変更の通知に返信した場合に、その返信をチケットのタイムラインへ取り込めるようにするためである。認証メールと招待メールは変更しない。

通知メールは `ticket_messages` に保存しない。通知への返信はトークンでチケットを特定できるので、通知メールの `message_id` を知る必要がない。

### Webhookの受信

`POST /v1/webhooks/resend` は、Resendから `email.received` と配信状態のイベントを受け取る。セッションによる認証は行わず、svixの署名を検証する。検証に失敗したリクエストには401を返す。

処理の途中でResendのAPIやDBが失敗した場合は500を返し、Resendの再送に任せる。それ以外は、処理しなかった場合も含めて200を返す。対象外のイベントや特定できないメールは、再送されても結果が変わらないためである。

### 受信メールの処理

`email.received` を受け取ったら、ResendのAPIから本文とヘッダを取得し、チケットを特定して保存する。同じ `resend_email_id` のメッセージが既にあれば何もしない。

チケットの特定は2段階で行う。

1. 宛先のアドレスからトークンを取り出し、`tickets.reply_token` と照合する
2. 1で見つからなければ、`In-Reply-To` と `References` に含まれるIDを `ticket_messages.message_id` と照合する

どちらでも特定できないメールは保存しない。拒否の通知も返さない。差出人が詐称されていた場合に、無関係な第三者へ通知が届くためである。

保存する時に、次の2点を判定する。

- 差出人のアドレスが `tickets.respondent_email` と一致しない場合、`sender_mismatch` を `TRUE` にして保存する。別のアドレスから返信する回答者は珍しくない。また、返信用アドレスを知っていること自体が、メールを受け取った本人である根拠になる。そのため拒否はせず、表示で区別する
- `Auto-Submitted` ヘッダの値が `no` 以外の場合、または `X-Autoreply` ヘッダの値が `yes` の場合、`is_auto_reply` を `TRUE` にして保存する。不在通知などの自動返信は、担当者が返信を待つかどうかを判断する材料になるので保存する。回答者本人の返信ではないので、`awaiting_reply` は変更しない

本文は受信したテキストを使う。HTMLだけのメールでは、HTMLからタグを取り除いてテキストを作る。

### 配信状態の処理

配信状態のイベントを受け取ったら、タグから対応する送信メッセージを特定して更新する。対応するメッセージがないイベントは、認証メールや通知メールのものなので無視する。

| イベント | 処理 |
| --- | --- |
| `email.sent` | `message_id` を保存し、状態を `sent` にする |
| `email.delivered` | 状態を `delivered` にする |
| `email.bounced` | 状態を `bounced` にし、理由を保存する |
| `email.failed`、`email.suppressed` | 状態を `failed` にし、理由を保存する |

### 引用の折りたたみ

返信メールの本文には、多くの場合、元のメールの引用が含まれる。本文は受信したまま全文を保存し、APIが応答を組み立てる時に、表示する部分と折りたたむ部分に分ける。

折りたたむのは、引用の開始を示す行から末尾までである。開始を示す行は2種類に分けて扱う。

- `>` で始まる行のブロック、`On ... wrote:` のような引用ヘッダ、それに相当する日本語の引用ヘッダ。引用ヘッダの後ろが `>` で始まる行と空行だけの場合に折りたたむ。引用の後ろに回答者の文章が続く場合は、引用の間に返信を書いたと判断して折りたたまない
- `-----Original Message-----` と、`From:` または `差出人:` で始まり日付の行が続くヘッダのブロック。Outlookは元のメールを `>` を付けずに貼るので、後ろの行を問わず末尾まで折りたたむ

本文のすべてが引用にあたる場合は折りたたまない。署名の除去は行わない。

### API

| メソッド | パス | 権限 | 用途 |
| --- | --- | --- | --- |
| `GET` | `/v1/tickets/:ticket_id/messages` | Editor以上 | メッセージの一覧 |
| `POST` | `/v1/tickets/:ticket_id/messages` | Editor以上 | メッセージの送信 |
| `POST` | `/v1/tickets/:ticket_id/messages/:message_id/resend` | Editor以上 | 失敗したメッセージの再送 |
| `POST` | `/v1/webhooks/resend` | 署名で検証 | Resendからのイベント受信 |

`GET /v1/tickets` と `GET /v1/tickets/:ticket_id` の応答に `awaiting_reply` を追加する。詳細は `docs/api/message.md` および `docs/api/ticket.md` を参照。

追加するエラーコードは1つである。回答者のメールアドレスがないチケットへの送信には、既存の `RESPONDENT_EMAIL_MISSING` を返す。

| コード | HTTP | 意味 |
| --- | --- | --- |
| `MESSAGE_NOT_RESENDABLE` | 409 | 再送の対象が `failed` 状態の送信メッセージではない |

### リアルタイム配信

既存のSSE `GET /v1/forms/:form_id/stream` に、イベントを2種類追加する。

| event名 | トリガー | dataの内容 |
| --- | --- | --- |
| `message_created` | メッセージの送信、受信 | `ticket_id` とメッセージ |
| `message_updated` | 送信メッセージの状態の変化 | `ticket_id` とメッセージ |

`awaiting_reply` が変わった時は、チケット一覧の表示を更新できるよう、`ticket_updated` もあわせて発行する。

### 画面

チケット詳細のタイムラインに、メッセージを変更履歴と時系列に混ぜて表示する。

- 折りたたんだ引用は、操作すると表示できる
- 自動返信と、別のアドレスからの返信は、通常の返信と区別して表示する
- 添付はファイル名とサイズだけを表示する
- 送信に失敗したメッセージには再送ボタンを表示する。バウンスしたメッセージには、相手に届かなかったことを表示する

チケットの一覧では、`awaiting_reply` が `TRUE` のチケットに「返信あり」の印を表示する。

## 検討した別の選択肢

### Message-IDを自前で採番する

送信時に `Message-ID` ヘッダを自分で決めて保存する案。

- メリット: 送信した時点で `message_id` が確定するので、`email.sent` を待たずに次のメールの `In-Reply-To` を組み立てられる
- デメリット: Resendのドキュメントに、送信者が指定した `Message-ID` が尊重されるかどうかの記述がない。上書きされた場合、保存した値と実際の値が食い違い、スレッド化も照合も失敗する

不採用理由: Resendが採番した値をWebhookで受け取る方法が公式に用意されており、記述のない挙動に依存する必要がないため。

### メールごとにトークンを発行する

GitLabのように、送信するメールごとに別の返信キーを発行する案。

- メリット: どのメールへの返信かを特定できる。キーに有効期限を付けやすい
- デメリット: キーを保存するテーブルと、失効の処理が必要になる

不採用理由: 返信をどのチケットに結びつけるかが分かれば足り、どのメールへの返信かを知る必要がないため。

### 引用を取り除いてから保存する

受信した本文から引用と署名を取り除き、残りだけを保存する案。

- メリット: 保存する量が減り、表示の処理が単純になる
- デメリット: 判定を誤ると、回答者が書いた文章を失う。引用の書式はメールソフトと言語によって異なり、既存の引用除去ライブラリは日本語の引用ヘッダに対応していない

不採用理由: 失った本文は取り戻せないため。全文を保存しておけば、判定の規則を後から直せる。

### 自動返信を保存しない

GitLabと同じく、`Auto-Submitted` の付いたメールを無視する案。

- メリット: タイムラインに自動返信が並ばない
- デメリット: 相手が不在であることを担当者が知る手段がなくなる

不採用理由: 不在通知は、返信を待つかどうかを担当者が判断する材料になるため。

### 送信者が一致しない返信を拒否する

差出人が `respondent_email` と一致しないメールを保存しない案。

- メリット: 返信用アドレスを知った第三者が、回答者になりすまして書き込むことを防げる
- デメリット: 別のアドレスから返信した回答者や、転送先から返信した回答者のメールを失う

不採用理由: 返信用アドレスは推測できず、回答者に送ったメールにしか載らないため。一致しない場合は表示で区別する。

## 注意点・懸念事項

- 受信メールもResendの利用枠を消費する。受信用ドメインはすべてのアドレス宛のメールを受け取るので、スパムが届けばその分も数えられる。枠を使い切ると、送信も受信もできなくなる
- 回答者は配信を停止できない。回答者へのメールは担当者が1通ずつ書いて送るものなので、大量に届くことは想定しないが、送信のレートリミットは設けていない
- 返信用アドレスは、回答者がメールを転送すると第三者に渡る。そのアドレス宛に送られたメールは、チケットのタイムラインに保存される。差出人が一致しない場合は表示で区別するが、差出人の詐称は検知しない
- 添付ファイルの本体は保存しない。Resend側の保持は30日なので、それを過ぎると取得できなくなる
- Webhookの受け口が失敗を返し続けると、Resendが受け口を無効化する。無効化されている間に届いたメールはResendに保存されるが、タイムラインには現れない。復旧後、Resendのダッシュボードから該当のイベントを再送する
- スレッド化の条件を確認できているのはGmailだけである。他のメールソフトで1つのスレッドにまとまることは保証しない
- 回答者とのやり取りの本文をDBに保存する。個人情報の保持と削除の方針を定める時は、このテーブルも対象に含める
