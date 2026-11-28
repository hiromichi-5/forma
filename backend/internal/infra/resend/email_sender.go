package resend

import (
	"context"
	"embed"
	"fmt"
	"html"
	"net/mail"
	"slices"
	"strings"

	"github.com/hiromichi-5/forma/backend/internal/repository"
	resendsdk "github.com/resend/resend-go/v3"
)

//go:embed templates
var templateFS embed.FS

var _ repository.EmailSender = (*EmailSender)(nil)

type EmailSender struct {
	client  *resendsdk.Client
	from    string
	replyTo string
}

func NewEmailSender(apiKey, from, replyTo string) *EmailSender {
	return &EmailSender{
		client:  resendsdk.NewClient(apiKey),
		from:    from,
		replyTo: replyTo,
	}
}

func (s *EmailSender) SendEmail(
	ctx context.Context,
	input repository.SendEmailInput,
) (repository.SendEmailResult, error) {
	subject, html, text, err := renderTemplate(input.TemplateName, input.TemplateData)
	if err != nil {
		return repository.SendEmailResult{}, err
	}

	replyTo := input.ReplyTo
	if replyTo == "" {
		replyTo = s.replyTo
	}

	// Resend の Send が返すエラーはすべてインフラ側の問題であり、
	// usecase が分岐してビジネスエラーに変換するケースがないため、
	// repository エラーへの変換は行わずそのまま返す。
	resp, err := s.client.Emails.SendWithOptions(ctx, &resendsdk.SendEmailRequest{
		From:    s.fromHeader(input.FromName),
		To:      input.To,
		ReplyTo: replyTo,
		Subject: subject,
		Html:    html,
		Text:    text,
		Headers: input.Headers,
		Tags:    toTags(input.Tags),
	}, &resendsdk.SendEmailOptions{IdempotencyKey: input.IdempotencyKey})
	if err != nil {
		return repository.SendEmailResult{}, err
	}
	return repository.SendEmailResult{ProviderEmailID: resp.Id}, nil
}

func (s *EmailSender) fromHeader(name string) string {
	if name == "" {
		return s.from
	}
	return (&mail.Address{Name: name, Address: s.from}).String()
}

func toTags(tags map[string]string) []resendsdk.Tag {
	if len(tags) == 0 {
		return nil
	}
	result := make([]resendsdk.Tag, 0, len(tags))
	for name, value := range tags {
		result = append(result, resendsdk.Tag{Name: name, Value: value})
	}
	slices.SortFunc(result, func(a, b resendsdk.Tag) int { return strings.Compare(a.Name, b.Name) })
	return result
}

// ローカルのテンプレートファイルを使用してメール内容を生成する。AmazonSESを使っていた際にテンプレート機能を利用する手間のほうが大きかったため。Resendでも当面はこの方法で運用する。
func renderTemplate(name string, data map[string]string) (subject, html, text string, err error) {
	dir := "templates/" + name

	subjectBytes, err := templateFS.ReadFile(dir + "/subject.txt")
	if err != nil {
		return "", "", "", fmt.Errorf("template %s: subject.txt not found", name)
	}
	htmlBytes, err := templateFS.ReadFile(dir + "/body.html")
	if err != nil {
		return "", "", "", fmt.Errorf("template %s: body.html not found", name)
	}
	textBytes, err := templateFS.ReadFile(dir + "/body.txt")
	if err != nil {
		return "", "", "", fmt.Errorf("template %s: body.txt not found", name)
	}

	subject = strings.TrimSpace(replaceVars(string(subjectBytes), data))
	html = replaceVars(string(htmlBytes), escapeHTML(data))
	text = replaceVars(string(textBytes), data)
	return subject, html, text, nil
}

func escapeHTML(data map[string]string) map[string]string {
	escaped := make(map[string]string, len(data))
	for k, v := range data {
		escaped[k] = html.EscapeString(v)
	}
	return escaped
}

func replaceVars(tmpl string, data map[string]string) string {
	pairs := make([]string, 0, len(data)*2)
	for k, v := range data {
		pairs = append(pairs, "{{"+k+"}}", v)
	}
	return strings.NewReplacer(pairs...).Replace(tmpl)
}
