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

// adminGetPageWithHeader sends a GET request to path with an extra header.
func adminGetPageWithHeader(t *testing.T, app *testhelper.App, path string, cookies []*http.Cookie, key, value string) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set(key, value)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	return rr
}

// TestAdminAJAX_signatureList_fullPage asserts full page returned without header.
func TestAdminAJAX_signatureList_fullPage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/signatures", cookies)

	body := rr.Body.String()
	if !strings.Contains(body, "<!DOCTYPE html>") && !strings.Contains(body, "<!doctype html>") {
		t.Errorf("full page missing DOCTYPE:\n%s", body)
	}
	if !strings.Contains(body, `id="sig-table-area"`) {
		t.Errorf("full page missing id=\"sig-table-area\":\n%s", body)
	}
}

// TestAdminAJAX_signatureList_fragment asserts that GET /admin/signatures with
// X-Alpine-Request returns only the table fragment — no HTML shell.
func TestAdminAJAX_signatureList_fragment(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	signPending(t, app, "Alice", "alice@example.com")

	rr := adminGetPageWithHeader(t, app, "/admin/signatures", cookies, "X-Alpine-Request", "true")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("fragment response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="sig-table-area"`) {
		t.Errorf("fragment missing id=\"sig-table-area\":\n%s", body)
	}
	if !strings.Contains(body, "alice@example.com") {
		t.Errorf("fragment missing signature content:\n%s", body)
	}
}

// TestAdminAJAX_signatureList_fragment_sameContent asserts that filter results
// are the same whether requested as fragment or full page.
func TestAdminAJAX_signatureList_fragment_sameContent(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	signPending(t, app, "Alice", "alice@example.com")
	signPending(t, app, "Bob", "bob@example.com")

	fullRR := adminGetPage(t, app, "/admin/signatures?status=pending", cookies)
	fragRR := adminGetPageWithHeader(t, app, "/admin/signatures?status=pending", cookies, "X-Alpine-Request", "true")

	fullBody := fullRR.Body.String()
	fragBody := fragRR.Body.String()

	if !strings.Contains(fullBody, "alice@example.com") || !strings.Contains(fragBody, "alice@example.com") {
		t.Error("both full page and fragment should contain alice@example.com")
	}
	if !strings.Contains(fullBody, "bob@example.com") || !strings.Contains(fragBody, "bob@example.com") {
		t.Error("both full page and fragment should contain bob@example.com")
	}
}

// TestAdminAJAX_perRowToggle_fragment asserts that POST /admin/signatures/{id}/publish
// with X-Alpine-Request returns a row fragment — no HTML shell.
func TestAdminAJAX_perRowToggle_fragment(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	sigID := seedConfirmedSig(t, app, "Alice", "alice@example.com")

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{"csrf_token": {csrfToken}}
	rr := postFormWithHeader(app, fmt.Sprintf("/admin/signatures/%d/publish", sigID), form, allCookies, "X-Alpine-Request", "true")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("fragment response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, fmt.Sprintf(`id="sig-row-%d"`, sigID)) {
		t.Errorf("fragment missing id=\"sig-row-%d\":\n%s", sigID, body)
	}
}

// TestAdminAJAX_perRowToggle_fullPage asserts that POST /admin/signatures/{id}/publish
// without X-Alpine-Request still redirects as before.
func TestAdminAJAX_perRowToggle_fullPage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	sigID := seedConfirmedSig(t, app, "Alice", "alice@example.com")

	rr := postAdminAction(t, app, sigID, "publish", cookies)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (redirect)\nbody: %s", rr.Code, rr.Body.String())
	}
}

// TestAdminAJAX_bulkAction_fragment asserts that POST /admin/signatures/bulk
// with X-Alpine-Request returns a table fragment — no HTML shell.
func TestAdminAJAX_bulkAction_fragment(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	sigID := seedConfirmedSig(t, app, "Alice", "alice@example.com")

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"action":     {"reject"},
		"sig_ids":    {fmt.Sprintf("%d", sigID)},
	}
	rr := postFormWithHeader(app, "/admin/signatures/bulk", form, allCookies, "X-Alpine-Request", "true")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("fragment response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="sig-table-area"`) {
		t.Errorf("bulk action fragment missing id=\"sig-table-area\":\n%s", body)
	}
}

// TestAdminAJAX_signatureDetail_fullPage asserts full page returned without header.
func TestAdminAJAX_signatureDetail_fullPage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	sigID := seedConfirmedSig(t, app, "Alice Smith", "alice@example.com")

	rr := adminGetPage(t, app, fmt.Sprintf("/admin/signatures/%d", sigID), cookies)

	body := rr.Body.String()
	if !strings.Contains(body, "<!DOCTYPE html>") && !strings.Contains(body, "<!doctype html>") {
		t.Errorf("full page missing DOCTYPE:\n%s", body)
	}
	if !strings.Contains(body, `id="sig-detail-pane"`) {
		t.Errorf("full page missing id=\"sig-detail-pane\":\n%s", body)
	}
	if !strings.Contains(body, "Alice Smith") {
		t.Errorf("full page missing signer name:\n%s", body)
	}
}

// TestAdminAJAX_signatureDetail_fragment asserts that GET /admin/signatures/{id}
// with X-Alpine-Request returns only the detail pane fragment — no HTML shell.
func TestAdminAJAX_signatureDetail_fragment(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	sigID := seedConfirmedSig(t, app, "Alice Smith", "alice@example.com")

	rr := adminGetPageWithHeader(t, app, fmt.Sprintf("/admin/signatures/%d", sigID), cookies, "X-Alpine-Request", "true")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("fragment response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="sig-detail-pane"`) {
		t.Errorf("detail fragment missing id=\"sig-detail-pane\":\n%s", body)
	}
	if !strings.Contains(body, "Alice Smith") {
		t.Errorf("detail fragment missing signer name:\n%s", body)
	}
}
