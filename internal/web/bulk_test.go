package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// postBulkAction sends POST /admin/signatures/bulk with the given sig IDs and action.
func postBulkAction(t *testing.T, app *testhelper.App, action string, sigIDs []int64, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"action":     {action},
	}
	for _, id := range sigIDs {
		form.Add("sig_ids", fmt.Sprintf("%d", id))
	}
	return postForm(app, "/admin/signatures/bulk", form, allCookies)
}

func TestBulk_requiresAuth(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/signatures/bulk", strings.NewReader("action=publish"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("bulk without auth: status = %d, want 303", rr.Code)
	}
}

func TestBulk_publish_mixedSelection(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Alice: confirmed + consented → publishable
	aliceID := seedConfirmedSig(t, app, "Alice", "alice@example.com")
	// Bob: confirmed, no consent → not publishable (skipped)
	bobID := seedPendingSig(t, app, "Bob", "bob@example.com")

	rr := postBulkAction(t, app, "publish", []int64{aliceID, bobID}, cookies)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("bulk publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	var alicePublished, bobPublished int
	app.DB.QueryRow(`SELECT published FROM signatures WHERE id = ?`, aliceID).Scan(&alicePublished) //nolint:errcheck
	app.DB.QueryRow(`SELECT published FROM signatures WHERE id = ?`, bobID).Scan(&bobPublished)     //nolint:errcheck

	if alicePublished != 1 {
		t.Errorf("alice.published = %d, want 1", alicePublished)
	}
	if bobPublished != 0 {
		t.Errorf("bob.published = %d, want 0 (no consent)", bobPublished)
	}
}

func TestBulk_unpublish(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	aliceID := seedConfirmedSig(t, app, "Alice", "alice@example.com")
	bobID := seedConfirmedSig(t, app, "Bob", "bob@example.com")

	// Publish both first
	postBulkAction(t, app, "publish", []int64{aliceID, bobID}, cookies) //nolint:errcheck

	// Unpublish both
	rr := postBulkAction(t, app, "unpublish", []int64{aliceID, bobID}, cookies)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("bulk unpublish: status = %d, want 303", rr.Code)
	}

	var alicePublished, bobPublished int
	app.DB.QueryRow(`SELECT published FROM signatures WHERE id = ?`, aliceID).Scan(&alicePublished) //nolint:errcheck
	app.DB.QueryRow(`SELECT published FROM signatures WHERE id = ?`, bobID).Scan(&bobPublished)     //nolint:errcheck

	if alicePublished != 0 || bobPublished != 0 {
		t.Errorf("after bulk unpublish: alice=%d bob=%d, want 0 0", alicePublished, bobPublished)
	}
}

func TestBulk_reject(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	aliceID := seedConfirmedSig(t, app, "Alice", "alice@example.com")
	bobID := seedConfirmedSig(t, app, "Bob", "bob@example.com")

	var countBefore int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countBefore) //nolint:errcheck

	rr := postBulkAction(t, app, "reject", []int64{aliceID, bobID}, cookies)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("bulk reject: status = %d, want 303", rr.Code)
	}

	var aliceStatus, bobStatus string
	app.DB.QueryRow(`SELECT status FROM signatures WHERE id = ?`, aliceID).Scan(&aliceStatus) //nolint:errcheck
	app.DB.QueryRow(`SELECT status FROM signatures WHERE id = ?`, bobID).Scan(&bobStatus)     //nolint:errcheck

	if aliceStatus != "rejected" {
		t.Errorf("alice.status = %q, want 'rejected'", aliceStatus)
	}
	if bobStatus != "rejected" {
		t.Errorf("bob.status = %q, want 'rejected'", bobStatus)
	}

	var countAfter int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfter) //nolint:errcheck
	if countAfter != countBefore-2 {
		t.Errorf("confirmed_count after bulk reject = %d, want %d", countAfter, countBefore-2)
	}
}

