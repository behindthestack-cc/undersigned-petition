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
	for _, want := range []string{
		`urlset`,
		`/en/news/` + slug,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sitemap missing %q\ngot: %s", want, body)
		}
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
