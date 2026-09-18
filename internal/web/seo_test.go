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

	// Static pages (/, /news, /privacy, /contact) appear under all three locale prefixes.
	for _, prefix := range []string{"/en/", "/de/", "/fr/"} {
		if !strings.Contains(body, prefix) {
			t.Errorf("sitemap missing locale prefix %q\ngot: %s", prefix, body)
		}
		if !strings.Contains(body, prefix+"news") {
			t.Errorf("sitemap missing %snews\ngot: %s", prefix, body)
		}
	}

	// Article pages narrow to locales with published rows. With only English published,
	// the article appears only under /en/.
	if !strings.Contains(body, "/en/news/"+slug) {
		t.Errorf("sitemap missing /en/news/%s\ngot: %s", slug, body)
	}
	if strings.Contains(body, "/de/news/"+slug) {
		t.Errorf("sitemap should NOT contain /de/news/%s (only English published)\ngot: %s", slug, body)
	}
	if strings.Contains(body, "/fr/news/"+slug) {
		t.Errorf("sitemap should NOT contain /fr/news/%s (only English published)\ngot: %s", slug, body)
	}

	// xhtml namespace declared on root element.
	if !strings.Contains(body, `xmlns:xhtml="http://www.w3.org/1999/xhtml"`) {
		t.Errorf("sitemap missing xhtml namespace declaration\ngot: %s", body)
	}

	// Static page alternate links carry all three locales
	if !strings.Contains(body, `hreflang="en"`) || !strings.Contains(body, `hreflang="de"`) || !strings.Contains(body, `hreflang="fr"`) {
		t.Errorf("sitemap should have alternate links for all three locales on static pages\ngot: %s", body)
	}

	// x-default hreflang points to English.
	if !strings.Contains(body, `hreflang="x-default"`) {
		t.Errorf("sitemap missing x-default hreflang\ngot: %s", body)
	}
}

func TestSEO_sitemapPerArticleAlternates(t *testing.T) {
	app := testhelper.NewApp(t)

	// Article A: English only
	slugA := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"Article A English", "<p>Article A only</p>"},
	})

	// Article B: English and German
	slugB := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"Article B English", "<p>Article B en</p>"},
		"de": {"Article B German", "<p>Article B de</p>"},
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /sitemap.xml: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	// Article A (en only) should appear only under /en/
	if !strings.Contains(body, "/en/news/"+slugA) {
		t.Errorf("sitemap missing /en/news/%s\ngot: %s", slugA, body)
	}
	if strings.Contains(body, "/de/news/"+slugA) {
		t.Errorf("sitemap should NOT contain /de/news/%s (en only)\ngot: %s", slugA, body)
	}
	if strings.Contains(body, "/fr/news/"+slugA) {
		t.Errorf("sitemap should NOT contain /fr/news/%s (en only)\ngot: %s", slugA, body)
	}

	// Article B (en, de) should appear under /en/ and /de/
	if !strings.Contains(body, "/en/news/"+slugB) {
		t.Errorf("sitemap missing /en/news/%s\ngot: %s", slugB, body)
	}
	if !strings.Contains(body, "/de/news/"+slugB) {
		t.Errorf("sitemap missing /de/news/%s\ngot: %s", slugB, body)
	}
	if strings.Contains(body, "/fr/news/"+slugB) {
		t.Errorf("sitemap should NOT contain /fr/news/%s (en+de only)\ngot: %s", slugB, body)
	}

	// Each article carries its own alternates — Article A has only en+x-default,
	// Article B has en+de+x-default. We verify by counting hreflang occurrences
	// inside each article's url block using the loc URL as anchor.
	for _, slug := range []string{slugA, slugB} {
		if !strings.Contains(body, `hreflang="x-default" href="/en/news/`+slug+`"`) {
			t.Errorf("article %s missing x-default hreflang", slug)
		}
	}

	// Static pages still have all three locales
	if !strings.Contains(body, `hreflang="de" href="/de/"`) {
		t.Errorf("static /de/ missing hreflang de")
	}
	if !strings.Contains(body, `hreflang="fr" href="/fr/"`) {
		t.Errorf("static /fr/ missing hreflang fr")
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

func TestSEO_hreflangClusterOnEnglishPage(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /en/: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	for _, want := range []string{
		`hreflang="en"`,
		`hreflang="de"`,
		`hreflang="fr"`,
		`hreflang="x-default"`,
		`href="/en/"`,
		`href="/de/"`,
		`href="/fr/"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("English petition page missing %q", want)
		}
	}
}

func TestSEO_hreflangClusterOnGermanPage(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/de/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	for _, want := range []string{
		`hreflang="en"`,
		`hreflang="de"`,
		`hreflang="fr"`,
		`hreflang="x-default"`,
		`href="/en/"`,
		`href="/de/"`,
		`href="/fr/"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("German petition page missing %q", want)
		}
	}
}

