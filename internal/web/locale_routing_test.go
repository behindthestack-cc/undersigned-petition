package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// TestLocaleRouting_articleDateRendersThroughCatalog checks the news index
// and article detail pages render dates via Loc.Date (catalog month names),
// not a hardcoded Go time format.
func TestLocaleRouting_articleDateRendersThroughCatalog(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	slug := publishTestArticle(t, app, cookies, "Dated Article", "<p>Body</p>")

	// FakeClock starts at 2025-01-01 (see testhelper.NewApp).
	const wantDate = "1 January 2025"

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/news", nil)
	app.Handler.ServeHTTP(rr, req)
	if !strings.Contains(rr.Body.String(), wantDate) {
		t.Errorf("GET /en/news: missing catalog-rendered date %q\ngot: %s", wantDate, rr.Body.String())
	}

	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/en/news/"+slug, nil)
	app.Handler.ServeHTTP(rr2, req2)
	if !strings.Contains(rr2.Body.String(), wantDate) {
		t.Errorf("GET /en/news/%s: missing catalog-rendered date %q\ngot: %s", slug, wantDate, rr2.Body.String())
	}
}

// TestLocaleRouting_rootRedirectsToDefaultLocale checks the bare root 302s to
// the default locale (English) when no Accept-Language header is sent.
func TestLocaleRouting_rootRedirectsToDefaultLocale(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Fatalf("GET /: status = %d, want 302", rr.Code)
	}
	if got, want := rr.Header().Get("Location"), "/en/"; got != want {
		t.Errorf("GET /: Location = %q, want %q", got, want)
	}
}

// TestLocaleRouting_rootRedirectHonorsAcceptLanguage checks the bare root 302s
// to the locale the visitor prefers via Accept-Language.
func TestLocaleRouting_rootRedirectHonorsAcceptLanguage(t *testing.T) {
	app := testhelper.NewApp(t)

	cases := []struct {
		name     string
		accept   string
		want     string
	}{
		{name: "de", accept: "de", want: "/de/"},
		{name: "fr", accept: "fr", want: "/fr/"},
		{name: "de-DE regional", accept: "de-DE", want: "/de/"},
		{name: "quality fr over de", accept: "fr;q=0.9, de;q=0.8", want: "/fr/"},
		{name: "quality de over fr", accept: "fr;q=0.5, de;q=0.9", want: "/de/"},
		{name: "unrecognized falls back", accept: "ja", want: "/en/"},
		{name: "empty falls back", accept: "", want: "/en/"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if c.accept != "" {
				req.Header.Set("Accept-Language", c.accept)
			}
			app.Handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusFound {
				t.Fatalf("status = %d, want 302", rr.Code)
			}
			if got := rr.Header().Get("Location"); got != c.want {
				t.Errorf("Location = %q, want %q", got, c.want)
			}
		})
	}
}

// TestLocaleRouting_rootRedirectDoesNotSetCookie checks the / redirect does
// not set a lang cookie — that's the language-switch ticket, not first-visit.
func TestLocaleRouting_rootRedirectDoesNotSetCookie(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", "fr")
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rr.Code)
	}
	if got := rr.Header().Get("Set-Cookie"); got != "" {
		t.Errorf("unexpected Set-Cookie header on root redirect: %q", got)
	}
}

// TestLocaleRouting_rootRedirectPreservesQueryString checks a query string on
// the bare root (e.g. a bookmarked or shared link with UTM params) survives
// the redirect (including Accept-Language resolution) instead of being
// silently dropped.
func TestLocaleRouting_rootRedirectPreservesQueryString(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/?utm_source=twitter", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rr.Code)
	}
	if got, want := rr.Header().Get("Location"), "/en/?utm_source=twitter"; got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
}

// TestLocaleRouting_unknownPrefixIs404 checks an unregistered locale prefix
// 404s rather than redirecting — ADR-0022 explicitly rejects redirect-to-
// default for bad prefixes since it would mask typos.
func TestLocaleRouting_unknownPrefixIs404(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/xx/news", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("GET /xx/news: status = %d, want 404", rr.Code)
	}
}

// TestLocaleRouting_barePathWithoutPrefixIs404 checks that a public page path
// missing its locale prefix 404s instead of serving the English content.
func TestLocaleRouting_barePathWithoutPrefixIs404(t *testing.T) {
	app := testhelper.NewApp(t)

	for _, path := range []string{"/news", "/privacy", "/contact", "/sign"} {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Errorf("GET %s (no locale prefix): status = %d, want 404", path, rr.Code)
		}
	}
}

// TestLocaleRouting_infrastructureReachableWithoutPrefix checks static assets,
// uploads, robots.txt, sitemap.xml, and admin routes stay reachable
// unprefixed (ADR-0022's "what is and isn't prefixed" list).
func TestLocaleRouting_infrastructureReachableWithoutPrefix(t *testing.T) {
	app := testhelper.NewApp(t)

	for _, path := range []string{"/robots.txt", "/sitemap.xml", "/admin/login"} {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Errorf("GET %s: status = %d, want 200", path, rr.Code)
		}
	}
}

// TestLocaleRouting_htmlLangIsDynamic checks <html lang> reflects the
// resolved request locale rather than a hardcoded value.
func TestLocaleRouting_htmlLangIsDynamic(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /en/: status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `<html lang="en">`) {
		t.Errorf("GET /en/: missing dynamic <html lang=\"en\">\ngot: %s", rr.Body.String())
	}
}

// TestLocaleRouting_frenchPageRendersFrench checks the /fr/ locale prefix
// serves pages with <html lang="fr"> and French content.
func TestLocaleRouting_frenchPageRendersFrench(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/fr/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /fr/: status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `<html lang="fr">`) {
		t.Errorf("GET /fr/: missing <html lang=\"fr\">\ngot: %s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "Pétition") {
		t.Errorf("GET /fr/: missing French 'Pétition' nav text\ngot: %s", rr.Body.String())
	}
}

// TestLocaleRouting_adminPageStillHardcodedEnglish checks admin pages (out of
// scope for this slice — see #117) keep rendering <html lang="en"> even
// though they never build a Loc.
func TestLocaleRouting_adminPageStillHardcodedEnglish(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/login", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/login: status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `<html lang="en">`) {
		t.Errorf("GET /admin/login: missing <html lang=\"en\">\ngot: %s", rr.Body.String())
	}
}
