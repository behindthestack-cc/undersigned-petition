package mailer

import (
	"errors"
	"fmt"
	"net/smtp"
	"os"
	"strings"
	"testing"

	"petition/internal/domain"
)

type captureSend struct {
	Addr string
	Auth smtp.Auth
	From string
	To   []string
	Msg  []byte
}

func captureSendFunc(captured *[]captureSend) SendFunc {
	return func(addr string, a smtp.Auth, from string, to []string, msg []byte) error {
		*captured = append(*captured, captureSend{
			Addr: addr,
			Auth: a,
			From: from,
			To:   to,
			Msg:  msg,
		})
		return nil
	}
}

func failSendFunc(_ string, _ smtp.Auth, _ string, _ []string, _ []byte) error {
	return errors.New("network error")
}

// ---------- Config selection ----------

func TestSelect_zeroOfFive_returnsLogMailer(t *testing.T) {
	clearEnv(t, smtpEnvKeys()...)
	m, err := Select("http://example.com", nil)
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
	if _, ok := m.(logMailer); !ok {
		t.Fatalf("expected logMailer, got %T", m)
	}
}

func TestSelect_fiveOfFive_valid_returnsSMTPMailer(t *testing.T) {
	setValidSMTPEnv(t)
	t.Cleanup(restoreEnv(t))
	m, err := Select("http://example.com", nil)
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
	if _, ok := m.(*Mailer); !ok {
		t.Fatalf("expected *Mailer, got %T", m)
	}
}

func TestSelect_partialConfig_errors(t *testing.T) {
	tests := []struct {
		name  string
		setup func()
	}{
		{name: "only SMTP_HOST", setup: func() { clearEnv(t, smtpEnvKeys()...); os.Setenv("SMTP_HOST", "smtp.example.com") }},
		{name: "four of five", setup: func() { setValidSMTPEnv(t); os.Unsetenv("SMTP_PASSWORD") }},
		{name: "one of five", setup: func() { clearEnv(t, smtpEnvKeys()...); os.Setenv("SMTP_PORT", "587") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.setup()
			t.Cleanup(restoreEnv(t))
			_, err := Select("http://example.com", nil)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), "partial SMTP config") {
				t.Fatalf("error should mention 'partial SMTP config', got: %v", err)
			}
		})
	}
}

func TestSelect_badPort_errors(t *testing.T) {
	setValidSMTPEnv(t)
	t.Cleanup(restoreEnv(t))
	os.Setenv("SMTP_PORT", "not-a-number")
	_, err := Select("http://example.com", nil)
	if err == nil {
		t.Fatal("expected error for unparseable port")
	}
}

func TestSelect_port465_errors(t *testing.T) {
	setValidSMTPEnv(t)
	t.Cleanup(restoreEnv(t))
	os.Setenv("SMTP_PORT", "465")
	_, err := Select("http://example.com", nil)
	if err == nil {
		t.Fatal("expected error for port 465")
	}
	if !strings.Contains(err.Error(), "465") {
		t.Fatalf("error should mention port 465, got: %v", err)
	}
}

func TestSelect_smtpWithEmptySiteURL_errors(t *testing.T) {
	setValidSMTPEnv(t)
	t.Cleanup(restoreEnv(t))
	_, err := Select("", nil)
	if err == nil {
		t.Fatal("expected error for empty SITE_URL")
	}
	if !strings.Contains(err.Error(), "SITE_URL") {
		t.Fatalf("error should mention SITE_URL, got: %v", err)
	}
}

// ---------- Send behavior ----------

