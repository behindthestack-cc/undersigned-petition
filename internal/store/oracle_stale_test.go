package store

import (
	"encoding/json"
	"html"
	"strings"
	"testing"

	"petition/internal/blocks"
)

// TestOracleStale pins today's staleness verdicts (ADR-0040's "before" column)
// for both Article resolution and Petition public data resolved by Locale,
// before any refactor touches the staleness code. See issue #211.

const (
	oracleStaleHeadingID  = "oracle-stale-heading"
	oracleStaleRichTextID = "oracle-stale-richtext"
	oracleStaleQuoteID    = "oracle-stale-quote"
)

// oracleStaleDoc builds the base fixture: a Heading, a Rich Text Block and a
// Quote with attribution, letting a row override any one field.
func oracleStaleDoc(headingText, richHTML, quoteText, quoteAttribution string) *blocks.Document {
	return &blocks.Document{
		Schema: 1,
		Blocks: []blocks.Block{
			{ID: oracleStaleHeadingID, Type: blocks.BlockTypeHeading, Heading: &blocks.HeadingFields{Text: headingText, Level: 2}},
			{ID: oracleStaleRichTextID, Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: richHTML}},
			{ID: oracleStaleQuoteID, Type: blocks.BlockTypeQuote, Quote: &blocks.QuoteFields{Text: quoteText, Attribution: quoteAttribution}},
		},
	}
}

// oracleStaleDocNoQuote is the f_block_deleted shape: the Quote Block is gone.
func oracleStaleDocNoQuote(headingText, richHTML string) *blocks.Document {
	return &blocks.Document{
		Schema: 1,
		Blocks: []blocks.Block{
			{ID: oracleStaleHeadingID, Type: blocks.BlockTypeHeading, Heading: &blocks.HeadingFields{Text: headingText, Level: 2}},
			{ID: oracleStaleRichTextID, Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: richHTML}},
		},
	}
}

// oracleStaleSidecar builds a translation record covering every Text Slot of
// src, hashed through blocks.Extract + blocks.SourceHash. This is the single
// helper every staleness fixture in this package builds its sidecar with —
// T3 changes only this helper's hashing (ADR-0040), per issue #211.
func oracleStaleSidecar(src *blocks.Document) blocks.TranslationSidecar {
	sidecar := blocks.TranslationSidecar{}
	for _, slot := range blocks.Extract(src) {
		sidecar[slot.Path] = blocks.TranslationEntry{
			SourceHash: blocks.SourceHash(slot.Text, slot.Markup),
			Provenance: "machine",
		}
	}
	return sidecar
}

// oracleStaleStripTags strips HTML tags and decodes entities, a stand-in for
// the deleted blocks.PlainText (#240) kept local to this fixture.
func oracleStaleStripTags(s string) string {
	var buf strings.Builder
	inTag := false
	for _, r := range s {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' {
			inTag = false
			continue
		}
		if !inTag {
			buf.WriteRune(r)
		}
	}
	return html.UnescapeString(buf.String())
}

// oracleStaleTranslated returns a German stand-in for src: same block IDs and
// shape, holding the given sidecar.
func oracleStaleTranslated(src *blocks.Document, sidecar blocks.TranslationSidecar) *blocks.Document {
	doc := oracleStaleDoc(
		"DE: "+src.Blocks[0].Heading.Text,
		"<p>DE: "+oracleStaleStripTags(src.Blocks[1].RichText.HTML)+"</p>",
		"DE: "+src.Blocks[2].Quote.Text,
		"DE: "+src.Blocks[2].Quote.Attribution,
	)
	doc.Translation = sidecar
	return doc
}

type oracleStaleRow struct {
	name        string
	buildBefore func() *blocks.Document
	buildAfter  func() *blocks.Document
	wantStale   bool
}

