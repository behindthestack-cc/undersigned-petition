package mailer

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/smtp"
	"os"
	"strconv"
	"strings"

	"petition/internal/domain"
)

type SendFunc func(addr string, a smtp.Auth, from string, to []string, msg []byte) error

type Config struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	FromName string
	ReplyTo  string
	SiteURL  string
}

type Mailer struct {
	config   Config
	sendFunc SendFunc
}

var _ domain.Mailer = (*Mailer)(nil)

func New(config Config, sendFunc SendFunc) *Mailer {
	return &Mailer{config: config, sendFunc: sendFunc}
}

func Select(siteURL string) (domain.Mailer, error) {
	host := os.Getenv("SMTP_HOST")
	portStr := os.Getenv("SMTP_PORT")
	username := os.Getenv("SMTP_USERNAME")
	password := os.Getenv("SMTP_PASSWORD")
	from := os.Getenv("SMTP_FROM")

	required := []struct {
		name  string
		value string
	}{
		{"SMTP_HOST", host},
		{"SMTP_PORT", portStr},
		{"SMTP_USERNAME", username},
		{"SMTP_PASSWORD", password},
		{"SMTP_FROM", from},
	}

	var missing []string
	set := 0
	for _, r := range required {
		if r.value != "" {
			set++
		} else {
			missing = append(missing, r.name)
		}
	}

	switch set {
	case 0:
		return logMailer{}, nil
	case 5:
	default:
		return nil, fmt.Errorf("partial SMTP config: %d of 5 required vars set, missing: %s", set, strings.Join(missing, ", "))
	}

	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("invalid SMTP_PORT: %q", portStr)
	}

	if port == 465 {
		return nil, fmt.Errorf("SMTP_PORT 465 (implicit TLS) is not supported; use 587 (STARTTLS)")
	}

	if siteURL == "" {
		return nil, fmt.Errorf("SITE_URL must be set when SMTP is configured")
	}

	config := Config{
		Host:     host,
		Port:     port,
		Username: username,
		Password: password,
		From:     from,
		FromName: os.Getenv("SMTP_FROM_NAME"),
		ReplyTo:  os.Getenv("SMTP_REPLY_TO"),
		SiteURL:  siteURL,
	}

	return New(config, smtp.SendMail), nil
}

type logMailer struct{}

func (logMailer) SendConfirmation(address, _, _ string) error {
	log.Printf("MAIL confirmation → %s (SES not configured)", address)
	return nil
}

func (logMailer) SendAlreadySigned(address string) error {
	log.Printf("MAIL already_signed → %s (SES not configured)", address)
	return nil
}

func (logMailer) SendAlreadyOnFile(address string) error {
	log.Printf("MAIL already_on_file → %s (SES not configured)", address)
	return nil
}

func makeBoundary() string {
	var buf [16]byte
	rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func htmlWrapper(content string) string {
	return `<!DOCTYPE html>
<html>
<head><meta charset="UTF-8"></head>
<body style="margin:0;padding:0;background:#f4f4f4;font-family:Arial,sans-serif;">
<div style="max-width:600px;margin:40px auto;background:#fff;border-radius:8px;overflow:hidden;box-shadow:0 2px 8px rgba(0,0,0,0.1);">
<div style="background:#1f2937;padding:24px;text-align:center;">
<h1 style="color:#fff;margin:0;font-size:24px;">Petition</h1>
</div>
<div style="padding:32px;">` + content + `
</div>
</div>
</body>
</html>`
}

func (m *Mailer) SendConfirmation(address, confirmToken, withdrawalToken string) error {
	subject := "Confirm your signature"
	textBody := fmt.Sprintf(
		"Please confirm your signature by clicking this link:\n%s/confirm?token=%s\n\nTo withdraw your signature, click this link:\n%s/withdraw?token=%s",
		m.config.SiteURL, confirmToken, m.config.SiteURL, withdrawalToken,
	)
	htmlBody := htmlWrapper(fmt.Sprintf(
		`<p style="font-size:16px;color:#333;line-height:1.5;">Please confirm your signature by clicking the button below.</p>
<div style="text-align:center;margin:24px 0;">
<a href="%s/confirm?token=%s" style="display:inline-block;background:#bfd7ff;color:#000;padding:12px 32px;text-decoration:none;border-radius:4px;font-size:16px;font-weight:bold;">Confirm signature</a>
</div>
<p style="font-size:14px;color:#666;">To withdraw your signature, <a href="%s/withdraw?token=%s" style="color:#1f2937;">click here</a>.</p>`,
		m.config.SiteURL, confirmToken, m.config.SiteURL, withdrawalToken,
	))
	msg := m.buildMessage(address, subject, textBody, htmlBody)
	return m.send(address, msg)
}

func (m *Mailer) SendAlreadySigned(address string) error {
	subject := "Already signed"
	textBody := "You have already signed this petition."
	htmlBody := htmlWrapper(`<p style="font-size:16px;color:#333;line-height:1.5;">You have already signed this petition.</p>`)
	msg := m.buildMessage(address, subject, textBody, htmlBody)
	return m.send(address, msg)
}

func (m *Mailer) SendAlreadyOnFile(address string) error {
	subject := "Signature already on file"
	textBody := "Your signature is already on file."
	htmlBody := htmlWrapper(`<p style="font-size:16px;color:#333;line-height:1.5;">Your signature is already on file.</p>`)
	msg := m.buildMessage(address, subject, textBody, htmlBody)
	return m.send(address, msg)
}

func (m *Mailer) buildMessage(to, subject, textBody, htmlBody string) []byte {
	boundary := makeBoundary()
	var b strings.Builder

	if m.config.FromName != "" {
		b.WriteString(fmt.Sprintf("From: %s <%s>\r\n", m.config.FromName, m.config.From))
	} else {
		b.WriteString(fmt.Sprintf("From: %s\r\n", m.config.From))
	}

	b.WriteString(fmt.Sprintf("To: <%s>\r\n", to))
	b.WriteString(fmt.Sprintf("Subject: %s\r\n", subject))

	if m.config.ReplyTo != "" {
		b.WriteString(fmt.Sprintf("Reply-To: %s\r\n", m.config.ReplyTo))
	}

	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=%s\r\n", boundary))
	b.WriteString("\r\n")

	b.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	b.WriteString("Content-Type: text/plain; charset=\"UTF-8\"\r\n")
	b.WriteString("\r\n")
	b.WriteString(textBody)
	b.WriteString("\r\n")

	b.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	b.WriteString("Content-Type: text/html; charset=\"UTF-8\"\r\n")
	b.WriteString("\r\n")
	b.WriteString(htmlBody)
	b.WriteString("\r\n")

	b.WriteString(fmt.Sprintf("--%s--\r\n", boundary))

	return []byte(b.String())
}

func (m *Mailer) send(to string, msg []byte) error {
	addr := fmt.Sprintf("%s:%d", m.config.Host, m.config.Port)
	auth := smtp.PlainAuth("", m.config.Username, m.config.Password, m.config.Host)
	if err := m.sendFunc(addr, auth, m.config.From, []string{to}, msg); err != nil {
		log.Printf("smtp send to %s: %v", to, err)
		return err
	}
	return nil
}