func TestMailer_SendConfirmation(t *testing.T) {
	var captured []captureSend
	m := &Mailer{
		config: Config{
			Host:    "email-smtp.us-east-1.amazonaws.com",
			Port:    587,
			From:    "petition@example.com",
			SiteURL: "https://petition.example.com",
		},
		sendFunc: captureSendFunc(&captured),
	}

	err := m.SendConfirmation("user@example.com", "abc123", "def456", "en")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(captured) != 1 {
		t.Fatalf("expected 1 send, got %d", len(captured))
	}
	c := captured[0]

	expectAddr := "email-smtp.us-east-1.amazonaws.com:587"
	if c.Addr != expectAddr {
		t.Errorf("addr: want %q, got %q", expectAddr, c.Addr)
	}
	if c.From != "petition@example.com" {
		t.Errorf("from: want %q, got %q", "petition@example.com", c.From)
	}
	if len(c.To) != 1 || c.To[0] != "user@example.com" {
		t.Errorf("to: want [user@example.com], got %v", c.To)
	}
	if c.Auth == nil {
		t.Error("auth should not be nil")
	}

	msg := string(c.Msg)
	if !strings.Contains(msg, "Subject: Confirm your signature") {
		t.Errorf("message should contain subject 'Confirm your signature', got: %s", msg)
	}
	if !strings.Contains(msg, "From: petition@example.com") {
		t.Errorf("message should contain From header, got: %s", msg)
	}
	if !strings.Contains(msg, "To: <user@example.com>") {
		t.Errorf("message should contain To header, got: %s", msg)
	}
	if !strings.Contains(msg, "https://petition.example.com/en/confirm?token=abc123") {
		t.Errorf("message should contain confirm link, got: %s", msg)
	}
	if !strings.Contains(msg, "https://petition.example.com/en/withdraw?token=def456") {
		t.Errorf("message should contain withdraw link, got: %s", msg)
	}
	if strings.Contains(msg, "Reply-To:") {
		t.Errorf("message should not contain Reply-To when not configured, got: %s", msg)
	}
}

func TestMailer_SendAlreadySigned(t *testing.T) {
	var captured []captureSend
	m := &Mailer{
		config:   Config{Host: "smtp.example.com", Port: 587, From: "petition@example.com"},
		sendFunc: captureSendFunc(&captured),
	}

	err := m.SendAlreadySigned("user@example.com", "en")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(captured) != 1 {
		t.Fatalf("expected 1 send, got %d", len(captured))
	}
	msg := string(captured[0].Msg)
	if !strings.Contains(msg, "Subject: Already signed") {
		t.Errorf("subject mismatch, got: %s", msg)
	}
}

func TestMailer_SendAlreadyOnFile(t *testing.T) {
	var captured []captureSend
	m := &Mailer{
		config:   Config{Host: "smtp.example.com", Port: 587, From: "petition@example.com"},
		sendFunc: captureSendFunc(&captured),
	}

	err := m.SendAlreadyOnFile("user@example.com", "en")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(captured) != 1 {
		t.Fatalf("expected 1 send, got %d", len(captured))
	}
	msg := string(captured[0].Msg)
	if !strings.Contains(msg, "Subject: Signature already on file") {
		t.Errorf("subject mismatch, got: %s", msg)
	}
}

func TestMailer_SendError_returned(t *testing.T) {
	m := &Mailer{
		config:   Config{Host: "smtp.example.com", Port: 587, From: "petition@example.com"},
		sendFunc: failSendFunc,
	}

	err := m.SendConfirmation("user@example.com", "t1", "t2", "en")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "network error") {
		t.Fatalf("expected 'network error', got: %v", err)
	}

	err = m.SendAlreadySigned("user@example.com", "en")
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	err = m.SendAlreadyOnFile("user@example.com", "en")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestMailer_FromName(t *testing.T) {
	var captured []captureSend
	m := &Mailer{
		config: Config{
			Host:     "smtp.example.com",
			Port:     587,
			From:     "petition@example.com",
			FromName: "Petition Team",
		},
		sendFunc: captureSendFunc(&captured),
	}

	m.SendConfirmation("user@example.com", "t1", "t2", "en")
	if len(captured) != 1 {
		t.Fatalf("expected 1 send, got %d", len(captured))
	}
	msg := string(captured[0].Msg)
	if !strings.Contains(msg, "From: Petition Team <petition@example.com>") {
		t.Errorf("expected From with name, got: %s", msg)
	}
}