func oracleStaleRows() []oracleStaleRow {
	return []oracleStaleRow{
		{
			name: "a_word_change",
			buildBefore: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "b1_tag_swap",
			buildBefore: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign <strong>now</strong></p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign <em>now</em></p>", "Every tree counts", "A neighbour")
			},
			wantStale: false,
		},
		{
			name: "b2_href_edit",
			buildBefore: func() *blocks.Document {
				return oracleStaleDoc("Why we act", `<p>Sign <a href="https://example.org/a">now</a></p>`, "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleDoc("Why we act", `<p>Sign <a href="https://example.org/b">now</a></p>`, "Every tree counts", "A neighbour")
			},
			wantStale: false,
		},
		{
			name: "b3_wrap_new_element",
			buildBefore: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign <strong>now</strong></p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "c_case_only",
			buildBefore: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleDoc("Why We Act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "d_punctuation_only",
			buildBefore: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign now!</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "e_accent_only",
			buildBefore: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Wir kämpfen für Bäume</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Wir kämpfen för Bäume</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "f_block_deleted",
			buildBefore: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document { return oracleStaleDocNoQuote("Why we act", "<p>Sign now</p>") },
			wantStale:  true,
		},
		{
			name: "g_slot_emptied",
			buildBefore: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "")
			},
			wantStale: true,
		},
	}
}

