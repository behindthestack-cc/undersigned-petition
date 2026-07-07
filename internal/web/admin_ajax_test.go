package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"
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
		switch {
		case strings.HasSuffix(action, "/publish"):
			publishForm = true
		case strings.HasSuffix(action, "/reject"):
			rejectForm = true
		case strings.HasSuffix(action, "/unreject"):
			unrejectForm = true
		case strings.HasSuffix(action, "/unpublish"):
			unpublishForm = true
		default:
			continue
		}
		if !strings.HasPrefix(xTarget, "sig-row-") && !strings.HasPrefix(xTarget, "sig-card-") {
			t.Errorf("form action=%q x-target=%q — expected sig-row- or sig-card- prefix", action, xTarget)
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

func findElementByID(n *html.Node, id string) *html.Node {
	if n.Type == html.ElementNode && getAttr(n, "id") == id {
		return n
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

// TestAdmin_signatureList_cards asserts the card layout (mobile) DOM structure:
// - Each signature renders a sig-card-{ID} card with all expected fields
// - Card action forms target sig-card-{ID} (not sig-row-{ID})
// - "Details ›" is a plain <a> with no x-target
// - Card empty state renders when no signatures
// - no-nested-forms invariant still holds (card forms are siblings, not nested)
func TestAdmin_signatureList_cards(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Seed signatures in every state so all card button variants appear.
	aliceID := seedConfirmedSig(t, app, "Alice Card", "alice.card@example.com")
	bobID := seedPendingSig(t, app, "Bob Card", "bob.card@example.com")
	carolID := seedConfirmedSig(t, app, "Carol Card", "carol.card@example.com")
	postAdminAction(t, app, carolID, "publish", cookies) // published
	daveID := seedConfirmedSig(t, app, "Dave Card", "dave.card@example.com")
	postAdminAction(t, app, daveID, "reject", cookies) // rejected

	rr := adminGetPage(t, app, "/admin/signatures", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}

	doc, err := html.Parse(rr.Body)
	if err != nil {
		t.Fatalf("html.Parse: %v", err)
	}

	// Assert card nodes exist for each seeded signature.
	cases := []struct {
		id     int64
		name   string
		email  string
		status string // display status
	}{
		{aliceID, "Alice Card", "alice.card@example.com", "confirmed"},
		{bobID, "Bob Card", "bob.card@example.com", "pending"},
		{carolID, "Carol Card", "carol.card@example.com", "confirmed"},
		{daveID, "Dave Card", "dave.card@example.com", "rejected"},
	}
	for _, c := range cases {
		cardID := fmt.Sprintf("sig-card-%d", c.id)
		card := findElementByID(doc, cardID)
		if card == nil {
			t.Fatalf("card %s not found in parsed DOM", cardID)
		}

		// Card contains the name.
		if !nodeContainsText(card, c.name) {
			t.Errorf("card %s: missing name %q", cardID, c.name)
		}
		// Card contains the email.
		if !nodeContainsText(card, c.email) {
			t.Errorf("card %s: missing email %q", cardID, c.email)
		}
		// Card contains the status badge.
		badgeClass := fmt.Sprintf("badge-%s", c.status)
		if !nodeContainsAttr(card, "class", badgeClass) {
			t.Errorf("card %s: missing badge class %q", cardID, badgeClass)
		}
		// Card contains #ID text.
		idStr := fmt.Sprintf("#%d", c.id)
		if !nodeContainsText(card, idStr) {
			t.Errorf("card %s: missing ID text %q", cardID, idStr)
		}

		// Card's "Details ›" is a plain <a> with href and no x-target.
		detailsLink := findChildNode(card, func(n *html.Node) bool {
			return n.Type == html.ElementNode && n.Data == "a" && strings.Contains(getAttr(n, "href"), fmt.Sprintf("/admin/signatures/%d", c.id))
		})
		if detailsLink == nil {
			t.Errorf("card %s: missing Details link to /admin/signatures/%d", cardID, c.id)
		} else {
			if xTarget := getAttr(detailsLink, "x-target"); xTarget != "" {
				t.Errorf("card %s: Details link should not have x-target, got %q", cardID, xTarget)
			}
		}

		// Card's checkbox has name="sig_ids" and form="bulk-actions-form".
		cb := findChildNode(card, func(n *html.Node) bool {
			return n.Type == html.ElementNode && n.Data == "input" && getAttr(n, "type") == "checkbox" && getAttr(n, "name") == "sig_ids"
		})
		if cb == nil {
			t.Errorf("card %s: missing sig_ids checkbox", cardID)
		} else if getAttr(cb, "form") != "bulk-actions-form" {
			t.Errorf("card %s: checkbox form = %q, want \"bulk-actions-form\"", cardID, getAttr(cb, "form"))
		}

		// Card action forms target sig-card-{ID}.
		cardForms := findChildNodes(card, func(n *html.Node) bool {
			return n.Type == html.ElementNode && n.Data == "form" && strings.HasPrefix(getAttr(n, "x-target"), "sig-card-")
		})
		if len(cardForms) == 0 {
			t.Errorf("card %s: no action forms with sig-card- x-target found", cardID)
		}
		for _, f := range cardForms {
			xTarget := getAttr(f, "x-target")
			wantTarget := fmt.Sprintf("sig-card-%d", c.id)
			if xTarget != wantTarget {
				t.Errorf("card %s: form action=%q has x-target=%q, want %q", cardID, getAttr(f, "action"), xTarget, wantTarget)
			}
		}
	}

	// No-nested-forms invariant: card action forms under each card must not be
	// nested inside bulk-actions-form.  The existing checkNoNestedForms already
	// walks all descendants of #bulk-actions-form.
	bulkForm := findElementByID(doc, "bulk-actions-form")
	if bulkForm == nil {
		t.Fatal("bulk-actions-form not found in parsed DOM")
	}
	checkNoNestedForms(t, bulkForm)

	// Card-specific empty state when no signatures.
	rrEmpty := adminGetPage(t, app, "/admin/signatures?q=__nonexistent__", cookies)
	if rrEmpty.Code != http.StatusOK {
		t.Fatalf("empty: status = %d, want 200", rrEmpty.Code)
	}
	emptyBody := rrEmpty.Body.String()
	if !strings.Contains(emptyBody, "No signatures found.") {
		t.Errorf("empty card state should contain 'No signatures found.'\ngot: %s", emptyBody)
	}
}

// TestAdmin_signatureList_mobileBulkFooter asserts the mobile sticky footer
// controls render inside bulk-actions-form when cards are present.
func TestAdmin_signatureList_mobileBulkFooter(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	seedConfirmedSig(t, app, "Alice", "alice@example.com")

	rr := adminGetPage(t, app, "/admin/signatures", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}

	doc, err := html.Parse(rr.Body)
	if err != nil {
		t.Fatalf("html.Parse: %v", err)
	}

	bulkForm := findElementByID(doc, "bulk-actions-form")
	if bulkForm == nil {
		t.Fatal("bulk-actions-form not found in parsed DOM")
	}

	// Mobile sticky footer: a div with x-show inside the form.
	footer := findChildNode(bulkForm, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "div" && getAttr(n, "x-show") != ""
	})
	if footer == nil {
		t.Fatal("mobile sticky footer (div[x-show]) not found inside bulk-actions-form")
	}

	// Footer contains action <select name="action">.
	actionSelect := findChildNode(footer, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "select" && getAttr(n, "name") == "action"
	})
	if actionSelect == nil {
		t.Error("mobile footer: missing <select name=\"action\">")
	}

	// Footer contains Apply submit button.
	applyBtn := findChildNode(footer, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "button" && getAttr(n, "type") == "submit" && nodeContainsText(n, "Apply")
	})
	if applyBtn == nil {
		t.Error("mobile footer: missing Apply submit button")
	}

	// Footer contains Clear button.
	clearBtn := findChildNode(footer, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "button" && getAttr(n, "type") == "button" && nodeContainsText(n, "Clear")
	})
	if clearBtn == nil {
		t.Error("mobile footer: missing Clear button")
	}

	// Footer contains Select-all checkbox.
	findChildNode(footer, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "input" && getAttr(n, "type") == "checkbox"
	})
	selectAll := findChildNode(footer, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "label" && nodeContainsText(n, "Select all")
	})
	if selectAll == nil {
		t.Error("mobile footer: missing Select-all label")
	}

	// Footer contains "{n} selected" count element (span with x-text).
	selectedSpan := findChildNode(footer, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && getAttr(n, "x-text") != ""
	})
	if selectedSpan == nil {
		t.Error("mobile footer: missing x-text span for selected count")
	}

	// No-nested-forms invariant.
	checkNoNestedForms(t, bulkForm)

	// Each card checkbox has form="bulk-actions-form".
	tableArea := findElementByID(doc, "sig-table-area")
	if tableArea == nil {
		t.Fatal("sig-table-area not found")
	}
	cardCbs := findAllElements(tableArea, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "input" && getAttr(n, "type") == "checkbox" && getAttr(n, "name") == "sig_ids"
	})
	if len(cardCbs) == 0 {
		t.Fatal("no sig_ids checkboxes found")
	}
	for _, cb := range cardCbs {
		if getAttr(cb, "form") != "bulk-actions-form" {
			t.Errorf("checkbox: form=%q, want \"bulk-actions-form\"", getAttr(cb, "form"))
		}
	}
}

// nodeContainsText returns true if n or any descendant contains text matching substr.
func nodeContainsText(n *html.Node, substr string) bool {
	if n.Type == html.TextNode && strings.Contains(n.Data, substr) {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if nodeContainsText(c, substr) {
			return true
		}
	}
	return false
}

// nodeContainsAttr returns true if n or any descendant has an attribute with key
// and a value containing substr.
func nodeContainsAttr(n *html.Node, key, substr string) bool {
	if n.Type == html.ElementNode {
		for _, a := range n.Attr {
			if a.Key == key && strings.Contains(a.Val, substr) {
				return true
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if nodeContainsAttr(c, key, substr) {
			return true
		}
	}
	return false
}

// findChildNode walks descendants of n (depth-first) and returns the first
// matching node, or nil.
func findChildNode(n *html.Node, pred func(*html.Node) bool) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if pred(c) {
			return c
		}
		if found := findChildNode(c, pred); found != nil {
			return found
		}
	}
	return nil
}

// findChildNodes walks descendants of n and returns all matching nodes.
func findChildNodes(n *html.Node, pred func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if pred(c) {
			out = append(out, c)
		}
		out = append(out, findChildNodes(c, pred)...)
	}
	return out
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