func TestMailer_ReplyTo(t *testing.T) {
	var captured []captureSend
	m := &Mailer{
		config: Config{
			Host:    "smtp.example.com",
			Port:    587,
			From:    "petition@example.com",
			ReplyTo: "support@example.com",
		},
		sendFunc: captureSendFunc(&captured),
	}

	m.SendConfirmation("user@example.com", "t1", "t2", "en")
	if len(captured) != 1 {
		t.Fatalf("expected 1 send, got %d", len(captured))
	}
	msg := string(captured[0].Msg)
	if !strings.Contains(msg, "Reply-To: support@example.com") {
		t.Errorf("expected Reply-To header, got: %s", msg)
	}
}

// ---------- Multipart / alternative ----------

func TestMailer_multipartAlternative_containsBothParts(t *testing.T) {
	tests := []struct {
		name   string
		bodyFn func(m *Mailer) error
		wantCT string // expected CTA button href substring (empty if none expected)
	}{
		{
			name: "confirmation",
			bodyFn: func(m *Mailer) error {
				return m.SendConfirmation("a@b.com", "tok1", "tok2", "en")
			},
			wantCT: "Confirm signature",
		},
		{
			name: "already_signed",
			bodyFn: func(m *Mailer) error {
				return m.SendAlreadySigned("a@b.com", "en")
			},
		},
		{
			name: "already_on_file",
			bodyFn: func(m *Mailer) error {
				return m.SendAlreadyOnFile("a@b.com", "en")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var captured []captureSend
			m := &Mailer{
				config:   Config{Host: "s.example.com", Port: 587, From: "f@e.com", SiteURL: "https://p.org"},
				sendFunc: captureSendFunc(&captured),
			}

			if err := tt.bodyFn(m); err != nil {
				t.Fatalf("send error: %v", err)
			}

			msg := string(captured[0].Msg)

			if !strings.Contains(msg, "Content-Type: multipart/alternative;") {
				t.Error("message is not multipart/alternative")
			}
			if !strings.Contains(msg, "Content-Type: text/plain; charset=\"UTF-8\"") {
				t.Error("missing text/plain part")
			}
			if !strings.Contains(msg, "Content-Type: text/html; charset=\"UTF-8\"") {
				t.Error("missing text/html part")
			}
			if !strings.Contains(msg, "<!DOCTYPE html>") {
				t.Error("HTML part missing DOCTYPE")
			}
			if !strings.Contains(msg, "</html>") {
				t.Error("HTML part missing closing html tag")
			}
			if !strings.Contains(msg, "Petition") {
				t.Error("HTML part missing wordmark/header")
			}
			if !strings.Contains(msg, "MIME-Version: 1.0") {
				t.Error("missing MIME-Version header")
			}

			if tt.name == "confirmation" {
				if !strings.Contains(msg, "/confirm?token=tok1") {
					t.Error("text/HTML parts missing confirm URL")
				}
				if !strings.Contains(msg, "/withdraw?token=tok2") {
					t.Error("text/HTML parts missing withdraw URL")
				}
				if !strings.Contains(msg, tt.wantCT) {
					t.Errorf("HTML part missing CTA button: %q", tt.wantCT)
				}
			}
		})
	}
}

// ---------- Locale-aware rendering ----------

