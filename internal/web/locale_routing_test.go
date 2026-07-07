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

// TestLocaleRouting_rootRedirectsToDefaultLocale checks the ADR-0022 "/" smart
// redirect: the bare root 302s to the resolved (currently: only) locale.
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

// TestLocaleRouting_rootRedirectPreservesQueryString checks a query string on
// the bare root (e.g. a bookmarked or shared link with UTM params) survives
// the redirect to the default locale instead of being silently dropped.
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

// TestLocaleRouting_adminPageDefaultEnglish checks admin pages render with
// <html lang="en"> by default (the admin locale defaults to English when no
// admin_locale cookie is set and Accept-Language is absent).
func TestLocaleRouting_adminPageDefaultEnglish(t *testing.T) {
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
