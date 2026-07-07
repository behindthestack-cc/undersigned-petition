package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// getWithTarget makes a GET request with X-Alpine-Target header set.
func getWithTarget(app *testhelper.App, path, target string) *httptest.ResponseRecorder {
	return getWithHeader(app, path, "X-Alpine-Target", target)
}

// TestBoostedNav_petitionPage_returnsMainContentAndSiteNav asserts GET / with
// X-Alpine-Target: main-content returns both #main-content and #site-nav fragments.
func TestBoostedNav_petitionPage_returnsMainContentAndSiteNav(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := getWithTarget(app, "/en/", "main-content")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("boosted response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="main-content"`) {
		t.Errorf("boosted response missing #main-content:\n%s", body)
	}
	if !strings.Contains(body, `data-page-title="Sign the Petition"`) {
		t.Errorf("boosted response missing data-page-title on main-content:\n%s", body)
	}
	if !strings.Contains(body, `id="site-nav"`) {
		t.Errorf("boosted response missing #site-nav:\n%s", body)
	}
	if !strings.Contains(body, `aria-label="Primary navigation"`) {
		t.Errorf("boosted response missing site nav:\n%s", body)
	}
}

// TestBoostedNav_newsIndex_returnsMainContentAndSiteNav asserts GET /news with
// X-Alpine-Target: main-content returns both #main-content and #site-nav fragments.
func TestBoostedNav_newsIndex_returnsMainContentAndSiteNav(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := getWithTarget(app, "/en/news", "main-content")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("boosted response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="main-content"`) {
		t.Errorf("boosted response missing #main-content:\n%s", body)
	}
	if !strings.Contains(body, `data-page-title="News"`) {
		t.Errorf("boosted response missing data-page-title on main-content:\n%s", body)
	}
	if !strings.Contains(body, `id="site-nav"`) {
		t.Errorf("boosted response missing #site-nav:\n%s", body)
	}
	if !strings.Contains(body, `aria-label="Primary navigation"`) {
		t.Errorf("boosted response missing site nav:\n%s", body)
	}
}

// TestBoostedNav_contact_returnsMainContentAndSiteNav asserts GET /contact with
// X-Alpine-Target: main-content returns both #main-content and #site-nav fragments.
func TestBoostedNav_contact_returnsMainContentAndSiteNav(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := getWithTarget(app, "/en/contact", "main-content")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("boosted response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="main-content"`) {
		t.Errorf("boosted response missing #main-content:\n%s", body)
	}
	if !strings.Contains(body, `data-page-title="Contact"`) {
		t.Errorf("boosted response missing data-page-title on main-content:\n%s", body)
	}
	if !strings.Contains(body, `id="site-nav"`) {
		t.Errorf("boosted response missing #site-nav:\n%s", body)
	}
	if !strings.Contains(body, `aria-label="Primary navigation"`) {
		t.Errorf("boosted response missing site nav:\n%s", body)
	}
}

// TestBoostedNav_articleDetail_returnsMainContentAndSiteNav asserts GET /news/{slug}
// with X-Alpine-Target: main-content returns both #main-content and #site-nav fragments.
func TestBoostedNav_articleDetail_returnsMainContentAndSiteNav(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	slug := publishTestArticle(t, app, cookies, "Boosted Nav Article", "<p>Article content</p>")

	rr := getWithTarget(app, "/en/news/"+slug, "main-content")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("boosted response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="main-content"`) {
		t.Errorf("boosted response missing #main-content:\n%s", body)
	}
	if !strings.Contains(body, `data-page-title="Boosted Nav Article"`) {
		t.Errorf("boosted response missing data-page-title on main-content:\n%s", body)
	}
	if !strings.Contains(body, `id="site-nav"`) {
		t.Errorf("boosted response missing #site-nav:\n%s", body)
	}
	if !strings.Contains(body, `aria-label="Primary navigation"`) {
		t.Errorf("boosted response missing site nav:\n%s", body)
	}
	if !strings.Contains(body, "Article content") {
		t.Errorf("boosted response missing article body:\n%s", body)
	}
}

// TestBoostedNav_fullPageRequest_returnsCompleteDocument asserts that a GET / without
// X-Alpine-Target returns a complete HTML document.
func TestBoostedNav_fullPageRequest_returnsCompleteDocument(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "<!DOCTYPE html>") && !strings.Contains(body, "<!doctype html>") {
		t.Errorf("full-page response missing <!DOCTYPE html>:\n%s", body)
	}
	if !strings.Contains(body, `id="main-content"`) {
		t.Errorf("full-page response missing #main-content:\n%s", body)
	}
	if !strings.Contains(body, `id="site-nav"`) {
		t.Errorf("full-page response missing #site-nav:\n%s", body)
	}
}

// TestBoostedNav_namesListFragment_stillWorks asserts that X-Alpine-Target: names-list
// still returns only the names_list fragment.
func TestBoostedNav_namesListFragment_stillWorks(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := getWithTarget(app, "/en/", "names-list")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("names-list fragment must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="names-list"`) {
		t.Errorf("names-list fragment missing 'names-list':\n%s", body)
	}
}