// testRenderer returns hardcoded English for every email.* key, used to verify
// the mailer calls through the renderer when one is set.
func testRenderer(_ string, key string, data ...any) string {
	msgs := map[string]string{
		"email.confirmation.subject":      "Confirm your signature",
		"email.confirmation.body.text":    "Please confirm: {{.SiteURL}}{{.LocalePrefix}}/confirm?token={{.Token}}",
		"email.confirmation.body.html":    "<a href=\"{{.SiteURL}}{{.LocalePrefix}}/confirm?token={{.Token}}\">confirm</a>",
		"email.already_signed.subject":    "Already signed",
		"email.already_signed.body.text":  "You have already signed.",
		"email.already_signed.body.html":  "<p>Already signed</p>",
		"email.already_on_file.subject":   "Already on file",
		"email.already_on_file.body.text": "Already on file.",
		"email.already_on_file.body.html": "<p>Already on file</p>",
	}
	msg, ok := msgs[key]
	if !ok {
		return "[missing:" + key + "]"
	}
	if len(data) > 0 {
		tmplData := make(map[string]any, len(data)/2)
		for i := 0; i < len(data); i += 2 {
			if k, ok := data[i].(string); ok {
				tmplData[k] = data[i+1]
			}
		}
		return simpleRender(msg, tmplData)
	}
	return msg
}

// simpleRender replaces {{.Key}} placeholders with values from data.
func simpleRender(tmpl string, data map[string]any) string {
	result := tmpl
	for k, v := range data {
		result = strings.ReplaceAll(result, "{{."+k+"}}", fmt.Sprint(v))
	}
	return result
}

func TestMailer_SendConfirmation_localePrefixInLinks(t *testing.T) {
	cases := []struct {
		locale string
		want   string
	}{
		{locale: "en", want: "/en/confirm?token="},
		{locale: "de", want: "/de/confirm?token="},
		{locale: "fr", want: "/fr/confirm?token="},
	}
	for _, c := range cases {
		t.Run(c.locale, func(t *testing.T) {
			var captured []captureSend
			m := &Mailer{
				config:   Config{Host: "s.example.com", Port: 587, From: "f@e.com", SiteURL: "https://p.org"},
				sendFunc: captureSendFunc(&captured),
			}
			m.SendConfirmation("a@b.com", "tok", "wd", c.locale)
			msg := string(captured[0].Msg)
			if !strings.Contains(msg, c.want) {
				t.Errorf("confirmation link with locale %q: want %q in body\ngot: %s", c.locale, c.want, msg)
			}
			if !strings.Contains(msg, "/"+c.locale+"/withdraw?token=wd") {
				t.Errorf("withdraw link with locale %q missing\ngot: %s", c.locale, msg)
			}
		})
	}
}

func TestMailer_SendConfirmation_rendererUsedWhenSet(t *testing.T) {
	var captured []captureSend
	m := &Mailer{
		config:   Config{Host: "s.example.com", Port: 587, From: "f@e.com", SiteURL: "https://p.org"},
		sendFunc: captureSendFunc(&captured),
		renderer: testRenderer,
	}

	m.SendConfirmation("a@b.com", "tok", "wd", "de")
	msg := string(captured[0].Msg)

	if !strings.Contains(msg, "Subject: Confirm your signature") {
		t.Errorf("subject should come from renderer, got: %s", msg)
	}
	if !strings.Contains(msg, "/de/confirm?token=tok") {
		t.Errorf("link should use de prefix, got: %s", msg)
	}
}

func TestMailer_SendAlreadySigned_rendererUsedWhenSet(t *testing.T) {
	var captured []captureSend
	m := &Mailer{
		config:   Config{Host: "s.example.com", Port: 587, From: "f@e.com"},
		sendFunc: captureSendFunc(&captured),
		renderer: testRenderer,
	}

	m.SendAlreadySigned("a@b.com", "fr")
	msg := string(captured[0].Msg)

	if !strings.Contains(msg, "Subject: Already signed") {
		t.Errorf("subject should come from renderer, got: %s", msg)
	}
}

