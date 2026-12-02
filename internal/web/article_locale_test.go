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

// sourceHashForSlot looks up path among doc's extracted Text Slots and hashes
// its text and markup through blocks.SourceHash. Returns "" if the path is
// absent from doc.
func sourceHashForSlot(doc *blocks.Document, path blocks.SlotPath) string {
	for _, slot := range blocks.Extract(doc) {
		if slot.Path == path {
			return blocks.SourceHash(slot.Text, slot.Markup)
		}
	}
	return ""
}

// setupStaleArticle creates a published article where the document in targetLocale
// has a Translation sidecar whose SourceHash disagrees with the updated en source.
// sourceDoc is the original en document used to compute the matching hash.
// Returns the slug.
func setupStaleArticle(t *testing.T, app *testhelper.App, chain string, sourceDoc *blocks.Document, targetLocale, targetTitle, targetBody string) string {
	t.Helper()

	enTitle := *sourceDoc.Title
	enBody := string(blocks.RenderHTML(sourceDoc))
	blockID := sourceDoc.Blocks[0].ID
	slotPath := blocks.SlotPath("<" + blockID + ">.html")

	// Build the target doc with a sidecar whose SourceHash matches the original source
	targetDoc := &blocks.Document{
		Schema: 1,
		Title:  &targetTitle,
		Blocks: []blocks.Block{
			{ID: blockID, Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: targetBody}},
		},
		Translation: blocks.TranslationSidecar{
			slotPath: blocks.TranslationEntry{
				SourceHash: sourceHashForSlot(sourceDoc, slotPath),
				Provenance: "machine",
			},
		},
	}

	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	form := url.Values{
		"csrf_token": {csrfToken},
		"title":      {enTitle},
		"body":       {enBody},
	}
	rr := postForm(app, "/admin/articles", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("create stale article: status = %d, want 303", rr.Code)
	}

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = ?`, enTitle).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("stale article not created")
	}

	// Insert the target locale document with the sidecar
	targetJSON, _ := json.Marshal(targetDoc)
	app.DB.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES (?, ?, 'working', ?, ?, 1, ?)`,
		"article", id, targetLocale, string(targetJSON), app.Clock.Now()) //nolint:errcheck

	// Publish (this copies working to published for 'en' only)
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr = postForm(app, fmt.Sprintf("/admin/articles/%d/publish", id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {enTitle},
		"body":       {enBody},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish stale article: status = %d, want 303", rr.Code)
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
		app.Clock.Now(), id, targetLocale) //nolint:errcheck

	// Update en source doc to make target stale (change body)
	newEnBody := "<p>Updated " + enBody + "</p>"
	newEnDoc := &blocks.Document{
		Schema: 1,
		Title:  sourceDoc.Title,
		Blocks: []blocks.Block{
			{ID: blockID, Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: newEnBody}},
		},
	}
	newEnJSON, _ := json.Marshal(newEnDoc)
	app.DB.Exec(`UPDATE content_documents SET document = ? WHERE entity_type = 'article' AND entity_id = ? AND stage = 'published' AND locale = 'en'`,
		string(newEnJSON), id)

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
func TestArticleLocale_notice_absent(t *testing.T) {
	app := testhelper.NewApp(t)

	slug := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English Article", "<p>English content</p>"},
		"de": {"German Article", "<p>German content</p>"},
	})

	rr := adminGetPage(t, app, "/de/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/news/%s: status = %d, want 200\nbody: %s", slug, rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "nicht in Ihrer Sprache verfügbar") {
		t.Errorf("German locale resolves to German doc — should NOT show fallback notice, got: %s", body)
	}
	if strings.Contains(body, "Das Original wurde geändert") {
		t.Errorf("German doc is not stale — should NOT show stale notice, got: %s", body)
	}
	// Document div carries the resolved locale lang
	if !strings.Contains(body, `lang="de"`) {
		t.Errorf("resolved locale should be 'de', got: %s", body)
	}
}

// TestArticleLocale_notice_fallback_only when requested locale does not resolve
// and the winner is not stale.
func TestArticleLocale_notice_fallback_only(t *testing.T) {
	app := testhelper.NewApp(t)

	// Article with only en, no de or fr
	slug := setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English Article", "<p>English content</p>"},
	})

	// Request German locale — falls back to en (first in chain), not stale
	rr := adminGetPage(t, app, "/de/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/news/%s: status = %d, want 200\nbody: %s", slug, rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "nicht in Ihrer Sprache verfügbar") {
		t.Errorf("German locale falls back — should show fallback notice, got: %s", body)
	}
	if !strings.Contains(body, "English") {
		t.Errorf("fallback notice should include endonym 'English', got: %s", body)
	}
	if strings.Contains(body, "Das Original wurde geändert") {
		t.Errorf("winner is not stale — should NOT show stale notice, got: %s", body)
	}
	// Document div carries the resolved locale lang
	if !strings.Contains(body, `lang="en"`) {
		t.Errorf("resolved locale should be 'en', got: %s", body)
	}
}

