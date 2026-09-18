package web_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"petition/internal/blocks"
	"petition/internal/testhelper"
)

// setupMultilingualArticle creates a published article with content_documents
// for the given locale-to-title/body map, and sets the fallback chain.
// Returns the slug.
func setupMultilingualArticle(t *testing.T, app *testhelper.App, chain string, docs map[string]struct{ Title, Body string }) string {
	t.Helper()

	// Create admin session
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Create a draft article
	title := docs["en"].Title
	body := docs["en"].Body
	form := url.Values{
		"csrf_token": {csrfToken},
		"title":      {title},
		"body":       {body},
	}
	rr := postForm(app, "/admin/articles", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("create article: status = %d, want 303", rr.Code)
	}

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = ?`, title).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("article not created")
	}

	// Insert additional locale documents directly for locales other than 'en' (which was created by the post)
	for loc, doc := range docs {
		if loc == "en" {
			continue
		}
		d := blocks.ArticleBodyToDocument(doc.Title, doc.Body)
		docJSON, _ := json.Marshal(d)
		// Insert working copy
		app.DB.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES (?, ?, 'working', ?, ?, 1, ?)`,
			"article", id, loc, string(docJSON), app.Clock.Now()) //nolint:errcheck
	}

	// Publish (this copies working to published for 'en' only)
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr = postForm(app, fmt.Sprintf("/admin/articles/%d/publish", id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {title},
		"body":       {body},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish article: status = %d, want 303", rr.Code)
	}

	// Manually copy other locale docs from working to published
	for loc := range docs {
		if loc == "en" {
			continue
		}
		app.DB.Exec(`
			INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			SELECT entity_type, entity_id, 'published', locale, document, rev, ?
			FROM content_documents
			WHERE entity_type = 'article' AND entity_id = ? AND stage = 'working' AND locale = ?
			ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
				document = excluded.document,
				rev = excluded.rev + 1,
				updated_at = excluded.updated_at`,
			app.Clock.Now(), id, loc) //nolint:errcheck
	}

	// Set fallback chain if specified
	if chain != "" {
		app.DB.Exec(`INSERT INTO settings (key, value) VALUES ('fallback_chain', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, chain) //nolint:errcheck
	}

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck
	return slug
}

func TestArticleLocale_deRendersGerman(t *testing.T) {
	app := testhelper.NewApp(t)

	slug := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English Article", "<p>English content</p>"},
		"de": {"German Article", "<p>German content</p>"},
	})

	// Request with German locale prefix
	rr := adminGetPage(t, app, "/de/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/news/%s: status = %d, want 200\nbody: %s", slug, rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "German content") {
		t.Errorf("German locale should render German content, got: %s", body)
	}
	if strings.Contains(body, "English content") {
		t.Errorf("German locale should NOT render English content, got: %s", body)
	}
}

func TestArticleLocale_noGermanFallsBackToChain(t *testing.T) {
	app := testhelper.NewApp(t)

	// Article with only en and fr docs, no de
	slug := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English Article", "<p>English content</p>"},
		"fr": {"French Article", "<p>French content</p>"},
	})

	// Request with German locale — no de doc, chain=[en,de,fr], falls back to en (first in chain)
	rr := adminGetPage(t, app, "/de/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/news/%s: status = %d, want 200\nbody: %s", slug, rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "English content") {
		t.Errorf("German locale should fall back to English (first acceptable in chain), got: %s", body)
	}
}

func TestArticleLocale_customChainOutranksDefault(t *testing.T) {
	app := testhelper.NewApp(t)

	// Article with only en and fr docs
	slug := setupMultilingualArticle(t, app, "fr,en,de", map[string]struct{ Title, Body string }{
		"en": {"English Article", "<p>English content</p>"},
		"fr": {"French Article", "<p>French content</p>"},
	})

	// Request with German locale, chain=fr,en,de — no de doc, falls back to fr (first in chain)
	rr := adminGetPage(t, app, "/de/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/news/%s: status = %d, want 200\nbody: %s", slug, rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "French content") {
		t.Errorf("German locale with chain fr,en,de should fall back to French (fr is first), got: %s", body)
	}
}

func TestArticleLocale_adminStillReadsLocaleBeingEdited(t *testing.T) {
	app := testhelper.NewApp(t)

	slug := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English Article", "<p>English content</p>"},
		"de": {"German Article", "<p>German content</p>"},
	})

	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Get the article ID
	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id) //nolint:errcheck

	// Admin edit page should show the working copy (which is 'en' locale)
	rr := adminGetPage(t, app, fmt.Sprintf("/admin/articles/%d/edit", id), cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles/%d/edit: status = %d, want 200", id, rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "English Article") {
		t.Errorf("admin edit page should show the article being edited (locale=en), got: %s", body)
	}
}

// TestArticleLocale_hreflangNarrowing_enOnly verifies that an article with
// only a published English row advertises hreflang only for English.
func TestArticleLocale_hreflangNarrowing_enOnly(t *testing.T) {
	app := testhelper.NewApp(t)

	// Article with only English published (no translations)
	slug := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"Only English", "<p>English only</p>"},
	})

	rr := adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /en/news/%s: status = %d, want 200", slug, rr.Code)
	}
	body := rr.Body.String()

	// Should have hreflang="en"
	if !strings.Contains(body, `hreflang="en"`) {
		t.Errorf("article page should have hreflang=en, got: %s", body)
	}
	// Should NOT have hreflang for locales without published rows
	if strings.Contains(body, `hreflang="de"`) {
		t.Errorf("article page should NOT have hreflang=de (no German published row), got: %s", body)
	}
	if strings.Contains(body, `hreflang="fr"`) {
		t.Errorf("article page should NOT have hreflang=fr (no French published row), got: %s", body)
	}
}

// TestArticleLocale_hreflangNarrowing_enAndDe verifies that an article with
// English and German published rows advertises hreflang only for those two.
func TestArticleLocale_hreflangNarrowing_enAndDe(t *testing.T) {
	app := testhelper.NewApp(t)

	slug := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English Article", "<p>English content</p>"},
		"de": {"German Article", "<p>German content</p>"},
	})

	rr := adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /en/news/%s: status = %d, want 200", slug, rr.Code)
	}
	body := rr.Body.String()

	if !strings.Contains(body, `hreflang="en"`) {
		t.Errorf("article page should have hreflang=en, got: %s", body)
	}
	if !strings.Contains(body, `hreflang="de"`) {
		t.Errorf("article page should have hreflang=de, got: %s", body)
	}
	if strings.Contains(body, `hreflang="fr"`) {
		t.Errorf("article page should NOT have hreflang=fr (no French published row), got: %s", body)
	}
}

// TestArticleLocale_selfCanonical verifies that an article resolving in the
// requested locale is self-canonical (no fallback).
func TestArticleLocale_selfCanonical(t *testing.T) {
	app := testhelper.NewApp(t)

	slug := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English Article", "<p>English content</p>"},
	})

	rr := adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /en/news/%s: status = %d, want 200", slug, rr.Code)
	}
	body := rr.Body.String()

	want := `href="/en/news/` + slug + `"`
	if !strings.Contains(body, want) {
		t.Errorf("English article page should have self-canonical %q, got: %s", want, body)
	}
}

// TestArticleLocale_fallenBackCanonical verifies that a fallen-back Article
// URL canonicalises to the resolved locale's URL.
func TestArticleLocale_fallenBackCanonical(t *testing.T) {
	app := testhelper.NewApp(t)

	// Article with only English published — German request will fall back to English
	slug := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English Article", "<p>English content</p>"},
	})

	// Request with German locale
	rr := adminGetPage(t, app, "/de/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/news/%s: status = %d, want 200", slug, rr.Code)
	}
	body := rr.Body.String()

	// Canonical should point at the resolved locale (/en/), not the requested locale (/de/)
	if !strings.Contains(body, `rel="canonical" href="/en/news/`+slug+`"`) {
		t.Errorf("fallen-back page should canonicalise to /en/, got: %s", body)
	}
	if strings.Contains(body, `rel="canonical" href="/de/news/`) {
		t.Errorf("fallen-back page should NOT have canonical pointing at /de/, got: %s", body)
	}
}

// TestArticleLocale_xDefaultDefaultHasRow verifies that x-default points to the
// Default Locale (en) when that locale has a published row.
func TestArticleLocale_xDefaultDefaultHasRow(t *testing.T) {
	app := testhelper.NewApp(t)

	slug := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English Article", "<p>English content</p>"},
	})

	rr := adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /en/news/%s: status = %d, want 200", slug, rr.Code)
	}
	body := rr.Body.String()

	if !strings.Contains(body, `hreflang="x-default" href="/en/news/`+slug+`"`) {
		t.Errorf("x-default should point at English URL (default locale has published row), got: %s", body)
	}
}