func TestMailer_SendAlreadyOnFile_rendererUsedWhenSet(t *testing.T) {
	var captured []captureSend
	m := &Mailer{
		config:   Config{Host: "s.example.com", Port: 587, From: "f@e.com"},
		sendFunc: captureSendFunc(&captured),
		renderer: testRenderer,
	}

	m.SendAlreadyOnFile("a@b.com", "de")
	msg := string(captured[0].Msg)

	if !strings.Contains(msg, "Subject: Already on file") {
		t.Errorf("subject should come from renderer, got: %s", msg)
	}
}

// ---------- Helpers ----------

func smtpEnvKeys() []string {
	return []string{"SMTP_HOST", "SMTP_PORT", "SMTP_USERNAME", "SMTP_PASSWORD", "SMTP_FROM", "SMTP_FROM_NAME", "SMTP_REPLY_TO"}
}

func clearEnv(t *testing.T, keys ...string) {
	t.Helper()
	for _, k := range keys {
		os.Unsetenv(k)
	}
}

func setValidSMTPEnv(t *testing.T) {
	t.Helper()
	clearEnv(t, smtpEnvKeys()...)
	os.Setenv("SMTP_HOST", "email-smtp.us-east-1.amazonaws.com")
	os.Setenv("SMTP_PORT", "587")
	os.Setenv("SMTP_USERNAME", "AKIA-test")
	os.Setenv("SMTP_PASSWORD", "secret")
	os.Setenv("SMTP_FROM", "petition@example.com")
}

func restoreEnv(t *testing.T) func() {
	t.Helper()
	snap := make(map[string]string)
	for _, k := range smtpEnvKeys() {
		snap[k] = os.Getenv(k)
	}
	return func() {
		for k, v := range snap {
			if v != "" {
				os.Setenv(k, v)
			} else {
				os.Unsetenv(k)
			}
		}
	}
}

// TestSelect_partialWithMissingKeys checks that the error message lists the missing vars.
func TestSelect_partialWithMissingKeys(t *testing.T) {
	clearEnv(t, smtpEnvKeys()...)
	os.Setenv("SMTP_HOST", "smtp.example.com")
	os.Setenv("SMTP_USERNAME", "user")
	t.Cleanup(restoreEnv(t))

	_, err := Select("http://example.com", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	for _, want := range []string{"SMTP_PORT", "SMTP_PASSWORD", "SMTP_FROM"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error should mention %s, got: %s", want, msg)
		}
	}
}

