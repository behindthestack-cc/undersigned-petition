package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"petition/internal/testhelper"
)

// signAndGetToken signs, runs the email worker, and returns the confirmation token from the spy.
func signAndGetToken(t *testing.T, app *testhelper.App, email string) string {
	t.Helper()

	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Test User"},
		"email":      {email},
		"csrf_token": {csrfToken},
	}
	rr := postForm(app, "/en/sign", form, cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("sign: status = %d", rr.Code)
	}

	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step: %v", err)
	}

	calls := app.Mailer.CallsTo(email)
	if len(calls) == 0 {
		t.Fatalf("no confirmation email sent to %s", email)
	}
	return calls[0].Token
}

func TestConfirm_happyPath(t *testing.T) {
	app := testhelper.NewApp(t)
	token := signAndGetToken(t, app, "alice@example.com")

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/confirm?token="+token, nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("confirm: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "confirmed") {
		t.Errorf("confirm page does not mention 'confirmed'\ngot: %s", rr.Body.String())
	}

	// Signature is now confirmed
	var status string
	if err := app.DB.QueryRow(
		`SELECT status FROM signatures WHERE email = ?`, "alice@example.com",
	).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "confirmed" {
		t.Errorf("status = %q, want confirmed", status)
	}

	// Confirmed count incremented
	var count int
	if err := app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("confirmed_count = %d, want 1", count)
	}

	// Public page shows count = 1
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr2, req2)
	if !strings.Contains(rr2.Body.String(), "1 person has signed") {
		t.Errorf("public page does not show '1 person has signed'\ngot: %s", rr2.Body.String())
	}
}

func TestConfirm_singleUse(t *testing.T) {
	app := testhelper.NewApp(t)
	token := signAndGetToken(t, app, "alice@example.com")

	// First confirm
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/confirm?token="+token, nil)
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("first confirm: status = %d", rr.Code)
	}

	// Second confirm with same token
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/en/confirm?token="+token, nil)
	app.Handler.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("second confirm: status = %d", rr2.Code)
	}
	if !strings.Contains(rr2.Body.String(), "already") {
		t.Errorf("second confirm page should mention 'already'\ngot: %s", rr2.Body.String())
	}

	// Count should still be 1 (not double-counted)
	var count int
	if err := app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("confirmed_count = %d, want 1 (not double-counted)", count)
	}
}

func TestConfirm_expiredToken(t *testing.T) {
	app := testhelper.NewApp(t)
	token := signAndGetToken(t, app, "alice@example.com")

	// Advance clock past token TTL (7 days)
	app.Clock.Advance(8 * 24 * time.Hour)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/confirm?token="+token, nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expired confirm: status = %d", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "expired") && !strings.Contains(body, "new confirmation") {
		t.Errorf("expired page should mention expiry or resend\ngot: %s", body)
	}
	// Resend form should be present
	if !strings.Contains(body, `action="/en/confirm/resend"`) {
		t.Errorf("expired page missing resend form\ngot: %s", body)
	}
}

func TestConfirm_resendAfterExpiry(t *testing.T) {
	app := testhelper.NewApp(t)
	token := signAndGetToken(t, app, "alice@example.com")

	// Expire the token
	app.Clock.Advance(8 * 24 * time.Hour)

	// GET /confirm shows expired + resend form
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/confirm?token="+token, nil)
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expired confirm: status = %d", rr.Code)
	}
	cookies := rr.Result().Cookies()
	var csrfToken string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			csrfToken = c.Value
		}
	}

	// POST /confirm/resend
	form := url.Values{
		"csrf_token": {csrfToken},
		"token":      {token},
	}
	rrResend := postForm(app, "/en/confirm/resend", form, cookies)
	if rrResend.Code != http.StatusOK {
		t.Fatalf("resend: status = %d\nbody: %s", rrResend.Code, rrResend.Body.String())
	}
	if !strings.Contains(rrResend.Body.String(), "new confirmation email") {
		t.Errorf("resend response missing expected text\ngot: %s", rrResend.Body.String())
	}

	// New email sent
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step: %v", err)
	}
	calls := app.Mailer.CallsTo("alice@example.com")
	if len(calls) < 2 {
		t.Fatalf("expected at least 2 emails (original + resend), got %d", len(calls))
	}
	newToken := calls[len(calls)-1].Token
	if newToken == token {
		t.Error("resent token should be different from the original")
	}

	// New token can confirm the signature
	rr3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "/en/confirm?token="+newToken, nil)
	app.Handler.ServeHTTP(rr3, req3)
	if !strings.Contains(rr3.Body.String(), "confirmed") {
		t.Errorf("new token did not confirm\ngot: %s", rr3.Body.String())
	}

	var count int
	if err := app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("confirmed_count = %d, want 1", count)
	}
}

func TestConfirm_invalidToken(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/confirm?token=notarealtoken", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "invalid") {
		t.Errorf("invalid token page should mention 'invalid'\ngot: %s", rr.Body.String())
	}
}
