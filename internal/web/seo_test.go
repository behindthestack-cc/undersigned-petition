package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

func TestSEO_petitionPageHasOGTags(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	for _, want := range []string{
		`og:title`,
		`og:description`,
		`og:url`,
		`twitter:card`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("petition page missing OG tag %q", want)
		}
	}
}

func TestSEO_articlePageHasOGTags(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"OG Test Article"},
		"body":       {"<p>Article about OG tags</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'OG Test Article'`).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("article not created")
	}

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"OG Test Article"},
		"body":       {"<p>Article about OG tags</p>"},
	}, allCookies)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news/%s: status = %d, want 200", slug, rr.Code)
	}
	body := rr.Body.String()

	for _, want := range []string{
		`og:title`,
		`og:description`,
		`og:url`,
		`twitter:card`,
		`OG Test Article`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("article page missing OG element %q", want)
		}
	}
}

func TestSEO_privacyPageReachable(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/privacy", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /privacy: status = %d, want 200", rr.Code)
	}
	body := strings.ToLower(rr.Body.String())
	for _, want := range []string{"privacy", "email", "withdrawal"} {
		if !strings.Contains(body, want) {
			t.Errorf("privacy page missing %q", want)
		}
	}
}

func TestSEO_privacyLinkedFromSignForm(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `href="/en/privacy"`) {
		t.Errorf("sign form does not link to /privacy")
	}
}

func TestSEO_sitemapContainsPetitionAndNews(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Sitemap Test Article"},
		"body":       {"<p>For sitemap</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Sitemap Test Article'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Sitemap Test Article"},
		"body":       {"<p>For sitemap</p>"},
	}, allCookies)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /sitemap.xml: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	// Every public page appears under all three locale prefixes.
	for _, prefix := range []string{"/en/", "/de/", "/fr/"} {
		if !strings.Contains(body, prefix) {
			t.Errorf("sitemap missing locale prefix %q\ngot: %s", prefix, body)
		}
		if !strings.Contains(body, prefix+"news") {
			t.Errorf("sitemap missing %snews\ngot: %s", prefix, body)
		}
		if !strings.Contains(body, prefix+"news/"+slug) {
			t.Errorf("sitemap missing %snews/%s\ngot: %s", prefix, slug, body)
		}
	}

	// xhtml namespace declared on root element.
	if !strings.Contains(body, `xmlns:xhtml="http://www.w3.org/1999/xhtml"`) {
		t.Errorf("sitemap missing xhtml namespace declaration\ngot: %s", body)
	}

	// Each url element carries xhtml:link alternates for sibling locales.
	for _, code := range []string{"en", "de", "fr"} {
		want := `rel="alternate" hreflang="` + code + `"`
		if !strings.Contains(body, want) {
			t.Errorf("sitemap missing alternate link for hreflang=%q\ngot: %s", code, body)
		}
	}

	// x-default hreflang points to English.
	if !strings.Contains(body, `hreflang="x-default"`) {
		t.Errorf("sitemap missing x-default hreflang\ngot: %s", body)
	}
}

func TestSEO_sitemapDoesNotListUnprefixedResources(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /sitemap.xml: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	for _, unwanted := range []string{"/static/", "/uploads/", "/robots.txt", "/admin"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("sitemap should not contain %q\ngot: %s", unwanted, body)
		}
	}
}

func TestSEO_sitemapIsValidXML(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /sitemap.xml: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	// The document must start with XML declaration and have a matching urlset.
	if !strings.HasPrefix(body, `<?xml version="1.0"`) {
		t.Errorf("sitemap must start with XML declaration\ngot: %s", body)
	}
	if !strings.Contains(body, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"`) {
		t.Errorf("sitemap missing urlset root\ngot: %s", body)
	}
	if !strings.Contains(body, `</urlset>`) {
		t.Errorf("sitemap missing closing urlset\ngot: %s", body)
	}
}

func TestSEO_robotsTxt(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/robots.txt", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /robots.txt: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		"User-agent: *",
		"Allow: /",
		"sitemap.xml",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("robots.txt missing %q\ngot: %s", want, body)
		}
	}
}