// TestSelect_allValidWithFromNameAndReplyTo configures SMTP_FROM_NAME and SMTP_REPLY_TO and
// verifies mailer config picks them up (the Select function reads them from env).
func TestSelect_withOptionalEnv(t *testing.T) {
	setValidSMTPEnv(t)
	os.Setenv("SMTP_FROM_NAME", "Petition Team")
	os.Setenv("SMTP_REPLY_TO", "reply@example.com")
	t.Cleanup(restoreEnv(t))

	m, err := Select("https://example.com", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	mm, ok := m.(*Mailer)
	if !ok {
		t.Fatalf("expected *Mailer, got %T", m)
	}
	if mm.config.FromName != "Petition Team" {
		t.Errorf("FromName: want Petition Team, got %q", mm.config.FromName)
	}
	if mm.config.ReplyTo != "reply@example.com" {
		t.Errorf("ReplyTo: want reply@example.com, got %q", mm.config.ReplyTo)
	}
}

// TestSelect_allEnvWithNameExcludesSiteURL is a regression: SMTP with SITE_URL missing should fail
// even when all SMTP env vars including optional ones are set.
func TestSelect_allEnvNoSiteURL(t *testing.T) {
	setValidSMTPEnv(t)
	os.Setenv("SMTP_FROM_NAME", "Test")
	os.Setenv("SMTP_REPLY_TO", "test@example.com")
	t.Cleanup(restoreEnv(t))

	_, err := Select("", nil)
	if err == nil {
		t.Fatal("expected error for empty SITE_URL")
	}
}

// TestMailer_interface contains a table-drive test that checks all three EmailKinds produce
// the correct subject, Confirm/Withdraw URLs (when applicable), transport args, and that
// a failing sendFunc returns the error for all three kinds.
func TestMailer_interface(t *testing.T) {
	tests := []struct {
		name    string
		action  func(m domain.Mailer) error
		wantSub string   // substring expected in Subject line
		wantBdy []string // substrings expected in body
	}{
		{
			name:    "confirmation",
			action:  func(m domain.Mailer) error { return m.SendConfirmation("a@b.com", "tok1", "tok2", "en") },
			wantSub: "Subject: Confirm your signature",
			wantBdy: []string{"/confirm?token=tok1", "/withdraw?token=tok2"},
		},
		{
			name:    "already_signed",
			action:  func(m domain.Mailer) error { return m.SendAlreadySigned("a@b.com", "en") },
			wantSub: "Subject: Already signed",
		},
		{
			name:    "already_on_file",
			action:  func(m domain.Mailer) error { return m.SendAlreadyOnFile("a@b.com", "en") },
			wantSub: "Subject: Signature already on file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var captured []captureSend
			m := &Mailer{
				config:   Config{Host: "s.example.com", Port: 587, From: "f@e.com", SiteURL: "https://p.org"},
				sendFunc: captureSendFunc(&captured),
			}

			if err := tt.action(m); err != nil {
				t.Fatalf("send error: %v", err)
			}
			if len(captured) != 1 {
				t.Fatalf("expected 1 send, got %d", len(captured))
			}
			msg := string(captured[0].Msg)

			if !strings.Contains(msg, tt.wantSub) {
				t.Errorf("missing subject %q in:\n%s", tt.wantSub, msg)
			}
			for _, w := range tt.wantBdy {
				if !strings.Contains(msg, w) {
					t.Errorf("missing body content %q in:\n%s", w, msg)
				}
			}

			// Transport args
			if captured[0].Addr != "s.example.com:587" {
				t.Errorf("addr: want s.example.com:587, got %q", captured[0].Addr)
			}
			if captured[0].From != "f@e.com" {
				t.Errorf("from: want f@e.com, got %q", captured[0].From)
			}
		})
	}
}

// TestMailer_sendError_allKinds verifies a failing sendFunc returns an error for each kind.
func TestMailer_sendError_allKinds(t *testing.T) {
	m := &Mailer{
		config:   Config{Host: "s.example.com", Port: 587, From: "f@e.com", SiteURL: "https://p.org"},
		sendFunc: failSendFunc,
	}

	kinds := []struct {
		name string
		fn   func() error
	}{
		{"confirmation", func() error { return m.SendConfirmation("a@b.com", "t1", "t2", "en") }},
		{"already_signed", func() error { return m.SendAlreadySigned("a@b.com", "en") }},
		{"already_on_file", func() error { return m.SendAlreadyOnFile("a@b.com", "en") }},
	}
	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) {
			err := k.fn()
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), "network error") {
				t.Fatalf("expected 'network error', got: %v", err)
			}
		})
	}
}

// TestMailer_missingSiteURLInBody confirms that when SiteURL ends without trailing slash,
// the built URLs don't double up slashes.
func TestMailer_URLs_noDoubleSlash(t *testing.T) {
	var captured []captureSend
	m := &Mailer{
		config:   Config{Host: "s.example.com", Port: 587, From: "f@e.com", SiteURL: "https://example.com"},
		sendFunc: captureSendFunc(&captured),
	}

	m.SendConfirmation("a@b.com", "tok", "wd", "en")
	msg := string(captured[0].Msg)

	if strings.Contains(msg, "https://example.com//confirm") {
		t.Error("double slash in confirm URL")
	}
	if strings.Contains(msg, "https://example.com//withdraw") {
		t.Error("double slash in withdraw URL")
	}

	if !strings.Contains(msg, "https://example.com/en/confirm?token=tok") {
		t.Errorf("confirm URL not formatted correctly, got: %s", msg)
	}
}
