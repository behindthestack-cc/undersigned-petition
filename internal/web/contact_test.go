package web_test

import (
	"net/http"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// TestContact_returnsPlaceholder checks GET /contact renders 200 with a clear
// "coming soon" placeholder marker.
func TestContact_returnsPlaceholder(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := adminGetPage(t, app, "/contact", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /contact: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "coming soon") {
		t.Errorf("GET /contact: body missing placeholder marker text\ngot: %s", body)
	}
}

// TestContact_headerHighlightsContact checks the global site header renders on /contact with
// the Contact link marked aria-current="page", and no other link marked.
func TestContact_headerHighlightsContact(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := adminGetPage(t, app, "/contact", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /contact: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, `class="site-header"`) {
		t.Errorf("GET /contact: body missing site header\ngot: %s", body)
	}
	if !strings.Contains(body, `href="/contact" aria-current="page"`) {
		t.Errorf("GET /contact: expected Contact link marked aria-current=\"page\"\ngot: %s", body)
	}
	if strings.Count(body, `aria-current="page"`) != 1 {
		t.Errorf("GET /contact: expected exactly one aria-current=\"page\"\ngot: %s", body)
	}
}

// TestContact_hasOwnMeta checks the page has its own page_title / meta block, not the default.
func TestContact_hasOwnMeta(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := adminGetPage(t, app, "/contact", nil)
	body := rr.Body.String()
	if !strings.Contains(body, "<title>Contact") {
		t.Errorf("GET /contact: expected page-specific <title>\ngot: %s", body)
	}
	if !strings.Contains(body, `property="og:title" content="Contact`) {
		t.Errorf("GET /contact: expected page-specific og:title meta\ngot: %s", body)
	}
}
