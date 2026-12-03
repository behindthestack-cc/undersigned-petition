package web_test

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"petition/internal/blocks"
	"petition/internal/testhelper"
)

// TestOracleStaleNotice pins today's stale-notice verdicts (ADR-0040's
// "before" column) at handler level — the notice on the /de/… page — for
// both Article and Petition, before any refactor touches the staleness
// code. See issue #211. The rows mirror internal/store's TestOracleStale.

const oracleStaleNoticeText = "Das Original wurde geändert"

const (
	oracleStaleWebHeadingID  = "oracle-stale-web-heading"
	oracleStaleWebRichTextID = "oracle-stale-web-richtext"
	oracleStaleWebQuoteID    = "oracle-stale-web-quote"
)

func oracleStaleWebDoc(headingText, richHTML, quoteText, quoteAttribution string) *blocks.Document {
	return &blocks.Document{
		Schema: 1,
		Blocks: []blocks.Block{
			{ID: oracleStaleWebHeadingID, Type: blocks.BlockTypeHeading, Heading: &blocks.HeadingFields{Text: headingText, Level: 2}},
			{ID: oracleStaleWebRichTextID, Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: richHTML}},
			{ID: oracleStaleWebQuoteID, Type: blocks.BlockTypeQuote, Quote: &blocks.QuoteFields{Text: quoteText, Attribution: quoteAttribution}},
		},
	}
}

func oracleStaleWebDocNoQuote(headingText, richHTML string) *blocks.Document {
	return &blocks.Document{
		Schema: 1,
		Blocks: []blocks.Block{
			{ID: oracleStaleWebHeadingID, Type: blocks.BlockTypeHeading, Heading: &blocks.HeadingFields{Text: headingText, Level: 2}},
			{ID: oracleStaleWebRichTextID, Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: richHTML}},
		},
	}
}

// oracleStaleWebSidecar builds a translation record covering every Text Slot
// of src, hashed through blocks.Extract + blocks.SourceHash. This is the
// single helper every staleness fixture in this package builds its sidecar
// with — T3 changes only this helper's hashing (ADR-0040), per issue #211.
func oracleStaleWebSidecar(src *blocks.Document) blocks.TranslationSidecar {
	sidecar := blocks.TranslationSidecar{}
	for _, slot := range blocks.Extract(src) {
		sidecar[slot.Path] = blocks.TranslationEntry{
			SourceHash: blocks.SourceHash(slot.Text, slot.Markup),
			Provenance: "machine",
		}
	}
	return sidecar
}

// oracleStaleWebStripTags strips HTML tags and decodes entities, a stand-in
// for the deleted blocks.PlainText (#240) kept local to this fixture.
func oracleStaleWebStripTags(s string) string {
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

func oracleStaleWebTranslated(src *blocks.Document, sidecar blocks.TranslationSidecar) *blocks.Document {
	doc := oracleStaleWebDoc(
		"DE: "+src.Blocks[0].Heading.Text,
		"<p>DE: "+oracleStaleWebStripTags(src.Blocks[1].RichText.HTML)+"</p>",
		"DE: "+src.Blocks[2].Quote.Text,
		"DE: "+src.Blocks[2].Quote.Attribution,
	)
	doc.Translation = sidecar
	return doc
}

type oracleStaleWebRow struct {
	name        string
	buildBefore func() *blocks.Document
	buildAfter  func() *blocks.Document
	wantStale   bool
}

func oracleStaleWebRows() []oracleStaleWebRow {
	return []oracleStaleWebRow{
		{
			name: "a_word_change",
			buildBefore: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "b1_tag_swap",
			buildBefore: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign <strong>now</strong></p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign <em>now</em></p>", "Every tree counts", "A neighbour")
			},
			wantStale: false,
		},
		{
			name: "b2_href_edit",
			buildBefore: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", `<p>Sign <a href="https://example.org/a">now</a></p>`, "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", `<p>Sign <a href="https://example.org/b">now</a></p>`, "Every tree counts", "A neighbour")
			},
			wantStale: false,
		},
		{
			name: "b3_wrap_new_element",
			buildBefore: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign <strong>now</strong></p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "c_case_only",
			buildBefore: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleWebDoc("Why We Act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "d_punctuation_only",
			buildBefore: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign now!</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "e_accent_only",
			buildBefore: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Wir kämpfen für Bäume</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Wir kämpfen för Bäume</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "f_block_deleted",
			buildBefore: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document { return oracleStaleWebDocNoQuote("Why we act", "<p>Sign now</p>") },
			wantStale:  true,
		},
		{
			name: "g_slot_emptied",
			buildBefore: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *blocks.Document {
				return oracleStaleWebDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "")
			},
			wantStale: true,
		},
	}
}

