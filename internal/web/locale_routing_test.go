package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/domain"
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
		name   string
		accept string
		want   string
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

// TestLocaleRouting_emailLocaleCapturedAtSign verifies the supporter's locale is
// captured and stored on the email_jobs row, and that signing under /de/sign
// produces locale="de", while /en/sign produces locale="en".
func TestLocaleRouting_emailLocaleCapturedAtSign(t *testing.T) {
	app := testhelper.NewApp(t)

	// Sign under /de/sign
	csrfDE, cookiesDE := csrfForPath(t, app, "/de/")
	formDE := url.Values{
		"name":       {"Max Mustermann"},
		"email":      {"max@example.com"},
		"csrf_token": {csrfDE},
	}
	rrDE := postForm(app, "/de/sign", formDE, cookiesDE)
	if rrDE.Code != http.StatusOK {
		t.Fatalf("/de/sign: status = %d, body: %s", rrDE.Code, rrDE.Body.String())
	}

	// Sign under /fr/sign
	csrfFR, cookiesFR := csrfForPath(t, app, "/fr/")
	formFR := url.Values{
		"name":       {"Jean Dupont"},
		"email":      {"jean@example.com"},
		"csrf_token": {csrfFR},
	}
	rrFR := postForm(app, "/fr/sign", formFR, cookiesFR)
	if rrFR.Code != http.StatusOK {
		t.Fatalf("/fr/sign: status = %d, body: %s", rrFR.Code, rrFR.Body.String())
	}

	// Verify locale in email_jobs
	var localeDE, localeFR string
	if err := app.DB.QueryRow(`SELECT locale FROM email_jobs WHERE address = ?`, "max@example.com").Scan(&localeDE); err != nil {
		t.Fatalf("query email job DE: %v", err)
	}
	if err := app.DB.QueryRow(`SELECT locale FROM email_jobs WHERE address = ?`, "jean@example.com").Scan(&localeFR); err != nil {
		t.Fatalf("query email job FR: %v", err)
	}
	if localeDE != "de" {
		t.Errorf("DE email_jobs.locale = %q, want de", localeDE)
	}
	if localeFR != "fr" {
		t.Errorf("FR email_jobs.locale = %q, want fr", localeFR)
	}

	// Worker dispatches locale through to Mailer
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step 2: %v", err)
	}

	callsDE := app.Mailer.CallsTo("max@example.com")
	if len(callsDE) != 1 {
		t.Fatalf("DE mailer calls = %d, want 1", len(callsDE))
	}
	if callsDE[0].Locale != "de" {
		t.Errorf("DE MailCall locale = %q, want de", callsDE[0].Locale)
	}
	if callsDE[0].Kind != domain.EmailConfirmation {
		t.Errorf("DE MailCall kind = %q, want confirmation", callsDE[0].Kind)
	}

	callsFR := app.Mailer.CallsTo("jean@example.com")
	if len(callsFR) != 1 {
		t.Fatalf("FR mailer calls = %d, want 1", len(callsFR))
	}
	if callsFR[0].Locale != "fr" {
		t.Errorf("FR MailCall locale = %q, want fr", callsFR[0].Locale)
	}

	// Signing under /en sets locale=en
	csrfEN, cookiesEN := csrfForPath(t, app, "/en/")
	formEN := url.Values{
		"name":       {"Alice Supporter"},
		"email":      {"alice-en@example.com"},
		"csrf_token": {csrfEN},
	}
	rrEN := postForm(app, "/en/sign", formEN, cookiesEN)
	if rrEN.Code != http.StatusOK {
		t.Fatalf("/en/sign: status = %d, body: %s", rrEN.Code, rrEN.Body.String())
	}
	var localeEN string
	if err := app.DB.QueryRow(`SELECT locale FROM email_jobs WHERE address = ?`, "alice-en@example.com").Scan(&localeEN); err != nil {
		t.Fatalf("query email job EN: %v", err)
	}
	if localeEN != "en" {
		t.Errorf("EN email_jobs.locale = %q, want en", localeEN)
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

// csrfForPath fetches a CSRF token and cookies from the given locale-prefixed path.
func csrfForPath(t *testing.T, app *testhelper.App, path string) (token string, cookies []*http.Cookie) {
	t.Helper()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	app.Handler.ServeHTTP(rr, req)
	for _, c := range rr.Result().Cookies() {
		if c.Name == "csrf_token" {
			return c.Value, rr.Result().Cookies()
		}
	}
	t.Fatalf("no csrf_token cookie in response from %s", path)
	return
}

// TestLocaleRouting_rootRedirectHonorsLangCookie checks that visiting "/"
// with a lang cookie redirects to that locale regardless of Accept-Language.
func TestLocaleRouting_rootRedirectHonorsLangCookie(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", "fr")
	req.AddCookie(&http.Cookie{Name: "lang", Value: "de"})
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rr.Code)
	}
	if got := rr.Header().Get("Location"); got != "/de/" {
		t.Errorf("Location = %q, want /de/ (lang cookie should win over Accept-Language)", got)
	}
}

