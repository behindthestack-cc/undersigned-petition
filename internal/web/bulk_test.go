package web_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

var bulkFormInputTagRe = regexp.MustCompile(`<input\b[^>]*>`)
var bulkFormAttrRe = regexp.MustCompile(`(\w[\w-]*)="([^"]*)"`)

// parseBulkForm extracts name/value pairs from every non-checkbox <input> inside
// the bulk-action <form> in a rendered sig_table_fragment, mirroring exactly what
// a browser would submit for that form's hidden fields. Checkbox inputs (sig_ids)
// are deliberately excluded — the caller decides which rows a user "checked".
func parseBulkForm(t *testing.T, body string) url.Values {
	t.Helper()
	start := strings.Index(body, `action="/admin/signatures/bulk"`)
	if start == -1 {
		t.Fatalf("bulk-action form not found in rendered body:\n%s", body)
	}
	formEnd := strings.Index(body[start:], "</form>")
	if formEnd == -1 {
		t.Fatalf("bulk-action form not closed in rendered body:\n%s", body)
	}
	formHTML := body[start : start+formEnd]

	values := url.Values{}
	for _, tag := range bulkFormInputTagRe.FindAllString(formHTML, -1) {
		attrs := map[string]string{}
		for _, m := range bulkFormAttrRe.FindAllStringSubmatch(tag, -1) {
			attrs[m[1]] = m[2]
		}
		name, ok := attrs["name"]
		if !ok || attrs["type"] == "checkbox" {
			continue
		}
		values.Add(name, attrs["value"])
	}
	return values
}