func TestOracleStale(t *testing.T) {
	chain := []string{"en", "de", "fr"}

	for _, row := range oracleStaleRows() {
		row := row
		t.Run(row.name, func(t *testing.T) {
			s, clock := newResolutionTestStore(t)
			now := clock.Now()

			beforeDoc := row.buildBefore()
			afterDoc := row.buildAfter()
			sidecar := oracleStaleSidecar(beforeDoc)
			deDoc := oracleStaleTranslated(beforeDoc, sidecar)
			afterJSON, err := json.Marshal(afterDoc)
			if err != nil {
				t.Fatalf("marshal after doc: %v", err)
			}
			deJSON, err := json.Marshal(deDoc)
			if err != nil {
				t.Fatalf("marshal de doc: %v", err)
			}

			t.Run("article", func(t *testing.T) {
				slug := "oracle-stale-" + row.name
				s.db.Exec(`INSERT INTO articles (title, slug, status, created_at, published_at, source_locale) VALUES (?, ?, 'published', ?, ?, 'en')`,
					"Oracle Stale "+row.name, slug, now, now)
				var id int64
				s.db.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id)
				if id == 0 {
					t.Fatal("article not created")
				}
				s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', 'en', ?, 1, ?)`,
					id, string(afterJSON), now)
				s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', 'de', ?, 1, ?)`,
					id, string(deJSON), now)

				rd, err := s.resolveArticleDocument(0, slug, "de", chain, "published")
				if err != nil {
					t.Fatalf("resolveArticleDocument: %v", err)
				}
				if rd == nil {
					t.Fatal("resolveArticleDocument returned nil")
				}
				if rd.Stale != row.wantStale {
					t.Errorf("Article Stale = %v, want %v", rd.Stale, row.wantStale)
				}
			})

			t.Run("petition", func(t *testing.T) {
				versionID, err := s.latestVersionID()
				if err != nil {
					t.Fatalf("latestVersionID: %v", err)
				}
				if _, err := s.db.Exec(`UPDATE content_documents SET document = ? WHERE entity_type = 'petition_version' AND entity_id = ? AND stage = 'published' AND locale = 'en'`,
					string(afterJSON), versionID); err != nil {
					t.Fatalf("update petition en doc: %v", err)
				}
				if _, err := s.db.Exec(`
					INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
					VALUES ('petition_version', ?, 'published', 'de', ?, 1, ?)
					ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
						document = excluded.document, rev = excluded.rev + 1, updated_at = excluded.updated_at`,
					versionID, string(deJSON), now); err != nil {
					t.Fatalf("insert petition de doc: %v", err)
				}

				d, err := s.PublicDataByLocale("de", chain)
				if err != nil {
					t.Fatalf("PublicDataByLocale: %v", err)
				}
				if d.Stale != row.wantStale {
					t.Errorf("Petition Stale = %v, want %v", d.Stale, row.wantStale)
				}
			})
		})
	}

	t.Run("inv_source_locale", func(t *testing.T) {
		s, clock := newResolutionTestStore(t)
		now := clock.Now()

		// Reuse the a_word_change scenario, which is stale when requested as
		// 'de'. Requesting the source locale itself must never be stale.
		beforeDoc := oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
		afterDoc := oracleStaleDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
		sidecar := oracleStaleSidecar(beforeDoc)
		deDoc := oracleStaleTranslated(beforeDoc, sidecar)
		afterJSON, _ := json.Marshal(afterDoc)
		deJSON, _ := json.Marshal(deDoc)

		t.Run("article", func(t *testing.T) {
			slug := "oracle-stale-inv-source-locale"
			s.db.Exec(`INSERT INTO articles (title, slug, status, created_at, published_at, source_locale) VALUES (?, ?, 'published', ?, ?, 'en')`,
				"Oracle Stale Inv Source Locale", slug, now, now)
			var id int64
			s.db.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id)
			s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', 'en', ?, 1, ?)`,
				id, string(afterJSON), now)
			s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', 'de', ?, 1, ?)`,
				id, string(deJSON), now)

			chain := []string{"de", "en", "fr"}
			rd, err := s.resolveArticleDocument(0, slug, "en", chain, "published")
			if err != nil {
				t.Fatalf("resolveArticleDocument: %v", err)
			}
			if rd == nil {
				t.Fatal("resolveArticleDocument returned nil")
			}
			if rd.Locale != "en" {
				t.Fatalf("resolved locale = %q, want 'en'", rd.Locale)
			}
			if rd.Stale {
				t.Errorf("Stale = true, want false (source locale is never stale)")
			}
		})

		t.Run("petition", func(t *testing.T) {
			versionID, err := s.latestVersionID()
			if err != nil {
				t.Fatalf("latestVersionID: %v", err)
			}
			s.db.Exec(`UPDATE content_documents SET document = ? WHERE entity_type = 'petition_version' AND entity_id = ? AND stage = 'published' AND locale = 'en'`,
				string(afterJSON), versionID)
			s.db.Exec(`
				INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
				VALUES ('petition_version', ?, 'published', 'de', ?, 1, ?)
				ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
					document = excluded.document, rev = excluded.rev + 1, updated_at = excluded.updated_at`,
				versionID, string(deJSON), now)

			chain := []string{"de", "en", "fr"}
			d, err := s.PublicDataByLocale("en", chain)
			if err != nil {
				t.Fatalf("PublicDataByLocale: %v", err)
			}
			if d.ResolvedLocale != "en" {
				t.Fatalf("resolved locale = %q, want 'en'", d.ResolvedLocale)
			}
			if d.Stale {
				t.Errorf("Stale = true, want false (source locale is never stale)")
			}
		})
	})

	t.Run("inv_empty_record", func(t *testing.T) {
		s, clock := newResolutionTestStore(t)
		now := clock.Now()

		// 'de' document carries no translation record at all.
		afterDoc := oracleStaleDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
		deDoc := oracleStaleDoc("DE: Why we act", "<p>DE: Sign now</p>", "DE: Every tree counts", "DE: A neighbour")
		afterJSON, _ := json.Marshal(afterDoc)
		deJSON, _ := json.Marshal(deDoc)

		t.Run("article", func(t *testing.T) {
			slug := "oracle-stale-inv-empty-record"
			s.db.Exec(`INSERT INTO articles (title, slug, status, created_at, published_at, source_locale) VALUES (?, ?, 'published', ?, ?, 'en')`,
				"Oracle Stale Inv Empty Record", slug, now, now)
			var id int64
			s.db.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id)
			s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', 'en', ?, 1, ?)`,
				id, string(afterJSON), now)
			s.db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', 'de', ?, 1, ?)`,
				id, string(deJSON), now)

			chain := []string{"en", "de", "fr"}
			rd, err := s.resolveArticleDocument(0, slug, "de", chain, "published")
			if err != nil {
				t.Fatalf("resolveArticleDocument: %v", err)
			}
			if rd == nil {
				t.Fatal("resolveArticleDocument returned nil")
			}
			if rd.Stale {
				t.Errorf("Stale = true, want false (empty translation record is never stale)")
			}
		})

		t.Run("petition", func(t *testing.T) {
			versionID, err := s.latestVersionID()
			if err != nil {
				t.Fatalf("latestVersionID: %v", err)
			}
			s.db.Exec(`UPDATE content_documents SET document = ? WHERE entity_type = 'petition_version' AND entity_id = ? AND stage = 'published' AND locale = 'en'`,
				string(afterJSON), versionID)
			s.db.Exec(`
				INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
				VALUES ('petition_version', ?, 'published', 'de', ?, 1, ?)
				ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
					document = excluded.document, rev = excluded.rev + 1, updated_at = excluded.updated_at`,
				versionID, string(deJSON), now)

			chain := []string{"en", "de", "fr"}
			d, err := s.PublicDataByLocale("de", chain)
			if err != nil {
				t.Fatalf("PublicDataByLocale: %v", err)
			}
			if d.Stale {
				t.Errorf("Stale = true, want false (empty translation record is never stale)")
			}
		})
	})
}
