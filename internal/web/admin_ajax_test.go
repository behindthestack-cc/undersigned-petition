package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
	"golang.org/x/net/html"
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

// TestAdminAJAX_signatureList_noNestedForms parses the rendered /admin/signatures
// page with golang.org/x/net/html — same parser semantics as the browser (which
// drops nested <form> start tags) — and asserts the structural invariant that
// per-row action forms are DOM siblings of the bulk form, never nested inside it.
// See docs/adr/0008-tailwind-alpine-ajax-design-system.md § no-nested-forms.
func TestAdminAJAX_signatureList_noNestedForms(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Seed signatures in every state so all button variants appear.
	// confirmed+consented (shows Publish + Reject)
	seedConfirmedSig(t, app, "Alice", "alice@example.com")
	// pending (shows Reject only)
	seedPendingSig(t, app, "Bob", "bob@example.com")
	// published (shows Unpublish + Reject)
	sigPublished := seedConfirmedSig(t, app, "Carol", "carol@example.com")
	postAdminAction(t, app, sigPublished, "publish", cookies) //nolint:errcheck
	// rejected (shows Un-reject)
	sigRejected := seedConfirmedSig(t, app, "Dave", "dave@example.com")
	postAdminAction(t, app, sigRejected, "reject", cookies) //nolint:errcheck

	rr := adminGetPage(t, app, "/admin/signatures", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}

	doc, err := html.Parse(rr.Body)
	if err != nil {
		t.Fatalf("html.Parse: %v", err)
	}

	// Find #bulk-actions-form and assert no descendant is a <form> element.
	bulkForm := findElementByID(doc, "bulk-actions-form")
	if bulkForm == nil {
		t.Fatal("bulk-actions-form not found in parsed DOM")
	}
	checkNoNestedForms(t, bulkForm)

	// Assert per-row forms exist as real <form> nodes.
	allForms := findAllElements(doc, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "form"
	})
	if len(allForms) < 3 {
		t.Fatalf("expected at least 3 <form> elements, got %d", len(allForms))
	}

	var publishForm, rejectForm, unrejectForm, unpublishForm bool
	for _, f := range allForms {
		action := getAttr(f, "action")
		xTarget := getAttr(f, "x-target")
		if strings.HasSuffix(action, "/publish") {
			publishForm = true
			if !strings.HasPrefix(xTarget, "sig-row-") {
				t.Errorf("publish form action=%q missing x-target", action)
			}
		}
		if strings.HasSuffix(action, "/reject") {
			rejectForm = true
			if !strings.HasPrefix(xTarget, "sig-row-") {
				t.Errorf("reject form action=%q missing x-target", action)
			}
		}
		if strings.HasSuffix(action, "/unreject") {
			unrejectForm = true
			if !strings.HasPrefix(xTarget, "sig-row-") {
				t.Errorf("unreject form action=%q missing x-target", action)
			}
		}
		if strings.HasSuffix(action, "/unpublish") {
			unpublishForm = true
			if !strings.HasPrefix(xTarget, "sig-row-") {
				t.Errorf("unpublish form action=%q missing x-target", action)
			}
		}
	}
	if !publishForm {
		t.Error("no publish form found in parsed DOM")
	}
	if !rejectForm {
		t.Error("no reject form found in parsed DOM")
	}
	if !unrejectForm {
		t.Error("no unreject form found in parsed DOM")
	}
	if !unpublishForm {
		t.Error("no unpublish form found in parsed DOM")
	}

	// Assert that each row's checkbox has form="bulk-actions-form".
	checkboxes := findAllElements(doc, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "input" && getAttr(n, "type") == "checkbox" && getAttr(n, "name") == "sig_ids"
	})
	if len(checkboxes) == 0 {
		t.Fatal("no sig_ids checkboxes found")
	}
	for _, cb := range checkboxes {
		if getAttr(cb, "form") != "bulk-actions-form" {
			val := getAttr(cb, "value")
			t.Errorf("checkbox value=%q: form attribute = %q, want \"bulk-actions-form\"", val, getAttr(cb, "form"))
		}
	}
}

// findElementByID walks the parsed tree and returns the first element with the given id.
func findElementByID(n *html.Node, id string) *html.Node {
	if n.Type == html.ElementNode {
		for _, a := range n.Attr {
			if a.Key == "id" && a.Val == id {
				return n
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findElementByID(c, id); found != nil {
			return found
		}
	}
	return nil
}

// findAllElements walks the parsed tree and returns all nodes matching pred.
func findAllElements(n *html.Node, pred func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	if pred(n) {
		out = append(out, n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, findAllElements(c, pred)...)
	}
	return out
}

// findDescendant walks children of n, returning true if any node matches pred.
func findDescendant(n *html.Node, pred func(*html.Node) bool) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if pred(c) || findDescendant(c, pred) {
			return true
		}
	}
	return false
}

// checkNoNestedForms asserts that no descendant of n is a <form> element.
func checkNoNestedForms(t *testing.T, n *html.Node) {
	t.Helper()
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "form" {
			action := getAttr(c, "action")
			t.Errorf("nested <form> found inside bulk-actions-form: action=%q", action)
		}
		checkNoNestedForms(t, c)
	}
}

// getAttr returns the value of the first attribute matching key, or "".
func getAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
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
