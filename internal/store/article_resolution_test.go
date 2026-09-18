package store

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"petition/internal/blocks"
)

func newResolutionTestStore(t *testing.T) (*PetitionStore, *fakeClock) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "resolution_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	clock := &fakeClock{t: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	if err := Seed(db, clock); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return NewPetitionStore(db), clock
}

// insertArticleDirectly creates an article + published content_documents for the given locales.
func insertArticleDirectly(s *PetitionStore, slug, sourceLocale string, publishedLocales []string, now time.Time) int64 {
	// Insert the article row with source_locale
	s.db.Exec(`INSERT INTO articles (title, slug, status, created_at, published_at, source_locale) VALUES (?, ?, 'published', ?, ?, ?)`,
		slug+" Title", slug, now, now, sourceLocale)

	var id int64
	s.db.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id)

	for _, loc := range publishedLocales {
		title := slug + " (" + loc + ")"
		body := "<p>" + slug + " body in " + loc + "</p>"
		doc := blocks.ArticleBodyToDocument(title, body)
		docJSON, _ := json.Marshal(doc)
		s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES (?, ?, 'published', ?, ?, 1, ?)`,
			"article", id, loc, string(docJSON), now)
	}
	return id
}

// insertArticleDirectlyLimited creates an article with published documents only for the locales listed in chain.
func insertArticleDirectlyLimited(s *PetitionStore, slug, sourceLocale string, chain []string, now time.Time) int64 {
	s.db.Exec(`INSERT INTO articles (title, slug, status, created_at, published_at, source_locale) VALUES (?, ?, 'published', ?, ?, ?)`,
		slug+" Title", slug, now, now, sourceLocale)
	var id int64
	s.db.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id)
	for _, loc := range chain {
		doc := blocks.ArticleBodyToDocument(slug+" ("+loc+")", "<p>"+slug+" body in "+loc+"</p>")
		docJSON, _ := json.Marshal(doc)
		s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES (?, ?, 'published', ?, ?, 1, ?)`,
			"article", id, loc, string(docJSON), now)
	}
	return id
}

