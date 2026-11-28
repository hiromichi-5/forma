package usecase

import (
	"regexp"
	"strings"
)

var (
	// On Wed, Nov 25, 2026 at 10:15 AM Name <a@example.com> wrote:
	wroteHeader = regexp.MustCompile(`^On\s.+\swrote:$`)
	// 2026年11月27日(金) 10:15 Name <a@example.com>:（Gmail の日本語表示）
	gmailJaHeader = regexp.MustCompile(`^\d{4}年\d{1,2}月\d{1,2}日\(.\)\s+\d{1,2}:\d{2}\s`)
	// 2026/11/27 10:15、Name <a@example.com>のメール:（Apple Mail と iPhone の日本語表示）
	appleJaHeader = regexp.MustCompile(`^\d{4}/\d{1,2}/\d{1,2}\s+\d{1,2}:\d{2}、`)
	// -----Original Message----- / ----- Original Message -----
	originalMessage = regexp.MustCompile(`(?i)^-+\s*original message\s*-+$`)
	headerFrom      = regexp.MustCompile(`^\*?(From|差出人)\s*[:：]`)
	headerDate      = regexp.MustCompile(`^\*?(Sent|Date|送信日時|日付)\s*[:：]`)
	separatorLine   = regexp.MustCompile(`^_{10,}$`)
)

const maxHeaderBlockLines = 4

// SplitQuotedReply は返信メールの本文を、表示する部分と折りたたむ引用に分ける。
// 引用の開始を示す行から末尾までを引用とする。引用の後ろに返信者の文章が続く場合や、
// 表示する部分が残らない場合は折りたたまず、quoted に nil を返す。
func SplitQuotedReply(body string) (visible string, quoted *string) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for i := range lines {
		start, ok := quoteStartAt(lines, i)
		if !ok {
			continue
		}
		visible = strings.TrimRight(strings.Join(lines[:start], "\n"), " \t\n")
		if strings.TrimSpace(visible) == "" {
			return body, nil
		}
		q := strings.TrimSpace(strings.Join(lines[start:], "\n"))
		return visible, &q
	}
	return body, nil
}

func quoteStartAt(lines []string, i int) (int, bool) {
	line := strings.TrimSpace(lines[i])
	if line == "" {
		return 0, false
	}

	// Outlook は元のメールを > を付けずに貼るため、ヘッダの形を見つけたら末尾まで引用とする。
	if originalMessage.MatchString(line) {
		return i, true
	}
	if headerFrom.MatchString(line) && hasDateHeaderAfter(lines, i) {
		if i > 0 && separatorLine.MatchString(strings.TrimSpace(lines[i-1])) {
			return i - 1, true
		}
		return i, true
	}

	if headerLines, ok := attributionLines(lines, i); ok {
		return i, onlyQuotesAfter(lines, i+headerLines, true)
	}

	if isQuoteLine(line) && onlyQuotesAfter(lines, i, false) {
		return i, true
	}
	return 0, false
}

// attributionLines は「〜 wrote:」の形の引用ヘッダが i から始まっていれば、その行数を返す。
// メールソフトが途中で改行した場合に備え、2行にまたがる形も扱う。
func attributionLines(lines []string, i int) (int, bool) {
	line := strings.TrimSpace(lines[i])
	next := ""
	if i+1 < len(lines) {
		next = strings.TrimSpace(lines[i+1])
	}

	switch {
	case strings.HasPrefix(line, "On "):
		if wroteHeader.MatchString(line) {
			return 1, true
		}
		if next != "" && wroteHeader.MatchString(line+" "+next) {
			return 2, true
		}
	case gmailJaHeader.MatchString(line):
		if strings.HasSuffix(line, ":") {
			return 1, true
		}
		if strings.HasSuffix(next, ":") {
			return 2, true
		}
	case appleJaHeader.MatchString(line):
		if strings.HasSuffix(line, "のメール:") {
			return 1, true
		}
		if strings.HasSuffix(next, "のメール:") {
			return 2, true
		}
	}
	return 0, false
}

func hasDateHeaderAfter(lines []string, i int) bool {
	for j := i + 1; j < len(lines) && j <= i+maxHeaderBlockLines; j++ {
		if headerDate.MatchString(strings.TrimSpace(lines[j])) {
			return true
		}
	}
	return false
}

// onlyQuotesAfter は from 以降が > で始まる行と空行だけであるかを返す。
// requireQuote が true の場合は、> で始まる行が1行以上あることも求める。
func onlyQuotesAfter(lines []string, from int, requireQuote bool) bool {
	found := false
	for _, l := range lines[from:] {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if !isQuoteLine(l) {
			return false
		}
		found = true
	}
	return found || !requireQuote
}

func isQuoteLine(line string) bool {
	return strings.HasPrefix(line, ">")
}