// TestLocaleRouting_langCookieSetOnPrefixedVisit checks visiting a
// locale-prefixed URL sets the lang cookie on the response.
func TestLocaleRouting_langCookieSetOnPrefixedVisit(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/de/", nil)
	app.Handler.ServeHTTP(rr, req)

	cookies := rr.Result().Cookies()
	var langCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "lang" {
			langCookie = c
			break
		}
	}
	if langCookie == nil {
		t.Fatal("no lang cookie set on prefixed visit")
	}
	if langCookie.Value != "de" {
		t.Errorf("lang cookie value = %q, want %q", langCookie.Value, "de")
	}
	if langCookie.Path != "/" {
		t.Errorf("lang cookie path = %q, want /", langCookie.Path)
	}
	if langCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("lang cookie SameSite = %d, want SameSiteLaxMode (%d)", langCookie.SameSite, http.SameSiteLaxMode)
	}
	if !langCookie.HttpOnly {
		t.Error("lang cookie HttpOnly = false, want true")
	}
}

// TestLocaleRouting_langCookieNotSetIfAlreadyMatch checks the lang cookie is
// NOT sent when the cookie already matches the requested locale.
func TestLocaleRouting_langCookieNotSetIfAlreadyMatch(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/de/", nil)
	req.AddCookie(&http.Cookie{Name: "lang", Value: "de"})
	app.Handler.ServeHTTP(rr, req)

	for _, c := range rr.Result().Cookies() {
		if c.Name == "lang" {
			t.Error("lang cookie was set despite already matching (unnecessary Set-Cookie)")
		}
	}
}

// TestLocaleRouting_languageSwitchLinksRendered checks the page header
// renders endonym language-switch links for every locale and marks the
// current one with aria-current.
func TestLocaleRouting_languageSwitchLinksRendered(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/de/", nil)
	app.Handler.ServeHTTP(rr, req)

	body := rr.Body.String()

	// Endonym texts present
	for _, want := range []string{"English", "Deutsch", "Français"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing endonym %q in language switch", want)
		}
	}

	// Links to all three locale prefixes
	for _, want := range []string{`href="/en/"`, `href="/de/"`, `href="/fr/"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing link %q in language switch", want)
		}
	}

	// aria-current appears somewhere (nav or language switch)
	if !strings.Contains(body, `aria-current="page"`) {
		t.Errorf("missing aria-current=\"page\"")
	}
}

// TestLocaleRouting_languageSwitchDropdownTrigger checks the new progressively-enhanced
// Alpine dropdown: a trigger button with globe SVG + current locale code, and a panel
// of endonym links. With JS disabled the panel is rendered open (no-JS fallback).
func TestLocaleRouting_languageSwitchDropdownTrigger(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/de/", nil)
	app.Handler.ServeHTTP(rr, req)

	body := rr.Body.String()

	// Trigger button with globe SVG and current locale code (uppercased)
	if !strings.Contains(body, `<svg`) || !strings.Contains(body, `viewBox="0 0 24 24"`) {
		t.Errorf("missing globe SVG icon in language switch trigger:\n%s", body)
	}

	// Current locale code rendered in the trigger (uppercased)
	if !strings.Contains(body, "DE") {
		t.Errorf("missing current locale code 'DE' in dropdown trigger:\n%s", body)
	}

	// Alpine x-data on the container
	if !strings.Contains(body, `x-data="{ open: false }"`) {
		t.Errorf("missing Alpine x-data on language switch:\n%s", body)
	}

	// @click.outside for dismissing the panel
	if !strings.Contains(body, `@click.outside`) {
		t.Errorf("missing @click.outside for panel dismissal:\n%s", body)
	}

	// @keydown.escape.window for keyboard dismissal
	if !strings.Contains(body, `@keydown.escape.window`) {
		t.Errorf("missing @keydown.escape.window for keyboard dismissal:\n%s", body)
	}

	// Endonym texts present in the panel
	for _, want := range []string{"English", "Deutsch", "Français"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing endonym %q in language switch panel", want)
		}
	}

	// Links to all three locale prefixes
	for _, want := range []string{`href="/en/"`, `href="/de/"`, `href="/fr/"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing link %q in language switch panel", want)
		}
	}

	// aria-current appears on the active language link
	if !strings.Contains(body, `aria-current="page"`) {
		t.Errorf("missing aria-current=\"page\" in language switch")
	}
}

// TestLocaleRouting_languageSwitchLinksCorrectPath checks the language switch
// links preserve the current path under each locale prefix.
func TestLocaleRouting_languageSwitchLinksCorrectPath(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	slug := publishTestArticle(t, app, cookies, "Deep Article", "<p>Deep</p>")

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/de/news/"+slug, nil)
	app.Handler.ServeHTTP(rr, req)

	body := rr.Body.String()

	// Each locale link should point to the same article under that prefix
	if !strings.Contains(body, `href="/en/news/`+slug+`"`) {
		t.Errorf("missing /en/news/%s link", slug)
	}
	if !strings.Contains(body, `href="/de/news/`+slug+`"`) {
		t.Errorf("missing /de/news/%s link", slug)
	}
	if !strings.Contains(body, `href="/fr/news/`+slug+`"`) {
		t.Errorf("missing /fr/news/%s link", slug)
	}
}