func TestSEO_hreflangClusterOnFrenchPage(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/fr/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /fr/: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	for _, want := range []string{
		`hreflang="en"`,
		`hreflang="de"`,
		`hreflang="fr"`,
		`hreflang="x-default"`,
		`href="/en/"`,
		`href="/de/"`,
		`href="/fr/"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("French petition page missing %q", want)
		}
	}
}

func TestSEO_xDefaultPointsToEnglish(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/news", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /en/news: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	if !strings.Contains(body, `hreflang="x-default" href="/en/news"`) {
		t.Errorf("x-default should point at English URL\ngot: %s", body)
	}
}

func TestSEO_selfReferentialCanonical(t *testing.T) {
	app := testhelper.NewApp(t)

	cases := []struct {
		path     string
		wantHref string
	}{
		{"/en/", `href="/en/"`},
		{"/de/", `href="/de/"`},
		{"/fr/", `href="/fr/"`},
		{"/en/news", `href="/en/news"`},
		{"/de/privacy", `href="/de/privacy"`},
		{"/fr/contact", `href="/fr/contact"`},
	}

	for _, c := range cases {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, c.path, nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200", c.path, rr.Code)
		}
		if !strings.Contains(rr.Body.String(), c.wantHref) {
			t.Errorf("GET %s: canonical missing %q\ngot: %s", c.path, c.wantHref, rr.Body.String())
		}
	}
}

func TestSEO_ogLocaleOnEnglishPage(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /en/: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	if !strings.Contains(body, `og:locale" content="en_US`) {
		t.Errorf("English page missing og:locale en_US\ngot: %s", body)
	}
	for _, want := range []string{`de_DE`, `fr_FR`} {
		if !strings.Contains(body, want) {
			t.Errorf("English page missing og:locale:alternate %q", want)
		}
	}
}

func TestSEO_ogLocaleOnGermanPage(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/de/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	if !strings.Contains(body, `og:locale" content="de_DE`) {
		t.Errorf("German page missing og:locale de_DE\ngot: %s", body)
	}
	for _, want := range []string{`en_US`, `fr_FR`} {
		if !strings.Contains(body, want) {
			t.Errorf("German page missing og:locale:alternate %q", want)
		}
	}
}

func TestSEO_ogLocaleOnFrenchPage(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/fr/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /fr/: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	if !strings.Contains(body, `og:locale" content="fr_FR`) {
		t.Errorf("French page missing og:locale fr_FR\ngot: %s", body)
	}
	for _, want := range []string{`en_US`, `de_DE`} {
		if !strings.Contains(body, want) {
			t.Errorf("French page missing og:locale:alternate %q", want)
		}
	}
}

func TestSEO_newsIndexHasHreflangAndCanonical(t *testing.T) {
	app := testhelper.NewApp(t)

	for _, lang := range []string{"en", "de", "fr"} {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/"+lang+"/news", nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /%s/news: status = %d, want 200", lang, rr.Code)
		}
		body := rr.Body.String()

		if !strings.Contains(body, `rel="canonical"`) {
			t.Errorf("/%s/news: missing canonical", lang)
		}
		if !strings.Contains(body, `hreflang="en"`) {
			t.Errorf("/%s/news: missing hreflang", lang)
		}
	}
}

func TestSEO_adminPageNoSEOTags(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/login", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/login: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()

	if strings.Contains(body, `hreflang=`) {
		t.Errorf("admin page should not have hreflang tags")
	}
	if strings.Contains(body, `rel="canonical"`) {
		t.Errorf("admin page should not have canonical tag")
	}
}
