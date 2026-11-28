package usecase

import (
	"testing"

	"github.com/hiromichi-5/forma/backend/internal/repository"
	"github.com/stretchr/testify/assert"
)

const testToken = "0123456789abcdef0123456789abcdef"

func TestExtractReplyToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		addresses []string
		wantToken string
		wantOK    bool
	}{
		{
			"返信用アドレスからトークンを取り出す",
			[]string{"reply+" + testToken + "@reply.example.com"},
			testToken,
			true,
		},
		{
			"表示名付きのアドレスも扱う",
			[]string{`"forma" <reply+` + testToken + `@reply.example.com>`},
			testToken,
			true,
		},
		{
			"大文字に変換されたアドレスも照合する",
			[]string{"REPLY+" + "0123456789ABCDEF0123456789ABCDEF" + "@REPLY.EXAMPLE.COM"},
			testToken,
			true,
		},
		{
			"複数の宛先から受信用ドメインのものを選ぶ",
			[]string{"someone@example.com", "reply+" + testToken + "@reply.example.com"},
			testToken,
			true,
		},
		{"別のドメインは対象外", []string{"reply+" + testToken + "@example.com"}, "", false},
		{"トークンの長さが違えば対象外", []string{"reply+0123@reply.example.com"}, "", false},
		{
			"16進数以外を含めば対象外",
			[]string{"reply+" + "0123456789abcdef0123456789abcdeg" + "@reply.example.com"},
			"",
			false,
		},
		{"ローカルパートの形が違えば対象外", []string{"support@reply.example.com"}, "", false},
		{"宛先がなければ対象外", nil, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			token, _, ok := extractReplyToken(tt.addresses, "reply.example.com")
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.wantToken, token)
		})
	}
}

func TestIsAutoReply(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		headers map[string]string
		want    bool
	}{
		{"ヘッダがなければ自動返信ではない", map[string]string{}, false},
		{"auto-submitted が no なら自動返信ではない", map[string]string{"auto-submitted": "no"}, false},
		{
			"auto-submitted が auto-replied なら自動返信",
			map[string]string{"auto-submitted": "auto-replied"},
			true,
		},
		{
			"パラメータ付きの値も先頭の語で判定する",
			map[string]string{"auto-submitted": "auto-replied; owner-email=a@example.com"},
			true,
		},
		{"auto-generated も自動返信", map[string]string{"auto-submitted": "auto-generated"}, true},
		{"大文字の No も自動返信ではない", map[string]string{"auto-submitted": " No "}, false},
		{"x-autoreply が yes なら自動返信", map[string]string{"x-autoreply": "yes"}, true},
		{"x-autoreply が no なら自動返信ではない", map[string]string{"x-autoreply": "no"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, isAutoReply(tt.headers))
		})
	}
}

func TestParseMessageIDs(t *testing.T) {
	t.Parallel()

	got := parseMessageIDs("<c@x>", "<a@x> <b@x>\n <c@x> invalid")
	assert.Equal(t, []string{"<c@x>", "<a@x>", "<b@x>"}, got)
	assert.Empty(t, parseMessageIDs("", ""))
}

func TestParseSender(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		email       repository.ReceivedEmail
		wantName    string
		wantAddress string
	}{
		{
			"表示名はヘッダから取る",
			repository.ReceivedEmail{
				From:    "taro@example.com",
				Headers: map[string]string{"from": `"山田太郎" <taro@example.com>`},
			},
			"山田太郎", "taro@example.com",
		},
		{
			"RFC 2047 で符号化された表示名を復号する",
			repository.ReceivedEmail{
				From: "taro@example.com",
				Headers: map[string]string{
					"from": "=?UTF-8?B?5bGx55Sw5aSq6YOO?= <taro@example.com>",
				},
			},
			"山田太郎",
			"taro@example.com",
		},
		{
			"表示名がなければアドレスを名前にする",
			repository.ReceivedEmail{From: "taro@example.com"},
			"taro@example.com", "taro@example.com",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			name, address := parseSender(tt.email)
			assert.Equal(t, tt.wantName, name)
			assert.Equal(t, tt.wantAddress, address)
		})
	}
}

func TestInboundBodyText(t *testing.T) {
	t.Parallel()

	t.Run("text があればそれを使う", func(t *testing.T) {
		t.Parallel()
		got := inboundBodyText(repository.ReceivedEmail{Text: "本文", HTML: "<p>HTML</p>"})
		assert.Equal(t, "本文", got)
	})

	t.Run("text が空なら HTML からタグを除いて作る", func(t *testing.T) {
		t.Parallel()
		got := inboundBodyText(repository.ReceivedEmail{
			HTML: `<html><head><style>p{}</style></head><body><p>1行目<br>2行目</p><div>3&amp;4</div><script>x()</script></body></html>`,
		})
		assert.Equal(t, "1行目\n2行目\n3&4", got)
	})

	t.Run("上限を超える部分を切り捨てる", func(t *testing.T) {
		t.Parallel()
		long := make([]rune, maxInboundBodyLength+10)
		for i := range long {
			long[i] = 'あ'
		}
		got := inboundBodyText(repository.ReceivedEmail{Text: string(long)})
		assert.Len(t, []rune(got), maxInboundBodyLength)
	})
}