// setupOracleStaleWebArticle inserts a published Article directly (bypassing
// HTTP, as insertArticleDirectly does at store level), with the given en
// Published Copy and de Published Copy. Returns the slug.
func setupOracleStaleWebArticle(t *testing.T, app *testhelper.App, slug string, afterDoc, deDoc *blocks.Document) {
	t.Helper()
	now := app.Clock.Now()

	afterJSON, err := json.Marshal(afterDoc)
	if err != nil {
		t.Fatalf("marshal after doc: %v", err)
	}
	deJSON, err := json.Marshal(deDoc)
	if err != nil {
		t.Fatalf("marshal de doc: %v", err)
	}

	if _, err := app.DB.Exec(`INSERT INTO articles (title, slug, status, created_at, published_at, source_locale) VALUES (?, ?, 'published', ?, ?, 'en')`,
		"Oracle Stale "+slug, slug, now, now); err != nil {
		t.Fatalf("insert article: %v", err)
	}
	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("oracle stale article not created")
	}
	if _, err := app.DB.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', 'en', ?, 1, ?)`,
		id, string(afterJSON), now); err != nil {
		t.Fatalf("insert en doc: %v", err)
	}
	if _, err := app.DB.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', 'de', ?, 1, ?)`,
		id, string(deJSON), now); err != nil {
		t.Fatalf("insert de doc: %v", err)
	}
}

// setupOracleStaleWebPetition overwrites the (singleton, seeded) Petition
// Version's en Published Copy and inserts/updates its de Published Copy.
func setupOracleStaleWebPetition(t *testing.T, app *testhelper.App, afterDoc, deDoc *blocks.Document) {
	t.Helper()
	now := app.Clock.Now()

	var versionID int64
	if err := app.DB.QueryRow(`SELECT id FROM petition_versions ORDER BY created_at DESC, id DESC LIMIT 1`).Scan(&versionID); err != nil {
		t.Fatalf("find latest petition version: %v", err)
	}

	afterJSON, err := json.Marshal(afterDoc)
	if err != nil {
		t.Fatalf("marshal after doc: %v", err)
	}
	deJSON, err := json.Marshal(deDoc)
	if err != nil {
		t.Fatalf("marshal de doc: %v", err)
	}

	if _, err := app.DB.Exec(`UPDATE content_documents SET document = ? WHERE entity_type = 'petition_version' AND entity_id = ? AND stage = 'published' AND locale = 'en'`,
		string(afterJSON), versionID); err != nil {
		t.Fatalf("update petition en doc: %v", err)
	}
	if _, err := app.DB.Exec(`
		INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
		VALUES ('petition_version', ?, 'published', 'de', ?, 1, ?)
		ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
			document = excluded.document, rev = excluded.rev + 1, updated_at = excluded.updated_at`,
		versionID, string(deJSON), now); err != nil {
		t.Fatalf("insert petition de doc: %v", err)
	}
}