func TestArticleResolution_requestedLocaleWins(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()
	chain := []string{"en", "de", "fr"}

	// Article with published en and de docs
	insertArticleDirectly(s, "multi-locale", "en", []string{"en", "de"}, now)

	// Request 'de' — de should win
	rd, err := s.resolveArticleDocument(0, "multi-locale", "de", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd == nil {
		t.Fatal("resolveArticleDocument returned nil")
	}
	if rd.Locale != "de" {
		t.Errorf("resolved locale = %q, want 'de'", rd.Locale)
	}
	if rd.Stale {
		t.Errorf("stale = true, want false (source locale = en, winner = de, no sidecar)")
	}
}

func TestArticleResolution_fallbackToChain(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()
	chain := []string{"en", "de", "fr"}

	// Article with published en and fr docs, no de
	insertArticleDirectly(s, "no-de", "en", []string{"en", "fr"}, now)

	// Request 'de' — en should win (first chain locale after de that has a doc)
	rd, err := s.resolveArticleDocument(0, "no-de", "de", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd == nil {
		t.Fatal("resolveArticleDocument returned nil")
	}
	if rd.Locale != "en" {
		t.Errorf("resolved locale = %q, want 'en' (chain=[en,de,fr], de absent, en is first with doc)", rd.Locale)
	}
}

func TestArticleResolution_chainOutranksSourceLocale(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	// French-source article with French published doc, no German, has English
	insertArticleDirectly(s, "french-source", "fr", []string{"fr", "en"}, now)

	chain := []string{"en", "de", "fr"} // English first
	// German reader, chain: en > de > fr (de absent, en wins)
	rd, err := s.resolveArticleDocument(0, "french-source", "de", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd == nil {
		t.Fatal("resolveArticleDocument returned nil")
	}
	if rd.Locale != "en" {
		t.Errorf("resolved locale = %q, want 'en' (chain outranks source locale fr)", rd.Locale)
	}
}

func TestArticleResolution_sourceLocaleInChainAlwaysWinsForItself(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	// French-source article with French published doc
	insertArticleDirectly(s, "french-only", "fr", []string{"fr"}, now)

	chain := []string{"en", "de", "fr"}
	// Request fr — fr wins
	rd, err := s.resolveArticleDocument(0, "french-only", "fr", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd == nil {
		t.Fatal("resolveArticleDocument returned nil")
	}
	if rd.Locale != "fr" {
		t.Errorf("resolved locale = %q, want 'fr'", rd.Locale)
	}
	if rd.Stale {
		t.Errorf("resolution in source locale should never be stale")
	}
}

func TestArticleResolution_totalForPublishedEntity(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	// Article with only source locale published document
	insertArticleDirectly(s, "source-only", "en", []string{"en"}, now)

	chain := []string{"de", "fr", "en"}
	// Request de — no de doc, fr absent, en wins via chain position
	rd, err := s.resolveArticleDocument(0, "source-only", "de", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd == nil {
		t.Fatal("resolveArticleDocument returned nil — resolution should never return nothing for published entity")
	}
	if rd.Locale != "en" {
		t.Errorf("resolved locale = %q, want 'en'", rd.Locale)
	}
}

func TestArticleResolution_workingOnlyNotAcceptable(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	// Create an article (working doc created by CreateArticle) but don't publish
	slug := "draft-only"
	s.db.Exec(`INSERT INTO articles (title, slug, status, created_at, source_locale) VALUES (?, ?, 'draft', ?, 'en')`,
		"Draft Only Title", slug, now)
	var id int64
	s.db.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id)

	// Working doc only (no published doc)
	doc := blocks.ArticleBodyToDocument("Draft", "<p>Draft body</p>")
	docJSON, _ := json.Marshal(doc)
	s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES (?, ?, 'working', 'en', ?, 1, ?)`,
		"article", id, string(docJSON), now)

	chain := []string{"en", "de", "fr"}
	rd, err := s.resolveArticleDocument(0, "draft-only", "en", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd != nil {
		t.Errorf("resolveArticleDocument should return nil for draft (no published doc), got locale=%q", rd.Locale)
	}
}

func TestArticleResolution_noSkipReason(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	insertArticleDirectly(s, "skip-reason", "en", []string{"en", "fr"}, now)

	chain := []string{"de", "en", "fr"}

	// Request 'de' — falls back to 'en' (first in chain with published doc)
	rd, err := s.resolveArticleDocument(0, "skip-reason", "de", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd == nil {
		t.Fatal("resolveArticleDocument returned nil")
	}

	// No ViaFallback field exists — it is implied by Locale != requested
	if rd.Locale == "de" {
		t.Errorf("expected fallback, got requested locale")
	}
	// No skip reason — just verify the resolved locale differs from requested
	if rd.Locale != "en" {
		t.Errorf("resolved locale = %q, want 'en'", rd.Locale)
	}
}

func TestArticleResolution_orderingComprehensive(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	// Article with en, de, fr published docs
	insertArticleDirectly(s, "all-three", "en", []string{"en", "de", "fr"}, now)

	tests := []struct {
		name            string
		requested       string
		chain           []string
		want            string
	}{
		{"requested_first_in_chain", "de", []string{"de", "en", "fr"}, "de"},
		{"requested_last_in_chain", "de", []string{"en", "fr", "de"}, "de"},
		{"requested_absent_falls_back_to_first_in_chain", "de", []string{"fr", "en"}, "fr"},
		{"requested_present_wins", "fr", []string{"en", "de", "fr"}, "fr"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var articleSlug string
			if len(tt.chain) < 3 {
				articleSlug = fmt.Sprintf("ordering-%s", tt.name)
				insertArticleDirectlyLimited(s, articleSlug, "en", tt.chain, now)
			} else {
				articleSlug = "all-three"
			}

			rd, err := s.resolveArticleDocument(0, articleSlug, tt.requested, tt.chain, "published")
			if err != nil {
				t.Fatalf("resolveArticleDocument: %v", err)
			}
			if rd == nil {
				t.Fatal("resolveArticleDocument returned nil")
			}
			if rd.Locale != tt.want {
				t.Errorf("resolved locale = %q, want %q (requested=%q chain=%v)", rd.Locale, tt.want, tt.requested, tt.chain)
			}
		})
	}
}

func TestArticleResolution_GetArticleBySlug_resolves(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	insertArticleDirectly(s, "slug-test", "en", []string{"en", "de"}, now)

	chain := []string{"en", "de", "fr"}
	a, err := s.GetArticleBySlug("slug-test", "de", chain)
	if err != nil {
		t.Fatalf("GetArticleBySlug: %v", err)
	}
	if a == nil {
		t.Fatal("GetArticleBySlug returned nil")
	}
	// Should have resolved to 'de' (requested locale has a published doc)
	if !titleContainsSuffix(a.Title, "de") {
		t.Errorf("article title = %q, should contain '(de)' indicating de doc was resolved", a.Title)
	}
}

func titleContainsSuffix(title, suffix string) bool {
	// Titles are formatted as "<slug> (<locale>)" e.g. "stale-test (de)"
	return strings.HasSuffix(title, "("+suffix+")")
}

func TestArticleResolution_ListPublishedArticles_resolves(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	id1 := insertArticleDirectly(s, "article-one", "en", []string{"en", "fr"}, now)
	insertArticleDirectly(s, "article-two", "en", []string{"en"}, now)

	chain := []string{"en", "de", "fr"}
	articles, total, err := s.ListPublishedArticles(1, 10, "fr", chain)
	if err != nil {
		t.Fatalf("ListPublishedArticles: %v", err)
	}
	if total != 2 {
		t.Errorf("total = %d, want 2", total)
	}
	if len(articles) != 2 {
		t.Fatalf("articles count = %d, want 2", len(articles))
	}

	// article-one has fr doc — request fr, should get fr
	if titleContainsSuffix(articles[0].Title, "fr") || titleContainsSuffix(articles[0].Title, "en") {
		// both articles are returned, IDs may vary by insertion order
	}

	// Verify article-one (has fr) resolved to fr
	var a1 *Article
	for i := range articles {
		if articles[i].ID == id1 {
			a1 = &articles[i]
			break
		}
	}
	if a1 == nil {
		t.Fatal("article-one not found in results")
	}
	if !titleContainsSuffix(a1.Title, "fr") {
		t.Errorf("article-one title = %q, should contain '(fr)'", a1.Title)
	}
}

func TestArticleResolution_stalenessDetected(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	// Use fixed block IDs so we can reference them in slot paths
	const blockID = "fixed-block-id"
	slotPath := blocks.SlotPath("<" + blockID + ">.html")

	// Build the en doc with a fixed block ID
	enTitle := "Stale Test (en)"
	enBody := "<p>Original English body</p>"
	enDoc := &blocks.Document{
		Schema: 1,
		Title:  &enTitle,
		Blocks: []blocks.Block{
			{ID: blockID, Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: enBody}},
		},
	}
	enJSON, _ := json.Marshal(enDoc)

	// Build the de doc with a sidecar that stores the hash of the source's slot
	deTitle := "Stale Test (de)"
	deBody := "<p>Translated German body</p>"
	deDoc := &blocks.Document{
		Schema: 1,
		Title:  &deTitle,
		Blocks: []blocks.Block{
			{ID: blockID, Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: deBody}},
		},
		Translation: blocks.TranslationSidecar{
			slotPath: blocks.TranslationEntry{
				SourceHash: blocks.SourceHashForSlot(enDoc, slotPath),
				Provenance: "machine",
			},
		},
	}
	deJSON, _ := json.Marshal(deDoc)

	// Insert article and documents
	s.db.Exec(`INSERT INTO articles (title, slug, status, created_at, published_at, source_locale) VALUES (?, ?, 'published', ?, ?, 'en')`,
		enTitle, "stale-test", now, now)
	var id int64
	s.db.QueryRow(`SELECT id FROM articles WHERE slug = 'stale-test'`).Scan(&id)
	for _, loc := range []string{"en", "de"} {
		var docJSON string
		if loc == "en" {
			docJSON = string(enJSON)
		} else {
			docJSON = string(deJSON)
		}
		s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES (?, ?, 'published', ?, ?, 1, ?)`,
			"article", id, loc, docJSON, now)
	}

	chain := []string{"en", "de", "fr"}

	// Request 'de' — de has doc with sidecar that matches source → not stale
	rd, err := s.resolveArticleDocument(0, "stale-test", "de", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd == nil {
		t.Fatal("resolveArticleDocument returned nil")
	}
	if rd.Locale != "de" {
		t.Errorf("resolved locale = %q, want 'de'", rd.Locale)
	}
	if rd.Stale {
		t.Errorf("stale = true, want false (sidecar hash matches source)")
	}

	// Now change the source en document so the hash disagrees (keep same block ID)
	newEnBody := "<p>Updated English body</p>"
	newEnDoc := &blocks.Document{
		Schema: 1,
		Title:  &enTitle,
		Blocks: []blocks.Block{
			{ID: blockID, Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: newEnBody}},
		},
	}
	newEnJSON, _ := json.Marshal(newEnDoc)
	s.db.Exec(`UPDATE content_documents SET document = ? WHERE entity_type = 'article' AND entity_id = ? AND stage = 'published' AND locale = 'en'`,
		string(newEnJSON), id)

	// Re-resolve — now the de sidecar hash should disagree with the updated source
	rd2, err := s.resolveArticleDocument(0, "stale-test", "de", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd2 == nil {
		t.Fatal("resolveArticleDocument returned nil")
	}
	if rd2.Locale != "de" {
		t.Errorf("resolved locale = %q, want 'de'", rd2.Locale)
	}
	if !rd2.Stale {
		t.Errorf("stale = false, want true (source changed, sidecar hash disagrees)")
	}
}

func TestArticleResolution_noSidecarMeansNotStale(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	insertArticleDirectly(s, "no-sidecar", "en", []string{"en", "de"}, now)

	chain := []string{"en", "de", "fr"}
	rd, err := s.resolveArticleDocument(0, "no-sidecar", "de", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd == nil {
		t.Fatal("resolveArticleDocument returned nil")
	}
	if rd.Locale != "de" {
		t.Errorf("resolved locale = %q, want 'de'", rd.Locale)
	}
	if rd.Stale {
		t.Errorf("stale = true, want false (empty sidecar means not stale)")
	}
}

func TestArticleResolution_stalenessSourceLocaleNeverStale(t *testing.T) {
	s, clock := newResolutionTestStore(t)
	now := clock.Now()

	insertArticleDirectly(s, "source-stale-test", "en", []string{"en"}, now)

	chain := []string{"de", "en", "fr"}
	rd, err := s.resolveArticleDocument(0, "source-stale-test", "en", chain, "published")
	if err != nil {
		t.Fatalf("resolveArticleDocument: %v", err)
	}
	if rd == nil {
		t.Fatal("resolveArticleDocument returned nil")
	}
	if rd.Locale != "en" {
		t.Errorf("resolved locale = %q, want 'en'", rd.Locale)
	}
	if rd.Stale {
		t.Errorf("resolution in source locale should never be stale")
	}
}