// TestArticleLocale_notice_stale_only when requested locale resolves but the
// document is stale.
func TestArticleLocale_notice_stale_only(t *testing.T) {
	app := testhelper.NewApp(t)

	enTitle := "Stale Article"
	enBody := "<p>Original body</p>"
	sourceDoc := blocks.ArticleBodyToDocument(enTitle, enBody)

	slug := setupStaleArticle(t, app, "", sourceDoc, "de", "German Article", "<p>German body</p>")

	// Request German locale — resolves to German, but it's stale
	rr := adminGetPage(t, app, "/de/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/news/%s: status = %d, want 200\nbody: %s", slug, rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "nicht in Ihrer Sprache verfügbar") {
		t.Errorf("German locale resolves — should NOT show fallback notice, got: %s", body)
	}
	if !strings.Contains(body, "Das Original wurde geändert") {
		t.Errorf("German doc is stale — should show stale notice, got: %s", body)
	}
	if !strings.Contains(body, "/en/news/"+slug) {
		t.Errorf("stale link should point to /en/news/%s, got: %s", slug, body)
	}
	if !strings.Contains(body, `lang="de"`) {
		t.Errorf("resolved locale should be 'de', got: %s", body)
	}
}

// TestArticleLocale_notice_both when requested locale does not resolve AND the
// winner is stale.
func TestArticleLocale_notice_both(t *testing.T) {
	app := testhelper.NewApp(t)

	enTitle := "Both Notice Article"
	enBody := "<p>Original body</p>"
	sourceDoc := blocks.ArticleBodyToDocument(enTitle, enBody)

	// Create article with en + de docs, where de is stale
	slug := setupStaleArticle(t, app, "", sourceDoc, "de", "German Article", "<p>German body</p>")

	// Request French — no fr doc, default chain [en,de,fr] resolves to en (not stale).
	// Override chain to [fr,de,en] so French falls back to stale German doc instead.
	app.DB.Exec(`INSERT INTO settings (key, value) VALUES ('fallback_chain', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, "fr,de,en")

	rr := adminGetPage(t, app, "/fr/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /fr/news/%s: status = %d, want 200\nbody: %s", slug, rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "pas encore disponible dans votre langue") {
		t.Errorf("French locale falls back — should show fallback notice, got: %s", body)
	}
	if !strings.Contains(body, "Deutsch") {
		t.Errorf("fallback notice should include endonym 'Deutsch', got: %s", body)
	}
	if !strings.Contains(body, "original a été modifié") {
		t.Errorf("winner is stale — should show stale notice, got: %s", body)
	}
	if !strings.Contains(body, "/en/news/"+slug) {
		t.Errorf("stale link should point to /en/news/%s, got: %s", slug, body)
	}
	if !strings.Contains(body, `lang="de"`) {
		t.Errorf("resolved locale should be 'de', got: %s", body)
	}
}

func TestArticleLocale_newsIndex_languageLabels(t *testing.T) {
	app := testhelper.NewApp(t)

	setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"Has German", "<p>Has German content</p>"},
		"de": {"Hat Deutsch", "<p>Hat deutschen Inhalt</p>"},
	})
	setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English Only", "<p>Only English content</p>"},
	})
	setupMultilingualArticle(t, app, "", map[string]struct{ Title, Body string }{
		"en": {"English-French", "<p>English-French content</p>"},
		"fr": {"Français seulement", "<p>Contenu français uniquement</p>"},
	})

	rr := adminGetPage(t, app, "/de/news", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/news: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()

	if !strings.Contains(body, "Hat deutschen Inhalt") {
		t.Errorf("German-resolved article should appear on /de/news, got: %s", body)
	}
	if !strings.Contains(body, "Only English content") {
		t.Errorf("English-only article should appear on /de/news, got: %s", body)
	}
	if !strings.Contains(body, "English-French content") {
		t.Errorf("English-French article (falls back to en) should appear on /de/news, got: %s", body)
	}

	// Check for locale-label class: en-only and en-fr both resolved to en, so 2 labels
	if !strings.Contains(body, "English") || !strings.Contains(body, "locale-label") {
		t.Errorf("/de/news should show endonym 'English' with class locale-label for untranslated entries, got: %s", body)
	}

	// Articles that resolved to 'de' should not carry locale-label at all
	if strings.Count(body, "locale-label") > 2 {
		t.Errorf("expected at most 2 locale-labels on /de/news (en-only + en-fr falls back to en), got more\nbody: %s", body)
	}
}
