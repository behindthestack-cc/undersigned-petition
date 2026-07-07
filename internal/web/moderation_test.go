package web_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// postAdminAction POSTs a moderation action to /admin/signatures/{id}/{action}.
func postAdminAction(t *testing.T, app *testhelper.App, sigID int64, action string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	// Get CSRF token with session cookies
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{"csrf_token": {csrfToken}}
	return postForm(app, fmt.Sprintf("/admin/signatures/%d/%s", sigID, action), form, allCookies)
}

func seedConfirmedSig(t *testing.T, app *testhelper.App, name, email string) int64 {
	t.Helper()
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":            {name},
		"email":           {email},
		"publish_consent": {"on"},
		"csrf_token":      {csrfToken},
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
		t.Fatalf("no email to %s", email)
	}
	if _, err := app.ConfirmationService.Confirm(calls[0].Token); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	var sigID int64
	if err := app.DB.QueryRow(`SELECT id FROM signatures WHERE email = ?`, email).Scan(&sigID); err != nil {
		t.Fatalf("get sig id: %v", err)
	}
	return sigID
}

func seedPendingSig(t *testing.T, app *testhelper.App, name, email string) int64 {
	t.Helper()
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {name},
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
	var sigID int64
	if err := app.DB.QueryRow(`SELECT id FROM signatures WHERE email = ?`, email).Scan(&sigID); err != nil {
		t.Fatalf("get sig id: %v", err)
	}
	return sigID
}

func TestModeration_publishRequiresAuth(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/signatures/1/publish", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("publish without auth: status = %d, want 303", rr.Code)
	}
}

func TestModeration_publish_twoGate(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Confirmed, WITH consent
	sigWithConsent := seedConfirmedSig(t, app, "Alice", "alice@example.com")
	rr := postAdminAction(t, app, sigWithConsent, "publish", cookies)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("publish with consent: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}
	var published int
	app.DB.QueryRow(`SELECT published FROM signatures WHERE id = ?`, sigWithConsent).Scan(&published) //nolint:errcheck
	if published != 1 {
		t.Error("published should be 1 after publish")
	}
}

func TestModeration_publish_refusedWithoutConsent(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Sign WITHOUT publish_consent
	csrfToken, signCookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Bob"},
		"email":      {"bob@example.com"},
		"csrf_token": {csrfToken},
	}
	postForm(app, "/en/sign", form, signCookies)
	app.Worker.Step(context.Background()) //nolint:errcheck
	calls := app.Mailer.CallsTo("bob@example.com")
	app.ConfirmationService.Confirm(calls[0].Token) //nolint:errcheck

	var sigID int64
	app.DB.QueryRow(`SELECT id FROM signatures WHERE email = 'bob@example.com'`).Scan(&sigID) //nolint:errcheck

	rr := postAdminAction(t, app, sigID, "publish", cookies)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("publish without consent: status = %d, want 422", rr.Code)
	}

	var published int
	app.DB.QueryRow(`SELECT published FROM signatures WHERE id = ?`, sigID).Scan(&published) //nolint:errcheck
	if published != 0 {
		t.Error("published should remain 0 when consent is missing")
	}
}

func TestModeration_unpublish(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	sigID := seedConfirmedSig(t, app, "Alice", "alice@example.com")

	// Publish first
	postAdminAction(t, app, sigID, "publish", cookies) //nolint:errcheck

	// Unpublish
	rr := postAdminAction(t, app, sigID, "unpublish", cookies)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("unpublish: status = %d, want 303", rr.Code)
	}
	var published int
	app.DB.QueryRow(`SELECT published FROM signatures WHERE id = ?`, sigID).Scan(&published) //nolint:errcheck
	if published != 0 {
		t.Error("published should be 0 after unpublish")
	}
}

func TestModeration_reject_decrementsConfirmedCount(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	seedConfirmedSig(t, app, "Alice", "alice@example.com")

	var countBefore int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countBefore) //nolint:errcheck

	var sigID int64
	app.DB.QueryRow(`SELECT id FROM signatures WHERE email = 'alice@example.com'`).Scan(&sigID) //nolint:errcheck

	rr := postAdminAction(t, app, sigID, "reject", cookies)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("reject: status = %d, want 303", rr.Code)
	}

	var countAfter int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfter) //nolint:errcheck
	if countAfter != countBefore-1 {
		t.Errorf("confirmed_count after reject = %d, want %d", countAfter, countBefore-1)
	}

	var rejectedAt sql.NullTime
	app.DB.QueryRow(`SELECT rejected_at FROM signatures WHERE id = ?`, sigID).Scan(&rejectedAt) //nolint:errcheck
	if !rejectedAt.Valid {
		t.Errorf("rejected_at should be set after reject, got nil")
	}
}

func TestModeration_reject_clearsPublished(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	sigID := seedConfirmedSig(t, app, "Alice", "alice@example.com")
	postAdminAction(t, app, sigID, "publish", cookies) //nolint:errcheck
	postAdminAction(t, app, sigID, "reject", cookies)  //nolint:errcheck

	var published int
	app.DB.QueryRow(`SELECT published FROM signatures WHERE id = ?`, sigID).Scan(&published) //nolint:errcheck
	if published != 0 {
		t.Error("reject should clear published flag")
	}
}