// seedManyPendingSigs signs n distinct pending signatures (unconfirmed), each from
// a distinct IP so the per-IP sign rate limit doesn't interfere, and returns their IDs.
func seedManyPendingSigs(t *testing.T, app *testhelper.App, prefix string, n int) []int64 {
	t.Helper()
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		email := fmt.Sprintf("%s%d@example.com", prefix, i)
		csrfToken, cookies := getCSRFToken(t, app)
		form := url.Values{
			"name":       {fmt.Sprintf("Filler %d", i)},
			"email":      {email},
			"csrf_token": {csrfToken},
		}
		rr := postFormWithIP(app, "/en/sign", form, cookies, signTestIP(email))
		if rr.Code != http.StatusOK {
			t.Fatalf("sign %s: status = %d", email, rr.Code)
		}
		if err := app.Worker.Step(context.Background()); err != nil {
			t.Fatalf("worker step: %v", err)
		}
		var sigID int64
		if err := app.DB.QueryRow(`SELECT id FROM signatures WHERE email = ?`, email).Scan(&sigID); err != nil {
			t.Fatalf("get sig id: %v", err)
		}
		ids = append(ids, sigID)
	}
	return ids
}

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

	// Fragment request so we can inspect the tally in the response body.
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"action":     {"publish"},
	}
	form.Add("sig_ids", fmt.Sprintf("%d", aliceID))
	form.Add("sig_ids", fmt.Sprintf("%d", bobID))
	rr := postFormWithHeader(app, "/admin/signatures/bulk", form, allCookies, "X-Alpine-Request", "true")
	if rr.Code != http.StatusOK {
		t.Errorf("bulk publish fragment: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}

	// DB assertions
	var alicePublished, bobPublished int
	app.DB.QueryRow(`SELECT published FROM signatures WHERE id = ?`, aliceID).Scan(&alicePublished) //nolint:errcheck
	app.DB.QueryRow(`SELECT published FROM signatures WHERE id = ?`, bobID).Scan(&bobPublished)     //nolint:errcheck

	if alicePublished != 1 {
		t.Errorf("alice.published = %d, want 1", alicePublished)
	}
	if bobPublished != 0 {
		t.Errorf("bob.published = %d, want 0 (no consent)", bobPublished)
	}

	// Tally assertion
	body := rr.Body.String()
	if !strings.Contains(body, "Published 1") {
		t.Errorf("response should contain 'Published 1', got:\n%s", body)
	}
	if !strings.Contains(body, "skipped 1") {
		t.Errorf("response should contain 'skipped 1', got:\n%s", body)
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

	var aliceRejected, bobRejected sql.NullTime
	app.DB.QueryRow(`SELECT rejected_at FROM signatures WHERE id = ?`, aliceID).Scan(&aliceRejected) //nolint:errcheck
	app.DB.QueryRow(`SELECT rejected_at FROM signatures WHERE id = ?`, bobID).Scan(&bobRejected)     //nolint:errcheck

	if !aliceRejected.Valid {
		t.Errorf("alice.rejected_at = nil, want non-nil")
	}
	if !bobRejected.Valid {
		t.Errorf("bob.rejected_at = nil, want non-nil")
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
// not a hardcoded page-1 unfiltered result. The POST body is derived from the
// actual rendered bulk-action <form> (hidden filter inputs + sig_ids + csrf_token),
// not hand-supplied — it must fail if the hidden inputs are removed from the template.
func TestBulk_fragment_respectsFilter(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	_, cookies = getCSRFTokenWithCookies(t, app, cookies)

	// Alice and Bob both pending — both match the status=pending filter and are
	// visible in the filtered fragment's rendered table.
	aliceID := seedPendingSig(t, app, "Alice", "alice@example.com")
	_ = seedPendingSig(t, app, "Bob", "bob@example.com")

	rr := adminGetPageWithHeader(t, app, "/admin/signatures?status=pending", cookies, "X-Alpine-Request", "true")
	if rr.Code != http.StatusOK {
		t.Fatalf("filtered fragment GET: status = %d\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, fmt.Sprintf(`value="%d"`, aliceID)) {
		t.Fatalf("filtered fragment missing Alice's sig_ids checkbox:\n%s", body)
	}

	// Derive the POST body from the rendered form: hidden filter/page inputs +
	// csrf_token, exactly as a browser would send them. Only Alice's checkbox is
	// "checked" (a real user only checks the row(s) they act on).
	form := parseBulkForm(t, body)
	form.Set("action", "reject")
	form.Set("sig_ids", strconv.FormatInt(aliceID, 10))

	rr2 := postFormWithHeader(app, "/admin/signatures/bulk", form, cookies, "X-Alpine-Request", "true")
	if rr2.Code != http.StatusOK {
		t.Fatalf("bulk fragment: status = %d, want 200\nbody: %s", rr2.Code, rr2.Body.String())
	}
	body2 := rr2.Body.String()
	// With status=pending still active (carried via the hidden inputs), Bob
	// (still pending) should appear; Alice (now rejected) should not.
	if !strings.Contains(body2, "bob@example.com") {
		t.Errorf("fragment with status=pending should still show Bob\ngot: %s", body2)
	}
	if strings.Contains(body2, "alice@example.com") {
		t.Errorf("fragment with status=pending must not show Alice (rejected)\ngot: %s", body2)
	}
}

// TestBulk_jsOff_redirectPreservesFilter asserts that a bulk action requested
// without the alpine-ajax header (JS-off path) redirects back to
// /admin/signatures with the same filter/page carried on the request, not the
// bare unfiltered path.
func TestBulk_jsOff_redirectPreservesFilter(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	aliceID := seedPendingSig(t, app, "Alice", "alice@example.com")

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"action":     {"reject"},
		"status":     {"pending"},
	}
	form.Add("sig_ids", fmt.Sprintf("%d", aliceID))

	rr := postForm(app, "/admin/signatures/bulk", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("bulk JS-off: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}
	loc := rr.Header().Get("Location")
	if !strings.Contains(loc, "status=pending") {
		t.Errorf("JS-off redirect should preserve the active status filter, got Location=%q", loc)
	}
}

// TestBulk_fragment_prevNextLinksPreserveFilter asserts that the Prev/Next
// pagination links in a filtered sig_table_fragment carry the active filter's
// query params, not just ?page=N.
func TestBulk_fragment_prevNextLinksPreserveFilter(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	seedManyPendingSigs(t, app, "pagefiller", 21) // 21 pending rows > PerPage(20) -> 2 pages

	rr := adminGetPageWithHeader(t, app, "/admin/signatures?status=pending&page=2", cookies, "X-Alpine-Request", "true")
	if rr.Code != http.StatusOK {
		t.Fatalf("filtered fragment GET page 2: status = %d\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "status=pending") || !strings.Contains(body, "page=1") {
		t.Errorf("Prev link should carry page=1 and the active status=pending filter, got:\n%s", body)
	}
	if strings.Contains(body, `href="?page=1"`) {
		t.Errorf("Prev link must not drop the active filter, got:\n%s", body)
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
