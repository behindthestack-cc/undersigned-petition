package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/domain"
	"petition/internal/testhelper"
)

func enableBypass(t *testing.T, app *testhelper.App, cookies []*http.Cookie) {
	t.Helper()
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{"csrf_token": {csrfToken}}
	rr := postForm(app, "/admin/bypass/enable", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("enable bypass: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}
}

func disableBypass(t *testing.T, app *testhelper.App, cookies []*http.Cookie) {
	t.Helper()
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{"csrf_token": {csrfToken}}
	rr := postForm(app, "/admin/bypass/disable", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("disable bypass: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}
}

func TestBypass_defaultOff(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/", cookies)
	body := rr.Body.String()

	if strings.Contains(body, "VERIFICATION BYPASS IS ACTIVE") {
		t.Error("bypass banner should not appear when bypass is off")
	}
	if !strings.Contains(body, "Turn ON bypass") {
		t.Errorf("dashboard should show 'Turn ON bypass' when disabled\ngot: %s", body)
	}
}

func TestBypass_enableShowsBanner(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	enableBypass(t, app, cookies)

	rr := adminGetPage(t, app, "/admin/", cookies)
	body := rr.Body.String()

	if !strings.Contains(body, "VERIFICATION BYPASS IS ACTIVE") {
		t.Errorf("bypass banner should appear when bypass is on\ngot: %s", body)
	}
	if !strings.Contains(body, "Turn OFF bypass") {
		t.Errorf("dashboard should show 'Turn OFF bypass' when enabled\ngot: %s", body)
	}
}

func TestBypass_bannerOnSignaturePages(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	enableBypass(t, app, cookies)

	for _, path := range []string{"/admin/signatures"} {
		rr := adminGetPage(t, app, path, cookies)
		if !strings.Contains(rr.Body.String(), "VERIFICATION BYPASS IS ACTIVE") {
			t.Errorf("bypass banner missing on %s\ngot: %s", path, rr.Body.String())
		}
	}
}

func TestBypass_signCreatesBypassedSignature(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	enableBypass(t, app, cookies)

	// Sign — should be immediately confirmed without email verification
	csrfToken, signCookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Alice"},
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken},
	}
	rr := postForm(app, "/en/sign", form, signCookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("sign: status = %d", rr.Code)
	}

	// No email jobs should be enqueued
	var jobCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM email_jobs`).Scan(&jobCount) //nolint:errcheck
	if jobCount != 0 {
		t.Errorf("bypass sign: expected 0 email jobs, got %d", jobCount)
	}

	// Signature is confirmed with verification_method='bypassed'
	var status, method string
	app.DB.QueryRow( //nolint:errcheck
		`SELECT status, verification_method FROM signatures WHERE email = 'alice@example.com'`,
	).Scan(&status, &method)
	if status != "confirmed" {
		t.Errorf("bypass sig status = %q, want 'confirmed'", status)
	}
	if method != "bypassed" {
		t.Errorf("bypass sig verification_method = %q, want 'bypassed'", method)
	}
}

func TestBypass_signIncrementsConfirmedCount(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	enableBypass(t, app, cookies)

	var countBefore int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countBefore) //nolint:errcheck

	csrfToken, signCookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Alice"},
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken},
	}
	postForm(app, "/en/sign", form, signCookies)

	var countAfter int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfter) //nolint:errcheck
	if countAfter != countBefore+1 {
		t.Errorf("confirmed_count after bypass sign = %d, want %d", countAfter, countBefore+1)
	}
}

func TestBypass_auditLog(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	enableBypass(t, app, cookies)
	disableBypass(t, app, cookies)

	var enableCount, disableCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'bypass_enabled'`).Scan(&enableCount)   //nolint:errcheck
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'bypass_disabled'`).Scan(&disableCount) //nolint:errcheck

	if enableCount != 1 {
		t.Errorf("bypass_enabled audit entries = %d, want 1", enableCount)
	}
	if disableCount != 1 {
		t.Errorf("bypass_disabled audit entries = %d, want 1", disableCount)
	}
}

func TestBypass_disableRestoresNormalFlow(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Enable then disable bypass
	enableBypass(t, app, cookies)
	disableBypass(t, app, cookies)

	// Sign — should get normal pending flow
	csrfToken, signCookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Alice"},
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken},
	}
	postForm(app, "/en/sign", form, signCookies)

	var status, method string
	app.DB.QueryRow( //nolint:errcheck
		`SELECT status, verification_method FROM signatures WHERE email = 'alice@example.com'`,
	).Scan(&status, &method)
	if status != "pending" {
		t.Errorf("after bypass disabled: status = %q, want 'pending'", status)
	}
	if method != "email" {
		t.Errorf("after bypass disabled: verification_method = %q, want 'email'", method)
	}

	// A confirmation email job should be enqueued
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step: %v", err)
	}
	calls := app.Mailer.CallsTo("alice@example.com")
	if len(calls) == 0 || calls[0].Kind != domain.EmailConfirmation {
		t.Error("after bypass disabled: expected confirmation email")
	}
}

func TestBypass_signWritesSigBypassedAuditEntry(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	enableBypass(t, app, cookies)

	csrfToken, signCookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Alice"},
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken},
	}
	postForm(app, "/en/sign", form, signCookies)

	// Exactly one sig_bypassed audit entry must exist.
	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'sig_bypassed'`).Scan(&count) //nolint:errcheck
	if count != 1 {
		t.Errorf("sig_bypassed audit entries = %d, want 1", count)
	}

	// target_id must match the created signature's id.
	var sigID int64
	app.DB.QueryRow(`SELECT id FROM signatures WHERE email = 'alice@example.com'`).Scan(&sigID) //nolint:errcheck

	var targetID int64
	var actor string
	app.DB.QueryRow(`SELECT target_id, actor FROM audit_log WHERE action = 'sig_bypassed'`).Scan(&targetID, &actor) //nolint:errcheck
	if targetID != sigID {
		t.Errorf("sig_bypassed target_id = %d, want %d", targetID, sigID)
	}
	if actor == "" {
		t.Error("sig_bypassed actor must be non-empty")
	}
}

func TestBypass_requiresAuth(t *testing.T) {
	app := testhelper.NewApp(t)

	for _, path := range []string{"/admin/bypass/enable", "/admin/bypass/disable"} {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusSeeOther {
			t.Errorf("POST %s without auth: status = %d, want 303", path, rr.Code)
		}
	}
}

func TestBypass_bypassedSigVisibleInVerificationFilter(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	enableBypass(t, app, cookies)

	csrfToken, signCookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Alice"},
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken},
	}
	postForm(app, "/en/sign", form, signCookies)

	disableBypass(t, app, cookies)

	// Filter by verification_method=bypassed — should show Alice
	rr := adminGetPage(t, app, "/admin/signatures?verification_method=bypassed", cookies)
	if !strings.Contains(rr.Body.String(), "alice@example.com") {
		t.Errorf("bypassed sig should appear in verification_method=bypassed filter\ngot: %s", rr.Body.String())
	}

	// Filter by verification_method=email — should NOT show Alice
	rr2 := adminGetPage(t, app, "/admin/signatures?verification_method=email", cookies)
	if strings.Contains(rr2.Body.String(), "alice@example.com") {
		t.Error("bypassed sig should not appear in verification_method=email filter")
	}
}
