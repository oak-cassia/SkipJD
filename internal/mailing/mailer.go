// Package mailing renders and sends job-posting digest emails over SMTP with STARTTLS.
package mailing

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"skipjd/internal/config"
	"skipjd/internal/model"
)

// EvalItem bundles a JobPosting with its 1-Pass semantic evaluation results.
type EvalItem struct {
	Posting        model.JobPosting
	FitScore       int
	OneLineSummary string
	MatchReasons   []string
	Gaps           []string
}

// EvalSection groups evaluated postings under a labeled section header
// (e.g. "필수 확인 (선호 회사)" and "추천 공고 (적합도순)").
type EvalSection struct {
	Title string
	Items []EvalItem
}

// TotalEvalItems returns the total number of items across all sections.
func TotalEvalItems(sections []EvalSection) int {
	n := 0
	for i := range sections {
		n += len(sections[i].Items)
	}
	return n
}

// SMTPConfig holds the connection parameters used by SMTPMailer.
type SMTPConfig struct {
	Host string
	Port int
	User string
	Pass string
	From string
	To   string
}

const (
	smtpDialTimeout = 10 * time.Second
	smtpIOTimeout   = 15 * time.Second
)

type sendMailFunc func(ctx context.Context, cfg SMTPConfig, to string, msg []byte) error

// SMTPMailer delivers plain-text and multipart HTML digest emails via SMTP.
type SMTPMailer struct {
	config   SMTPConfig
	sendMail sendMailFunc
}

// NewSMTPMailer creates an SMTPMailer configured with cfg.
func NewSMTPMailer(cfg SMTPConfig) *SMTPMailer {
	return &SMTPMailer{
		config:   cfg,
		sendMail: sendSMTPMail,
	}
}

// NewSMTPMailerFromEnv builds an SMTPMailer from SMTP_*/MAIL_* environment
// variables, panicking when a required variable is missing or malformed.
func NewSMTPMailerFromEnv() *SMTPMailer {
	return NewSMTPMailerFromEnvWithFallback("")
}

// NewSMTPMailerFromEnvWithFallback builds an SMTPMailer from environment
// variables, falling back to fallbackTo when MAIL_TO is unset.
func NewSMTPMailerFromEnvWithFallback(fallbackTo string) *SMTPMailer {
	envCfg := config.LoadSMTPConfigWithFallbackTo(fallbackTo)
	return NewSMTPMailer(SMTPConfig{
		Host: envCfg.SMTPHost,
		Port: envCfg.SMTPPort,
		User: envCfg.SMTPUser,
		Pass: envCfg.SMTPPass,
		From: envCfg.MailFrom,
		To:   envCfg.MailTo,
	})
}

// DefaultTo returns the configured fallback recipient address.
func (m *SMTPMailer) DefaultTo() string {
	return m.config.To
}

// SendDigest sends a plain-text, score-free digest email to the default recipient.
func (m *SMTPMailer) SendDigest(ctx context.Context, runAt time.Time, postings []model.JobPosting) error {
	if len(postings) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	subject := fmt.Sprintf("SkipJD Digest %s (%d new postings)", runAt.Format(time.RFC3339), len(postings))
	body := BuildDigestBody(postings)

	message := strings.Join([]string{
		"From: " + m.config.From,
		"To: " + m.config.To,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		body,
	}, "\r\n")

	return m.sendMail(ctx, m.config, m.config.To, []byte(message))
}

// SendEvalDigest sends a multipart/alternative (plain-text + HTML) digest email
// containing evaluated job-posting sections. Empty sections are skipped; if all
// sections are empty, SendEvalDigest is a no-op.
func (m *SMTPMailer) SendEvalDigest(ctx context.Context, to string, runAt time.Time, sections []EvalSection) error {
	total := TotalEvalItems(sections)
	if total == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(to) == "" {
		to = m.config.To
	}

	textBody := BuildEvalDigestText(sections)
	htmlBody, err := BuildEvalDigestHTML(runAt, sections)
	if err != nil {
		return fmt.Errorf("render html digest: %w", err)
	}

	rawSubject := fmt.Sprintf("[skipJD] 오늘의 추천 공고 %s (%d건)", runAt.Format("2006-01-02"), total)
	msg, err := buildMultipartAlternative(m.config.From, to, rawSubject, textBody, htmlBody)
	if err != nil {
		return fmt.Errorf("build multipart message: %w", err)
	}

	return m.sendMail(ctx, m.config, to, msg)
}