func TestOracleStaleNotice(t *testing.T) {
	for _, row := range oracleStaleWebRows() {
		row := row
		t.Run(row.name, func(t *testing.T) {
			beforeDoc := row.buildBefore()
			afterDoc := row.buildAfter()
			sidecar := oracleStaleWebSidecar(beforeDoc)
			deDoc := oracleStaleWebTranslated(beforeDoc, sidecar)

			t.Run("article", func(t *testing.T) {
				app := testhelper.NewApp(t)
				slug := "oracle-stale-notice-" + row.name
				setupOracleStaleWebArticle(t, app, slug, afterDoc, deDoc)

				rr := adminGetPage(t, app, "/de/news/"+slug, nil)
				if rr.Code != http.StatusOK {
					t.Fatalf("GET /de/news/%s: status = %d, want 200", slug, rr.Code)
				}
				got := strings.Contains(rr.Body.String(), oracleStaleNoticeText)
				if got != row.wantStale {
					t.Errorf("stale notice present = %v, want %v\nbody: %s", got, row.wantStale, rr.Body.String())
				}
			})

			t.Run("petition", func(t *testing.T) {
				app := testhelper.NewApp(t)
				setupOracleStaleWebPetition(t, app, afterDoc, deDoc)

				rr := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, "/de/", nil)
				app.Handler.ServeHTTP(rr, req)
				if rr.Code != http.StatusOK {
					t.Fatalf("GET /de/: status = %d, want 200", rr.Code)
				}
				got := strings.Contains(rr.Body.String(), oracleStaleNoticeText)
				if got != row.wantStale {
					t.Errorf("stale notice present = %v, want %v\nbody: %s", got, row.wantStale, rr.Body.String())
				}
			})
		})
	}

	t.Run("inv_source_locale", func(t *testing.T) {
		// Reuse the a_word_change scenario, which is stale when requested as
		// 'de'. Requesting the source locale itself must never show the notice.
		beforeDoc := oracleStaleWebDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
		afterDoc := oracleStaleWebDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
		sidecar := oracleStaleWebSidecar(beforeDoc)
		deDoc := oracleStaleWebTranslated(beforeDoc, sidecar)

		t.Run("article", func(t *testing.T) {
			app := testhelper.NewApp(t)
			slug := "oracle-stale-notice-inv-source-locale"
			setupOracleStaleWebArticle(t, app, slug, afterDoc, deDoc)

			rr := adminGetPage(t, app, "/en/news/"+slug, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("GET /en/news/%s: status = %d, want 200", slug, rr.Code)
			}
			if strings.Contains(rr.Body.String(), oracleStaleNoticeText) {
				t.Errorf("source locale page should never show stale notice, got: %s", rr.Body.String())
			}
		})

		t.Run("petition", func(t *testing.T) {
			app := testhelper.NewApp(t)
			setupOracleStaleWebPetition(t, app, afterDoc, deDoc)

			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/en/", nil)
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("GET /en/: status = %d, want 200", rr.Code)
			}
			if strings.Contains(rr.Body.String(), oracleStaleNoticeText) {
				t.Errorf("source locale page should never show stale notice, got: %s", rr.Body.String())
			}
		})
	})

	t.Run("inv_empty_record", func(t *testing.T) {
		// 'de' document carries no translation record at all.
		afterDoc := oracleStaleWebDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
		deDoc := oracleStaleWebDoc("DE: Why we act", "<p>DE: Sign now</p>", "DE: Every tree counts", "DE: A neighbour")

		t.Run("article", func(t *testing.T) {
			app := testhelper.NewApp(t)
			slug := "oracle-stale-notice-inv-empty-record"
			setupOracleStaleWebArticle(t, app, slug, afterDoc, deDoc)

			rr := adminGetPage(t, app, "/de/news/"+slug, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("GET /de/news/%s: status = %d, want 200", slug, rr.Code)
			}
			if strings.Contains(rr.Body.String(), oracleStaleNoticeText) {
				t.Errorf("empty translation record should never be stale, got: %s", rr.Body.String())
			}
		})

		t.Run("petition", func(t *testing.T) {
			app := testhelper.NewApp(t)
			setupOracleStaleWebPetition(t, app, afterDoc, deDoc)

			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/de/", nil)
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("GET /de/: status = %d, want 200", rr.Code)
			}
			if strings.Contains(rr.Body.String(), oracleStaleNoticeText) {
				t.Errorf("empty translation record should never be stale, got: %s", rr.Body.String())
			}
		})
	})
}
