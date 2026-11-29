package usecase

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitQuotedReply(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		body        string
		wantVisible string
		wantQuoted  string
	}{
		{
			name: "Gmail の日本語表示",
			body: "明日の午後でお願いします。\n\n" +
				"2026年11月27日(金) 10:15 問い合わせ <no-reply@forma.example.com>:\n\n" +
				"> ご回答ありがとうございます。\n> ご都合のよい日時を教えてください。\n>\n",
			wantVisible: "明日の午後でお願いします。",
			wantQuoted: "2026年11月27日(金) 10:15 問い合わせ <no-reply@forma.example.com>:\n\n" +
				"> ご回答ありがとうございます。\n> ご都合のよい日時を教えてください。\n>",
		},
		{
			name: "Gmail の日本語表示で、引用ヘッダが2行に折り返されたもの",
			body: "承知しました。\n\n" +
				"2026年11月27日(金) 10:15 お問い合わせ窓口のフォーム <\nno-reply@forma.example.com>:\n\n" +
				"> 本文\n",
			wantVisible: "承知しました。",
			wantQuoted: "2026年11月27日(金) 10:15 お問い合わせ窓口のフォーム <\nno-reply@forma.example.com>:\n\n" +
				"> 本文",
		},
		{
			name: "Gmail の英語表示",
			body: "Tomorrow afternoon works.\n\n" +
				"On Fri, Nov 27, 2026 at 10:15 AM Form <no-reply@forma.example.com> wrote:\n\n" +
				"> Thank you for your response.\n",
			wantVisible: "Tomorrow afternoon works.",
			wantQuoted: "On Fri, Nov 27, 2026 at 10:15 AM Form <no-reply@forma.example.com> wrote:\n\n" +
				"> Thank you for your response.",
		},
		{
			name: "Gmail の英語表示で、引用ヘッダが2行に折り返されたもの",
			body: "Thanks.\n\n" +
				"On Fri, Nov 27, 2026 at 10:15 AM Customer Support Form <\nno-reply@forma.example.com> wrote:\n\n" +
				"> body\n",
			wantVisible: "Thanks.",
			wantQuoted: "On Fri, Nov 27, 2026 at 10:15 AM Customer Support Form <\nno-reply@forma.example.com> wrote:\n\n" +
				"> body",
		},
		{
			name: "Outlook の日本語表示",
			body: "承知しました。\n\n山田\n\n" +
				"________________________________\n" +
				"差出人: 問い合わせ <no-reply@forma.example.com>\n" +
				"送信日時: 2026年11月27日 10:15\n" +
				"宛先: taro@example.com <taro@example.com>\n" +
				"件名: 【問い合わせ】ご回答について\n\n" +
				"ご回答ありがとうございます。\n",
			wantVisible: "承知しました。\n\n山田",
			wantQuoted: "________________________________\n" +
				"差出人: 問い合わせ <no-reply@forma.example.com>\n" +
				"送信日時: 2026年11月27日 10:15\n" +
				"宛先: taro@example.com <taro@example.com>\n" +
				"件名: 【問い合わせ】ご回答について\n\n" +
				"ご回答ありがとうございます。",
		},
		{
			name: "Outlook の英語表示",
			body: "Sounds good.\r\n\r\n" +
				"________________________________\r\n" +
				"From: Form <no-reply@forma.example.com>\r\n" +
				"Sent: Friday, November 27, 2026 10:15 AM\r\n" +
				"To: taro@example.com\r\n" +
				"Subject: Re: Your response\r\n\r\n" +
				"Thank you for your response.\r\n",
			wantVisible: "Sounds good.",
			wantQuoted: "________________________________\n" +
				"From: Form <no-reply@forma.example.com>\n" +
				"Sent: Friday, November 27, 2026 10:15 AM\n" +
				"To: taro@example.com\n" +
				"Subject: Re: Your response\n\n" +
				"Thank you for your response.",
		},
		{
			name:        "古い Outlook の Original Message",
			body:        "OK\n\n-----Original Message-----\nFrom: Form\nSent: 2026/11/27\n\nbody\n",
			wantVisible: "OK",
			wantQuoted:  "-----Original Message-----\nFrom: Form\nSent: 2026/11/27\n\nbody",
		},
		{
			name: "Apple Mail の日本語表示",
			body: "よろしくお願いします。\n\n" +
				"> 2026/11/27 10:15、問い合わせ <no-reply@forma.example.com>のメール:\n" +
				"> \n> ご回答ありがとうございます。\n",
			wantVisible: "よろしくお願いします。",
			wantQuoted: "> 2026/11/27 10:15、問い合わせ <no-reply@forma.example.com>のメール:\n" +
				"> \n> ご回答ありがとうございます。",
		},
		{
			name: "Apple Mail の英語表示",
			body: "Works for me.\n\n" +
				"> On Nov 27, 2026, at 10:15, Form <no-reply@forma.example.com> wrote:\n" +
				"> \n> Thank you.\n",
			wantVisible: "Works for me.",
			wantQuoted: "> On Nov 27, 2026, at 10:15, Form <no-reply@forma.example.com> wrote:\n" +
				"> \n> Thank you.",
		},
		{
			name: "iPhone のメールの日本語表示",
			body: "了解です\n\niPhoneから送信\n\n" +
				"2026/11/27 10:15、問い合わせ <no-reply@forma.example.com>のメール:\n\n" +
				"> ご回答ありがとうございます。\n",
			wantVisible: "了解です\n\niPhoneから送信",
			wantQuoted: "2026/11/27 10:15、問い合わせ <no-reply@forma.example.com>のメール:\n\n" +
				"> ご回答ありがとうございます。",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			visible, quoted := SplitQuotedReply(tt.body)
			assert.Equal(t, tt.wantVisible, visible)
			require.NotNil(t, quoted)
			assert.Equal(t, tt.wantQuoted, *quoted)
		})
	}
}

func TestSplitQuotedReply_NotFolded(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
	}{
		{"引用がない", "明日の午後でお願いします。\nよろしくお願いします。"},
		{
			"引用の間に返信を書いたもの",
			"2026年11月27日(金) 10:15 問い合わせ <no-reply@forma.example.com>:\n" +
				"> ご都合のよい日時を教えてください。\n明日の午後でお願いします。\n> 連絡先を教えてください。\n090-0000-0000",
		},
		{
			"引用ヘッダの後ろに引用でない行が続くもの",
			"返信です\n\nOn Fri, Nov 27, 2026 at 10:15 AM Form wrote:\nこの行は引用ではない",
		},
		{"本文全体が引用", "> ご回答ありがとうございます。\n> よろしくお願いします。"},
		{"差出人で始まる行だけで日付の行がない", "差出人: 山田\nよろしくお願いします。"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			visible, quoted := SplitQuotedReply(tt.body)
			assert.Nil(t, quoted)
			assert.Equal(t, tt.body, visible)
		})
	}
}
