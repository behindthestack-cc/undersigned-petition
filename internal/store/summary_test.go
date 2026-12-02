package store

import (
	"encoding/json"
	"testing"
	"time"

	"petition/internal/blocks"
)

// summaryFixtureDoc is a multi-block Block Document (Heading, Rich Text with
// two paragraphs, Quote with attribution, captioned Image) used to assert
// that Summary is computed from the same resolved document the store renders.
func summaryFixtureDoc(title *string) *blocks.Document {
	return &blocks.Document{
		Schema: 1,
		Title:  title,
		Blocks: []blocks.Block{
			{ID: "summary-heading", Type: blocks.BlockTypeHeading, Heading: &blocks.HeadingFields{Text: "Why we act", Level: 2}},
			{ID: "summary-richtext", Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{
				HTML: "<p>The council meets on Friday.</p><p>Bring a friend.</p>",
			}},
			{ID: "summary-quote", Type: blocks.BlockTypeQuote, Quote: &blocks.QuoteFields{Text: "Every tree counts", Attribution: "A neighbour"}},
			{ID: "summary-image", Type: blocks.BlockTypeImage, Image: &blocks.ImageFields{
				Src: "/uploads/ab/summary.jpg", Alt: "Volunteers planting", Title: "Planting day", Caption: "Planting day in March",
			}},
		},
	}
}

func TestStoreSummary(t *testing.T) {
	wantSummary := blocks.Summary(summaryFixtureDoc(nil))
	if wantSummary == "" {
		t.Fatal("fixture summary unexpectedly empty")
	}

	t.Run("article_by_slug", func(t *testing.T) {
		s, clock := newResolutionTestStore(t)
		now := clock.Now()

		title := "Summary Article"
		doc := summaryFixtureDoc(&title)
		docJSON, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("marshal fixture doc: %v", err)
		}

		slug := "summary-article"
		if _, err := s.db.Exec(`INSERT INTO articles (title, slug, status, created_at, published_at, source_locale) VALUES (?, ?, 'published', ?, ?, 'en')`,
			title, slug, now, now); err != nil {
			t.Fatalf("insert article: %v", err)
		}
		var id int64
		if err := s.db.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id); err != nil {
			t.Fatalf("select article id: %v", err)
		}
		if _, err := s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', 'en', ?, 1, ?)`,
			id, string(docJSON), now); err != nil {
			t.Fatalf("insert content_document: %v", err)
		}

		chain := []string{"en", "de", "fr"}
		a, err := s.GetArticleBySlug(slug, "en", chain)
		if err != nil {
			t.Fatalf("GetArticleBySlug: %v", err)
		}
		if a == nil {
			t.Fatal("GetArticleBySlug returned nil")
		}
		if a.Summary != wantSummary {
			t.Errorf("Article.Summary = %q, want %q", a.Summary, wantSummary)
		}
	})

	t.Run("news_list", func(t *testing.T) {
		s, clock := newResolutionTestStore(t)
		now := clock.Now()

		title := "Summary News List Article"
		doc := summaryFixtureDoc(&title)
		docJSON, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("marshal fixture doc: %v", err)
		}

		slug := "summary-news-list"
		if _, err := s.db.Exec(`INSERT INTO articles (title, slug, status, created_at, published_at, source_locale) VALUES (?, ?, 'published', ?, ?, 'en')`,
			title, slug, now, now); err != nil {
			t.Fatalf("insert article: %v", err)
		}
		var id int64
		if err := s.db.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id); err != nil {
			t.Fatalf("select article id: %v", err)
		}
		if _, err := s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', 'en', ?, 1, ?)`,
			id, string(docJSON), now); err != nil {
			t.Fatalf("insert content_document: %v", err)
		}

		chain := []string{"en", "de", "fr"}
		articles, total, err := s.ListPublishedArticles(1, 10, "en", chain)
		if err != nil {
			t.Fatalf("ListPublishedArticles: %v", err)
		}
		if total < 1 {
			t.Fatalf("total = %d, want at least 1", total)
		}
		var found bool
		for _, a := range articles {
			if a.Slug != slug {
				continue
			}
			found = true
			if a.Summary != wantSummary {
				t.Errorf("Article.Summary = %q, want %q", a.Summary, wantSummary)
			}
		}
		if !found {
			t.Fatalf("article %q not found in news list", slug)
		}
	})

	t.Run("petition_public_data_plain", func(t *testing.T) {
		s, clock := newResolutionTestStore(t)
		now := clock.Now()
		setPublishedPetitionDoc(t, s, "en", summaryFixtureDoc(nil), now)

		d, err := s.PublicData()
		if err != nil {
			t.Fatalf("PublicData: %v", err)
		}
		if d.Summary != wantSummary {
			t.Errorf("PublicData.Summary = %q, want %q", d.Summary, wantSummary)
		}
	})

	t.Run("petition_public_data_by_locale", func(t *testing.T) {
		s, clock := newResolutionTestStore(t)
		now := clock.Now()
		setPublishedPetitionDoc(t, s, "en", summaryFixtureDoc(nil), now)

		chain := []string{"en", "de", "fr"}
		d, err := s.PublicDataByLocale("en", chain)
		if err != nil {
			t.Fatalf("PublicDataByLocale: %v", err)
		}
		if d.Summary != wantSummary {
			t.Errorf("PublicDataByLocale.Summary = %q, want %q", d.Summary, wantSummary)
		}
	})
}

// setPublishedPetitionDoc overwrites the latest PetitionVersion's Published
// Copy document for locale, inserting a row if one does not already exist.
func setPublishedPetitionDoc(t *testing.T, s *PetitionStore, locale string, doc *blocks.Document, now time.Time) {
	t.Helper()
	versionID, err := s.latestVersionID()
	if err != nil {
		t.Fatalf("latestVersionID: %v", err)
	}
	docJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal doc: %v", err)
	}
	if _, err := s.db.Exec(`
		INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
		VALUES ('petition_version', ?, 'published', ?, ?, 1, ?)
		ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
			document = excluded.document, rev = excluded.rev + 1, updated_at = excluded.updated_at`,
		versionID, locale, string(docJSON), now); err != nil {
		t.Fatalf("upsert published petition doc: %v", err)
	}
}