// TestArticleLocale_xDefaultFallsBack verifies that x-default falls to the
// first chain locale when the Default Locale has no published row.
func TestArticleLocale_xDefaultFallsBack(t *testing.T) {
	app := testhelper.NewApp(t)

	// Create article with English first, then replace published docs with de+fr
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Test Article"},
		"body":       {"<p>Content</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Test Article'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, fmt.Sprintf("/admin/articles/%d/publish", id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Test Article"},
		"body":       {"<p>Content</p>"},
	}, allCookies)

	// Replace published docs: delete English, insert German and French
	app.DB.Exec(`DELETE FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage='published' AND locale='en'`, id) //nolint:errcheck
	for _, loc := range []string{"de", "fr"} {
		d := blocks.ArticleBodyToDocument("Title "+loc, "<p>"+loc+" content</p>")
		docJSON, _ := json.Marshal(d)
		app.DB.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES (?, ?, 'published', ?, ?, 1, ?)`,
			"article", id, loc, string(docJSON), app.Clock.Now()) //nolint:errcheck
	}

	app.DB.Exec(`INSERT INTO settings (key, value) VALUES ('fallback_chain', 'en,de,fr') ON CONFLICT(key) DO UPDATE SET value = excluded.value`, "en,de,fr") //nolint:errcheck

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := adminGetPage(t, app, "/de/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/news/%s: status = %d, want 200", slug, rr.Code)
	}
	body := rr.Body.String()

	// Default locale is en but has no published row; chain is en,de,fr.
	// First chain locale with a row is de, so x-default should point to /de/.
	if !strings.Contains(body, `hreflang="x-default" href="/de/news/`+slug+`"`) {
		t.Errorf("x-default should fall to first chain locale with published row (de), got: %s", body)
	}
}