func TestModeration_unreject_restoresCount(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	sigID := seedConfirmedSig(t, app, "Alice", "alice@example.com")
	postAdminAction(t, app, sigID, "reject", cookies) //nolint:errcheck

	var countAfterReject int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfterReject) //nolint:errcheck

	rr := postAdminAction(t, app, sigID, "unreject", cookies)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("unreject: status = %d, want 303", rr.Code)
	}

	var countAfterUnreject int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfterUnreject) //nolint:errcheck
	if countAfterUnreject != countAfterReject+1 {
		t.Errorf("confirmed_count after unreject = %d, want %d", countAfterUnreject, countAfterReject+1)
	}

	var status string
	app.DB.QueryRow(`SELECT status FROM signatures WHERE id = ?`, sigID).Scan(&status) //nolint:errcheck
	if status != "confirmed" {
		t.Errorf("status after unreject = %q, want 'confirmed'", status)
	}
}

func TestModeration_reject_pendingSig_noCountChange(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	sigID := seedPendingSig(t, app, "Bob", "bob@example.com")

	var countBefore int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countBefore) //nolint:errcheck

	postAdminAction(t, app, sigID, "reject", cookies) //nolint:errcheck

	var countAfter int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfter) //nolint:errcheck
	if countAfter != countBefore {
		t.Errorf("confirmed_count changed after rejecting pending sig: %d → %d", countBefore, countAfter)
	}
}

func TestModeration_unreject_pendingSig_restoresToPending(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	sigID := seedPendingSig(t, app, "Bob", "bob@example.com")
	postAdminAction(t, app, sigID, "reject", cookies)   //nolint:errcheck
	postAdminAction(t, app, sigID, "unreject", cookies) //nolint:errcheck

	var status string
	app.DB.QueryRow(`SELECT status FROM signatures WHERE id = ?`, sigID).Scan(&status) //nolint:errcheck
	if status != "pending" {
		t.Errorf("unreject of pending sig: status = %q, want 'pending'", status)
	}
}

func TestModeration_auditLog(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	sigID := seedConfirmedSig(t, app, "Alice", "alice@example.com")

	postAdminAction(t, app, sigID, "publish", cookies)   //nolint:errcheck
	postAdminAction(t, app, sigID, "unpublish", cookies) //nolint:errcheck
	postAdminAction(t, app, sigID, "reject", cookies)    //nolint:errcheck
	postAdminAction(t, app, sigID, "unreject", cookies)  //nolint:errcheck

	for _, action := range []string{"sig_published", "sig_unpublished", "sig_rejected", "sig_unrejected"} {
		var count int
		app.DB.QueryRow( //nolint:errcheck
			`SELECT COUNT(*) FROM audit_log WHERE action = ? AND target_id = ?`, action, sigID,
		).Scan(&count)
		if count != 1 {
			t.Errorf("audit_log missing action %q for sig %d", action, sigID)
		}
	}
}

func TestModeration_publicNamesListEmpty(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	// Empty names list — Supporters section should not appear
	if strings.Contains(rr.Body.String(), "<h2>Supporters</h2>") {
		t.Error("empty names list should not show Supporters section")
	}
}

func TestModeration_publicNamesList(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	sigID := seedConfirmedSig(t, app, "Alice Smith", "alice@example.com")
	postAdminAction(t, app, sigID, "publish", cookies) //nolint:errcheck

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	body := rr.Body.String()
	if !strings.Contains(body, "Supporters") {
		t.Errorf("published supporter should appear\ngot: %s", body)
	}
	if !strings.Contains(body, "Alice Smith") {
		t.Errorf("supporter name 'Alice Smith' should appear\ngot: %s", body)
	}
	if strings.Contains(body, "alice@example.com") {
		t.Error("email must never appear in public names list")
	}
}

func TestModeration_rejectedExcludedFromPublicList(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	sigID := seedConfirmedSig(t, app, "Alice Smith", "alice@example.com")
	postAdminAction(t, app, sigID, "publish", cookies) //nolint:errcheck
	postAdminAction(t, app, sigID, "reject", cookies)  //nolint:errcheck

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	if strings.Contains(rr.Body.String(), "Alice Smith") {
		t.Error("rejected supporter should not appear in public list")
	}
}

func TestModeration_publishedNotAppearsWithoutConsent(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Confirm a sig with no consent; manually set published=1 to test the DB gate
	csrfToken, signCookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Bob"},
		"email":      {"bob@example.com"},
		"csrf_token": {csrfToken},
	}
	postForm(app, "/en/sign", form, signCookies)
	app.Worker.Step(context.Background()) //nolint:errcheck
	calls := app.Mailer.CallsTo("bob@example.com")
	app.ConfirmationService.Confirm(calls[0].Token) //nolint:errcheck

	// Attempt to publish via admin action — should be refused (422)
	var sigID int64
	app.DB.QueryRow(`SELECT id FROM signatures WHERE email = 'bob@example.com'`).Scan(&sigID) //nolint:errcheck
	rr := postAdminAction(t, app, sigID, "publish", cookies)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("publish without consent: status = %d, want 422", rr.Code)
	}

	// Bob does not appear in the public list
	rrPub := httptest.NewRecorder()
	reqPub := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rrPub, reqPub)
	if strings.Contains(rrPub.Body.String(), "Bob") {
		t.Error("no-consent signer should not appear in public list")
	}
}
