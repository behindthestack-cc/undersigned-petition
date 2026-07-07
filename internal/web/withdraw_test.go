package web_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// signConfirmAndGetWithdrawalToken signs, confirms, and returns the withdrawal token from the spy.
func signConfirmAndGetWithdrawalToken(t *testing.T, app *testhelper.App, email string) string {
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
		t.Fatalf("worker: %v", err)
	}

	calls := app.Mailer.CallsTo(email)
	if len(calls) == 0 {
		t.Fatalf("no emails sent to %s", email)
	}
	withdrawalToken := calls[0].WithdrawalToken
	if withdrawalToken == "" {
		t.Fatal("confirmation email missing withdrawal token")
	}

	// Confirm the signature
	if _, err := app.ConfirmationService.Confirm(calls[0].Token); err != nil {
		t.Fatalf("confirm: %v", err)
	}

	return withdrawalToken
}

func TestWithdraw_confirmationEmailIncludesWithdrawalToken(t *testing.T) {
	app := testhelper.NewApp(t)

	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Test User"},
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken},
	}
	postForm(app, "/en/sign", form, cookies)
	app.Worker.Step(context.Background()) //nolint:errcheck

	calls := app.Mailer.CallsTo("alice@example.com")
	if len(calls) == 0 {
		t.Fatal("no confirmation email sent")
	}
	if calls[0].WithdrawalToken == "" {
		t.Error("confirmation email does not include withdrawal token")
	}
}

func TestWithdraw_pageShowsConfirmation(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/withdraw?token=sometoken", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Confirm withdrawal") || !strings.Contains(rr.Body.String(), `action="/en/withdraw"`) {
		t.Errorf("withdraw page missing confirmation form\ngot: %s", rr.Body.String())
	}
}

func TestWithdraw_happyPath(t *testing.T) {
	app := testhelper.NewApp(t)
	withdrawalToken := signConfirmAndGetWithdrawalToken(t, app, "alice@example.com")

	// GET /withdraw — show confirmation page
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/withdraw?token="+withdrawalToken, nil)
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /withdraw: status = %d", rr.Code)
	}
	cookies := rr.Result().Cookies()
	var csrfToken string
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			csrfToken = c.Value
		}
	}

	// POST /withdraw — execute withdrawal
	form := url.Values{
		"csrf_token": {csrfToken},
		"token":      {withdrawalToken},
	}
	rrPost := postForm(app, "/en/withdraw", form, cookies)
	if rrPost.Code != http.StatusOK {
		t.Fatalf("POST /withdraw: status = %d\nbody: %s", rrPost.Code, rrPost.Body.String())
	}
	if !strings.Contains(rrPost.Body.String(), "deleted") {
		t.Errorf("withdraw success page missing 'deleted'\ngot: %s", rrPost.Body.String())
	}

	// PII is gone
	var name, email sql.NullString
	var country, profession, comment sql.NullString
	if err := app.DB.QueryRow(
		`SELECT name, email, country, profession, comment FROM signatures WHERE id = (SELECT id FROM signatures LIMIT 1)`,
	).Scan(&name, &email, &country, &profession, &comment); err != nil {
		t.Fatal(err)
	}
	if email.Valid {
		t.Errorf("email should be NULL after withdrawal, got %q", email.String)
	}
	if country.Valid || profession.Valid || comment.Valid {
		t.Error("optional PII fields should be NULL after withdrawal")
	}

	// Tombstone exists
	var tombstoneCount int
	if err := app.DB.QueryRow(`SELECT COUNT(*) FROM tombstones`).Scan(&tombstoneCount); err != nil {
		t.Fatal(err)
	}
	if tombstoneCount != 1 {
		t.Errorf("tombstone count = %d, want 1", tombstoneCount)
	}

	// Confirmed count decremented
	var count int
	if err := app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("confirmed_count = %d after withdrawal, want 0", count)
	}
}

func TestWithdraw_reSignAfterWithdrawal_createsFreshSignature(t *testing.T) {
	app := testhelper.NewApp(t)
	withdrawalToken := signConfirmAndGetWithdrawalToken(t, app, "alice@example.com")

	// Withdraw
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"csrf_token": {csrfToken},
		"token":      {withdrawalToken},
	}
	rrPost := postForm(app, "/en/withdraw", form, cookies)
	if rrPost.Code != http.StatusOK {
		t.Fatalf("POST /withdraw: status = %d", rrPost.Code)
	}

	// Re-sign with same email — should create a fresh pending signature
	bodyAfter := signWithEmail(t, app, "alice@example.com")
	if !strings.Contains(bodyAfter, "check your email") {
		t.Errorf("re-sign after withdrawal: expected 'check your email'\ngot: %s", bodyAfter)
	}

	// New pending signature exists
	var pendingCount int
	if err := app.DB.QueryRow(
		`SELECT COUNT(*) FROM signatures WHERE status = 'pending' AND email = 'alice@example.com'`,
	).Scan(&pendingCount); err != nil {
		t.Fatal(err)
	}
	if pendingCount != 1 {
		t.Errorf("pending signatures = %d after re-sign, want 1", pendingCount)
	}
}

func TestWithdraw_invalidToken(t *testing.T) {
	app := testhelper.NewApp(t)

	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"csrf_token": {csrfToken},
		"token":      {"notarealtoken"},
	}
	rr := postForm(app, "/en/withdraw", form, cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "invalid") {
		t.Errorf("invalid token page should mention 'invalid'\ngot: %s", rr.Body.String())
	}
}
