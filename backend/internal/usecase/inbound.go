package usecase

import (
	"context"
	"errors"
	"net/mail"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/entity"
	"github.com/hiromichi-5/forma/backend/internal/logger"
	"github.com/hiromichi-5/forma/backend/internal/repository"
	"golang.org/x/net/html"
)

const maxInboundBodyLength = 200000

var replyLocalPart = regexp.MustCompile(`^reply\+([0-9a-f]{32})$`)

// ReceiveEmail は Resend が受信したメールを取得し、宛先からチケットを特定して保存する。
// 特定できないメールと、自分が送ったメールが戻ってきたものは保存しない。
func (uc *MessageUseCase) ReceiveEmail(ctx context.Context, emailID string) error {
	log := logger.From(ctx).With("resend_email_id", emailID)

	if _, err := uc.messageRepo.GetByResendEmailID(ctx, emailID); err == nil {
		return nil
	} else if !errors.Is(err, repository.ErrNotFound) {
		return err
	}

	email, err := uc.fetcher.GetReceivedEmail(ctx, emailID)
	if err != nil {
		return err
	}

	senderName, fromAddress := parseSender(email)
	if strings.EqualFold(fromAddress, uc.config.FromAddress) {
		log.Info("inbound email discarded: sent by forma")
		return nil
	}

	ticket, toAddress, found, err := uc.findInboundTicket(ctx, email)
	if err != nil {
		return err
	}
	if !found {
		log.Info("inbound email discarded: ticket not found")
		return nil
	}

	isAutoReply := isAutoReply(email.Headers)
	message := entity.TicketMessage{
		ID:            uuid.New(),
		TicketID:      ticket.ID,
		Direction:     entity.MessageDirectionInbound,
		Status:        entity.MessageStatusReceived,
		SenderName:    senderName,
		FromAddress:   fromAddress,
		ToAddress:     toAddress,
		Subject:       email.Subject,
		BodyText:      inboundBodyText(email),
		BodyHTML:      nonEmpty(email.HTML),
		MessageID:     nonEmpty(email.MessageID),
		ResendEmailID: &emailID,
		IsAutoReply:   isAutoReply,
		SenderMismatch: ticket.RespondentEmail == nil ||
			!strings.EqualFold(*ticket.RespondentEmail, fromAddress),
		Attachments: toMessageAttachments(email.Attachments),
	}

	var awaitingChanged bool
	err = uc.uow.Do(ctx, func(repos repository.MessageRepos) error {
		if _, err := repos.Message.Create(ctx, message); err != nil {
			return err
		}
		if isAutoReply {
			return nil
		}
		var err error
		awaitingChanged, err = repos.Ticket.SetAwaitingReply(ctx, ticket.ID, true)
		return err
	})
	if errors.Is(err, repository.ErrConflict) {
		// 同じ Webhook が並行して届き、先に保存された。
		return nil
	}
	if err != nil {
		return err
	}

	uc.publishMessage(ctx, EventMessageCreated, ticket, message.ID)
	if awaitingChanged {
		uc.publishTicket(ctx, ticket)
	}

	log.Info("inbound email saved",
		"ticket_id", ticket.ID.String(),
		"message_id", message.ID.String(),
		"is_auto_reply", isAutoReply,
	)
	return nil
}

func (uc *MessageUseCase) findInboundTicket(
	ctx context.Context,
	email repository.ReceivedEmail,
) (ticket entity.Ticket, toAddress string, found bool, err error) {
	addresses := make([]string, 0, len(email.To)+len(email.Cc)+len(email.ReceivedFor))
	addresses = append(addresses, email.To...)
	addresses = append(addresses, email.Cc...)
	addresses = append(addresses, email.ReceivedFor...)

	if token, address, ok := extractReplyToken(addresses, uc.config.InboundDomain); ok {
		ticket, err = uc.ticketRepo.GetByReplyToken(ctx, token)
		if err == nil {
			return ticket, address, true, nil
		}
		if !errors.Is(err, repository.ErrNotFound) {
			return entity.Ticket{}, "", false, err
		}
	}

	ids := parseMessageIDs(email.Headers["in-reply-to"], email.Headers["references"])
	if len(ids) == 0 {
		return entity.Ticket{}, "", false, nil
	}
	ticketID, err := uc.messageRepo.FindTicketIDByMessageIDs(ctx, ids)
	if errors.Is(err, repository.ErrNotFound) {
		return entity.Ticket{}, "", false, nil
	}
	if err != nil {
		return entity.Ticket{}, "", false, err
	}
	ticket, err = uc.ticketRepo.GetByID(ctx, ticketID)
	if err != nil {
		return entity.Ticket{}, "", false, err
	}
	return ticket, firstOrEmpty(email.To), true, nil
}

func extractReplyToken(addresses []string, inboundDomain string) (token, address string, ok bool) {
	for _, raw := range addresses {
		addr := raw
		if parsed, err := mail.ParseAddress(raw); err == nil {
			addr = parsed.Address
		}
		local, domain, found := strings.Cut(strings.ToLower(addr), "@")
		if !found || domain != strings.ToLower(inboundDomain) {
			continue
		}
		if m := replyLocalPart.FindStringSubmatch(local); m != nil {
			return m[1], addr, true
		}
	}
	return "", "", false
}

func isAutoReply(headers map[string]string) bool {
	if v, ok := headers["auto-submitted"]; ok {
		keyword, _, _ := strings.Cut(v, ";")
		if !strings.EqualFold(strings.TrimSpace(keyword), "no") {
			return true
		}
	}
	return strings.EqualFold(strings.TrimSpace(headers["x-autoreply"]), "yes")
}

func parseMessageIDs(headers ...string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, h := range headers {
		for f := range strings.FieldsSeq(h) {
			if strings.HasPrefix(f, "<") && strings.HasSuffix(f, ">") && !seen[f] {
				seen[f] = true
				ids = append(ids, f)
			}
		}
	}
	return ids
}

func parseSender(email repository.ReceivedEmail) (name, address string) {
	address = email.From
	if parsed, err := mail.ParseAddress(email.Headers["from"]); err == nil {
		name = parsed.Name
		if address == "" {
			address = parsed.Address
		}
	}
	if parsed, err := mail.ParseAddress(address); err == nil {
		address = parsed.Address
	}
	if name == "" {
		name = address
	}
	return name, address
}

func inboundBodyText(email repository.ReceivedEmail) string {
	text := email.Text
	if strings.TrimSpace(text) == "" && email.HTML != "" {
		text = htmlToText(email.HTML)
	}
	if runes := []rune(text); len(runes) > maxInboundBodyLength {
		text = string(runes[:maxInboundBodyLength])
	}
	return text
}

var blockElements = map[string]bool{
	"br": true, "p": true, "div": true, "li": true, "tr": true, "blockquote": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
}

func htmlToText(src string) string {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return src
	}
	var b strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "head":
				return
			}
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode && blockElements[n.Data] {
			b.WriteString("\n")
		}
	}
	walk(doc)
	return strings.TrimSpace(collapseBlankLines(b.String()))
}

func collapseBlankLines(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, line := range lines {
		line = strings.TrimRight(line, " \t\r")
		if line == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func toMessageAttachments(attachments []repository.ReceivedAttachment) []entity.MessageAttachment {
	out := make([]entity.MessageAttachment, len(attachments))
	for i, a := range attachments {
		out[i] = entity.MessageAttachment(a)
	}
	return out
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func firstOrEmpty(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
