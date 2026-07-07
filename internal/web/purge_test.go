package web_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

const purgeConfirmPhrase = "purge all signatures"

func seedConfirmedSignature(t *testing.T, app *testhelper.App, email string) {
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
	if _, err := app.ConfirmationService.Confirm(calls[len(calls)-1].Token); err != nil {
		t.Fatalf("confirm: %v", err)
	}
}

func TestPurge_requiresAuth(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := adminGetPage(t, app, "/admin/purge", nil)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("GET /admin/purge without auth: status = %d, want 303", rr.Code)
	}

	rr2 := postForm(app, "/admin/purge", url.Values{"csrf_token": {"fake"}, "confirm_phrase": {purgeConfirmPhrase}}, nil)
	if rr2.Code != http.StatusSeeOther {
		t.Errorf("POST /admin/purge without auth: status = %d, want 303", rr2.Code)
	}
}

func TestPurge_pageRendered(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/purge", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/purge: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, purgeConfirmPhrase) {
		t.Errorf("purge page should show confirm phrase %q\ngot: %s", purgeConfirmPhrase, body)
	}
	if !strings.Contains(body, `action="/admin/purge"`) {
		t.Errorf("purge page missing form\ngot: %s", body)
	}
}

func TestPurge_refusedWithoutConfirmPhrase(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	seedConfirmedSignature(t, app, "alice@example.com")

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token":     {csrfToken},
		"confirm_phrase": {"wrong phrase"},
	}
	rr := postForm(app, "/admin/purge", form, allCookies)

	// Must not redirect on wrong phrase
	if rr.Code == http.StatusSeeOther {
		t.Error("purge should not redirect on wrong phrase")
	}
	if !strings.Contains(rr.Body.String(), "does not match") {
		t.Errorf("response missing 'does not match'\ngot: %s", rr.Body.String())
	}

	// PII must still be present
	var emailCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM signatures WHERE email IS NOT NULL`).Scan(&emailCount) //nolint:errcheck
	if emailCount != 1 {
		t.Errorf("expected 1 signature with email after failed purge, got %d", emailCount)
	}
}

func TestPurge_happyPath(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	seedConfirmedSignature(t, app, "alice@example.com")
	seedConfirmedSignature(t, app, "bob@example.com")

	var countBefore int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countBefore) //nolint:errcheck
	if countBefore != 2 {
		t.Fatalf("expected confirmed_count = 2 before purge, got %d", countBefore)
	}

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token":     {csrfToken},
		"confirm_phrase": {purgeConfirmPhrase},
	}
	rr := postForm(app, "/admin/purge", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/purge: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	// PII destroyed
	var emailCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM signatures WHERE email IS NOT NULL`).Scan(&emailCount) //nolint:errcheck
	if emailCount != 0 {
		t.Errorf("after purge: %d signatures still have email (want 0)", emailCount)
	}

	// Tombstones present — one per purged signature
	var tombstoneCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM tombstones`).Scan(&tombstoneCount) //nolint:errcheck
	if tombstoneCount != 2 {
		t.Errorf("tombstone count = %d, want 2", tombstoneCount)
	}

	// Confirmed count reconciled
	var countAfter int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfter) //nolint:errcheck
	if countAfter != 0 {
		t.Errorf("confirmed_count = %d after purge, want 0", countAfter)
	}

	// Single audit entry written
	var auditCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'purge_pii'`).Scan(&auditCount) //nolint:errcheck
	if auditCount != 1 {
		t.Errorf("purge_pii audit entries = %d, want 1", auditCount)
	}
}