func TestBulk_unreject(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	aliceID := seedConfirmedSig(t, app, "Alice", "alice@example.com")
	bobID := seedConfirmedSig(t, app, "Bob", "bob@example.com")

	// Reject both first
	postBulkAction(t, app, "reject", []int64{aliceID, bobID}, cookies) //nolint:errcheck

	var countAfterReject int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfterReject) //nolint:errcheck

	// Un-reject both
	rr := postBulkAction(t, app, "unreject", []int64{aliceID, bobID}, cookies)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("bulk unreject: status = %d, want 303", rr.Code)
	}

	var aliceStatus, bobStatus string
	app.DB.QueryRow(`SELECT status FROM signatures WHERE id = ?`, aliceID).Scan(&aliceStatus) //nolint:errcheck
	app.DB.QueryRow(`SELECT status FROM signatures WHERE id = ?`, bobID).Scan(&bobStatus)     //nolint:errcheck

	if aliceStatus != "confirmed" || bobStatus != "confirmed" {
		t.Errorf("after unreject: alice=%q bob=%q, want 'confirmed' 'confirmed'", aliceStatus, bobStatus)
	}

	var countAfterUnreject int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfterUnreject) //nolint:errcheck
	if countAfterUnreject != countAfterReject+2 {
		t.Errorf("count after unreject = %d, want %d", countAfterUnreject, countAfterReject+2)
	}
}

func TestBulk_perRowAuditLog(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	aliceID := seedConfirmedSig(t, app, "Alice", "alice@example.com")
	bobID := seedConfirmedSig(t, app, "Bob", "bob@example.com")

	postBulkAction(t, app, "reject", []int64{aliceID, bobID}, cookies) //nolint:errcheck

	// Each row must have its own audit entry
	for _, id := range []int64{aliceID, bobID} {
		var count int
		app.DB.QueryRow( //nolint:errcheck
			`SELECT COUNT(*) FROM audit_log WHERE action = 'sig_rejected' AND target_id = ?`, id,
		).Scan(&count)
		if count != 1 {
			t.Errorf("sig %d: expected 1 sig_rejected audit entry, got %d", id, count)
		}
	}
}

func TestBulk_emptySelection_redirects(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"action":     {"reject"},
		// no sig_ids
	}
	rr := postForm(app, "/admin/signatures/bulk", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("empty selection: status = %d, want 303", rr.Code)
	}
}

// TestBulk_fragment_respectsFilter asserts that a bulk action requested as a
// fragment returns a Signatures table reflecting the filter passed on the request,
// not a hardcoded page-1 unfiltered result.
func TestBulk_fragment_respectsFilter(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Alice: confirmed (will be rejected by the action)
	aliceID := seedConfirmedSig(t, app, "Alice", "alice@example.com")
	// Bob: pending (matches the status=pending filter)
	_ = seedPendingSig(t, app, "Bob", "bob@example.com")

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"action":     {"reject"},
		"status":     {"pending"},
	}
	form.Add("sig_ids", fmt.Sprintf("%d", aliceID))

	rr := postFormWithHeader(app, "/admin/signatures/bulk", form, allCookies, "X-Alpine-Request", "true")
	if rr.Code != http.StatusOK {
		t.Fatalf("bulk fragment: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	// With status=pending filter, Bob (pending) should appear, Alice (now rejected) should not.
	if !strings.Contains(body, "bob@example.com") {
		t.Errorf("fragment with status=pending should show Bob\ngot: %s", body)
	}
	if strings.Contains(body, "alice@example.com") {
		t.Errorf("fragment with status=pending must not show Alice (rejected)\ngot: %s", body)
	}
}

func TestBulk_signaturesListShowsCheckboxes(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	seedPendingSig(t, app, "Alice", "alice@example.com")

	rr := adminGetPage(t, app, "/admin/signatures", cookies)
	body := rr.Body.String()

	if !strings.Contains(body, `name="sig_ids"`) {
		t.Errorf("signatures list should contain sig_ids checkboxes\ngot: %s", body)
	}
	if !strings.Contains(body, `name="action"`) {
		t.Errorf("signatures list should contain bulk action select\ngot: %s", body)
	}
}