// BuildDigestBody renders a plain, score-free digest of postings.
func BuildDigestBody(postings []model.JobPosting) string {
	var b strings.Builder
	for i := range postings {
		posting := &postings[i]
		_, _ = fmt.Fprintf(&b, "[%d]\n", i+1)
		_, _ = fmt.Fprintf(&b, "제목: %s\n", posting.Title)
		_, _ = fmt.Fprintf(&b, "회사: %s\n", posting.Company)
		_, _ = fmt.Fprintf(&b, "마감일: %s\n", posting.ClosingDate)
		_, _ = fmt.Fprintf(&b, "링크: %s\n", posting.URL)

		if i < len(postings)-1 {
			b.WriteString("\n")
		}
	}

	return b.String()
}

func buildMultipartAlternative(from, to, subject, textBody, htmlBody string) ([]byte, error) {
	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)
	boundary := mw.Boundary()

	textHeader := make(textproto.MIMEHeader)
	textHeader.Set("Content-Type", "text/plain; charset=UTF-8")
	textPart, err := mw.CreatePart(textHeader)
	if err != nil {
		return nil, fmt.Errorf("create text part: %w", err)
	}
	if _, err = textPart.Write([]byte(textBody)); err != nil {
		return nil, fmt.Errorf("write text part: %w", err)
	}

	htmlHeader := make(textproto.MIMEHeader)
	htmlHeader.Set("Content-Type", "text/html; charset=UTF-8")
	htmlPart, err := mw.CreatePart(htmlHeader)
	if err != nil {
		return nil, fmt.Errorf("create html part: %w", err)
	}
	if _, err = htmlPart.Write([]byte(htmlBody)); err != nil {
		return nil, fmt.Errorf("write html part: %w", err)
	}

	if err = mw.Close(); err != nil {
		return nil, fmt.Errorf("close multipart writer: %w", err)
	}

	var msg bytes.Buffer
	_, _ = fmt.Fprintf(&msg, "From: %s\r\n", from)
	_, _ = fmt.Fprintf(&msg, "To: %s\r\n", to)
	_, _ = fmt.Fprintf(&msg, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", subject))
	msg.WriteString("MIME-Version: 1.0\r\n")
	_, _ = fmt.Fprintf(&msg, "Content-Type: multipart/alternative; boundary=%q\r\n", boundary)
	msg.WriteString("\r\n")
	msg.Write(bodyBuf.Bytes())

	return msg.Bytes(), nil
}

func sendSMTPMail(ctx context.Context, cfg SMTPConfig, to string, msg []byte) error {
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	dialer := net.Dialer{Timeout: smtpDialTimeout}

	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("dial smtp server %s: %w", addr, err)
	}
	defer func() { _ = conn.Close() }()

	stop := closeConnOnContextDone(ctx, conn)
	defer stop()

	if err = setSMTPDeadline(conn, ctx, smtpIOTimeout); err != nil {
		return fmt.Errorf("set smtp deadline: %w", err)
	}

	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		return fmt.Errorf("create smtp client: %w", err)
	}
	defer func() { _ = client.Close() }()

	ok, _ := client.Extension("STARTTLS")
	if !ok {
		return errors.New("smtp server does not support STARTTLS")
	}
	if err = client.StartTLS(&tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
		return fmt.Errorf("starttls: %w", err)
	}

	auth := smtp.PlainAuth("", cfg.User, cfg.Pass, cfg.Host)
	if err = client.Auth(auth); err != nil {
		return fmt.Errorf("authenticate smtp user: %w", err)
	}

	if err = client.Mail(cfg.From); err != nil {
		return fmt.Errorf("set sender: %w", err)
	}
	if err = client.Rcpt(to); err != nil {
		return fmt.Errorf("set recipient: %w", err)
	}

	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("open smtp data writer: %w", err)
	}
	if _, err := wc.Write(msg); err != nil {
		_ = wc.Close()
		return fmt.Errorf("write smtp message: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("close smtp data writer: %w", err)
	}

	if err := client.Quit(); err != nil {
		return fmt.Errorf("close smtp session: %w", err)
	}

	return nil
}

func setSMTPDeadline(conn net.Conn, ctx context.Context, fallback time.Duration) error {
	deadline := time.Now().Add(fallback)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	return conn.SetDeadline(deadline)
}

func closeConnOnContextDone(ctx context.Context, conn net.Conn) func() {
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	return func() { close(done) }
}