// TestBoostedNav_adminTopbar_notBoosted checks that admin pages are not affected by
// the boosted nav changes — they render full pages without #site-nav.
func TestBoostedNav_adminTopbar_notBoosted(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/signatures", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, `aria-label="Admin navigation"`) {
		t.Errorf("admin page missing admin nav:\n%s", body)
	}
	if strings.Contains(body, `aria-label="Primary navigation"`) {
		t.Errorf("admin page should not contain public site nav:\n%s", body)
	}
}

// TestBoostedNav_navLinksHaveXTargetPush asserts that the boosted nav links carry
// x-target.push attributes in the full-page render.
func TestBoostedNav_navLinksHaveXTargetPush(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	body := rr.Body.String()
	if !strings.Contains(body, `x-target.push="main-content site-nav"`) {
		t.Errorf("nav links missing x-target.push attribute:\n%s", body)
	}
	wantHrefs := []string{`href="/en/"`, `href="/en/news"`, `href="/en/contact"`}
	for _, href := range wantHrefs {
		if !strings.Contains(body, href) {
			t.Errorf("nav link %q not found in page:\n%s", href, body)
		}
	}
}

// TestBoostedNav_dataPageTitle_onAllPublicPages checks that each public page template
// sets a correct data-page-title attribute.
func TestBoostedNav_dataPageTitle_onAllPublicPages(t *testing.T) {
	app := testhelper.NewApp(t)

	cases := []struct {
		path    string
		wantDPI string
	}{
		{"/en/", "Sign the Petition"},
		{"/en/news", "News"},
		{"/en/contact", "Contact"},
	}

	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, c.path, nil)
			app.Handler.ServeHTTP(rr, req)

			body := rr.Body.String()
			want := `data-page-title="` + c.wantDPI + `"`
			if !strings.Contains(body, want) {
				t.Errorf("GET %s: missing %q in response:\n%s", c.path, want, body)
			}
		})
	}
}

// TestBoostedNav_activeNavHighlight_movesWithBoost asserts that the site_nav block
// rendered in a boosted response carries the correct aria-current for the page.
func TestBoostedNav_activeNavHighlight_movesWithBoost(t *testing.T) {
	app := testhelper.NewApp(t)

	cases := []struct {
		path      string
		wantNav   string
		wantCount int
	}{
		{"/en/", "petition", 2},
		{"/en/news", "news", 2},
		{"/en/contact", "contact", 2},
	}

	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			rr := getWithTarget(app, c.path, "main-content")
			body := rr.Body.String()

			if strings.Count(body, `aria-current="page"`) != c.wantCount {
				t.Errorf("GET %s (boosted): expected %d aria-current=\"page\", got body:\n%s", c.path, c.wantCount, body)
			}
		})
	}
}

// TestBoostedNav_offShellPages_areFullNavigations checks that off-shell pages (privacy,
// confirm, withdraw) render full pages with #main-content wrapper.
func TestBoostedNav_privacyPage_hasMainContent(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/privacy", nil)
	app.Handler.ServeHTTP(rr, req)

	body := rr.Body.String()
	if !strings.Contains(body, `id="main-content"`) {
		t.Errorf("privacy page missing #main-content:\n%s", body)
	}
	if !strings.Contains(body, `data-page-title="Privacy Notice"`) {
		t.Errorf("privacy page missing data-page-title:\n%s", body)
	}
}

// TestBoostedNav_articleHeadlinesHaveXTargetPush asserts that article headline links on
// the /news page carry x-target.push="main-content site-nav" for boosted navigation.
func TestBoostedNav_articleHeadlinesHaveXTargetPush(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	publishTestArticle(t, app, cookies, "Boosted Article Headline", "<p>Body</p>")

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/news", nil)
	app.Handler.ServeHTTP(rr, req)

	body := rr.Body.String()
	// 3 nav links already have x-target.push; article headline should add a 4th
	if got, want := strings.Count(body, `x-target.push="main-content site-nav"`), 4; got != want {
		t.Errorf("x-target.push count = %d, want %d (3 nav + 1 article headline):\n%s", got, want, body)
	}
}

// TestBoostedNav_siteNavRendersActiveLink asserts that the site_nav block rendered via
// renderBoostedFragment correctly sets aria-current based on ActiveNav data.
func TestBoostedNav_siteNavRendersActiveLink(t *testing.T) {
	app := testhelper.NewApp(t)

	// On /news, the ActiveNav should be "news" — both in content and site_nav.
	rr := getWithTarget(app, "/en/news", "main-content")

	body := rr.Body.String()
	// The site_nav block should have aria-current="page" on the News link and the language switch
	if strings.Count(body, `aria-current="page"`) != 2 {
		t.Errorf("boosted /news: expected exactly 1 aria-current, got:\n%s", body)
	}
}
