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