package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"petition/internal/blocks"
	"petition/internal/testhelper"
)

// Issue #242, spec #241, ADR-0044. Pins, on unchanged code, what search
// engines see today: the head tags of every public page that declares
// languages, and the whole sitemap. These are the oracles for T2 (#243,
// which must leave every literal below byte-identical) and T3 (#244, the
// only ticket allowed to flip the two rows marked "FLIPS IN T3" below).
//
// Every expected value here is a literal observed by running the code on
// this branch, not computed by calling the code under test.
//
// Spec re-verification (see the comment left on #241): every claim the spec
// and this ticket make about the current code held on this base — the
// Article page's x-default walks the Fallback Chain via firstChainMatch/
// localeInList, the sitemap's buildAlternateLinks falls back to the first
// stored code and does not drop unregistered codes, the layout hard-codes
// "en" as x-default (base.html), only the Article page sets the three SEO
// fields, and AvailableLocales/BulkAvailableLocales have no ORDER BY. Rows
// come back from content_documents in locale (alphabetical) order because
// SQLite answers the (entity_type, entity_id, stage) equality scan off the
// table's composite primary key, which is confirmed by Article B's observed
// alternate order (de, en, fr) below — nothing moved from what the spec
// describes.

// oracleLocalePresenceHeadTagRe matches, in document order, the tags Locale
// Presence will govern (canonical, every alternate including x-default) and
// the two it deliberately does not (og:locale, og:locale:alternate — ADR-0037
// keeps them un-narrowed; T2/T3 must leave them alone too).
var oracleLocalePresenceHeadTagRe = regexp.MustCompile(`<link rel="(?:canonical|alternate)"[^>]*>|<meta property="og:locale(?::alternate)?"[^>]*>`)

// oracleLocalePresenceHeadTags extracts exactly those tags from body, one
// per line, in document order. It does not hash or pin anything else on the
// page: stale notices and body bytes belong to #224 and #230.
func oracleLocalePresenceHeadTags(body string) string {
	return strings.Join(oracleLocalePresenceHeadTagRe.FindAllString(body, -1), "\n")
}

// oracleLocalePresenceInsertPublished inserts one Published Copy directly on
// app.DB, bypassing the form publish path #230 deleted.
func oracleLocalePresenceInsertPublished(t *testing.T, app *testhelper.App, id int64, locale, title, bodyHTML string) {
	t.Helper()
	doc := blocks.ArticleBodyToDocument(title, bodyHTML)
	docJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	if _, err := app.DB.Exec(
		`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES ('article', ?, 'published', ?, ?, 1, ?)`,
		id, locale, string(docJSON), app.Clock.Now(),
	); err != nil {
		t.Fatalf("insert published content document: %v", err)
	}
}

// oracleLocalePresenceDeletePublished removes one Published Copy directly on
// app.DB.
func oracleLocalePresenceDeletePublished(t *testing.T, app *testhelper.App, id int64, locale string) {
	t.Helper()
	if _, err := app.DB.Exec(
		`DELETE FROM content_documents WHERE entity_type = 'article' AND entity_id = ? AND stage = 'published' AND locale = ?`,
		id, locale,
	); err != nil {
		t.Fatalf("delete published content document: %v", err)
	}
}

// oracleLocalePresenceSlug reads an Article's slug by id.
func oracleLocalePresenceSlug(t *testing.T, app *testhelper.App, id int64) string {
	t.Helper()
	var slug string
	if err := app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug); err != nil {
		t.Fatalf("query slug: %v", err)
	}
	return slug
}

// setupLocalePresenceFixture seeds Articles A-D and the fr,de,en Fallback
// Chain exactly as issue #242 specifies, through autosave + Publish (#232's
// surviving fixture helpers) for each Article's first (English) Published
// Copy, then direct SQL on app.DB for every other locale and for Source
// Locale — never through the form create or form publish paths, which #230
// deleted.
//
//	A: en source, en Published Copy only                 -- canonical fallback
//	B: en source, en, de, fr Published Copies            -- alternate order (stored order)
//	C: de source, de, fr Published Copies                -- x-default disagreement, page vs sitemap
//	D: de source, de, pl Published Copies (pl unregistered) -- the sitemap's unregistered alternate
func setupLocalePresenceFixture(t *testing.T, app *testhelper.App) (slugA, slugB, slugC, slugD string) {
	t.Helper()
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	if _, err := app.DB.Exec(`INSERT INTO settings (key, value) VALUES ('fallback_chain', 'fr,de,en') ON CONFLICT(key) DO UPDATE SET value = excluded.value`); err != nil {
		t.Fatalf("set fallback chain: %v", err)
	}

	idA := fixtureCreateArticle(t, app, cookies, "Article A", "<p>Article A body</p>")
	fixturePublishArticle(t, app, cookies, idA)

	idB := fixtureCreateArticle(t, app, cookies, "Article B", "<p>Article B body</p>")
	fixturePublishArticle(t, app, cookies, idB)
	oracleLocalePresenceInsertPublished(t, app, idB, "de", "Article B German", "<p>Article B German body</p>")
	oracleLocalePresenceInsertPublished(t, app, idB, "fr", "Article B French", "<p>Article B French body</p>")

	idC := fixtureCreateArticle(t, app, cookies, "Article C", "<p>placeholder</p>")
	fixturePublishArticle(t, app, cookies, idC)
	oracleLocalePresenceDeletePublished(t, app, idC, "en")
	oracleLocalePresenceInsertPublished(t, app, idC, "de", "Article C German", "<p>Article C German body</p>")
	oracleLocalePresenceInsertPublished(t, app, idC, "fr", "Article C French", "<p>Article C French body</p>")
	if _, err := app.DB.Exec(`UPDATE articles SET source_locale = 'de' WHERE id = ?`, idC); err != nil {
		t.Fatalf("set source locale: %v", err)
	}

	idD := fixtureCreateArticle(t, app, cookies, "Article D", "<p>placeholder</p>")
	fixturePublishArticle(t, app, cookies, idD)
	oracleLocalePresenceDeletePublished(t, app, idD, "en")
	oracleLocalePresenceInsertPublished(t, app, idD, "de", "Article D German", "<p>Article D German body</p>")
	oracleLocalePresenceInsertPublished(t, app, idD, "pl", "Article D Polish", "<p>Article D Polish body</p>")
	if _, err := app.DB.Exec(`UPDATE articles SET source_locale = 'de' WHERE id = ?`, idD); err != nil {
		t.Fatalf("set source locale: %v", err)
	}

	return oracleLocalePresenceSlug(t, app, idA),
		oracleLocalePresenceSlug(t, app, idB),
		oracleLocalePresenceSlug(t, app, idC),
		oracleLocalePresenceSlug(t, app, idD)
}

// TestOracleLocalePresenceHeads pins the status plus the extracted head tags
// (canonical, alternate incl. x-default, og:locale, og:locale:alternate) for
// the Petition page, the News list, and Articles A-D, each in en/de/fr, and
// the "/" redirect with no cookie and no Accept-Language. See #242/#241/
// ADR-0044. No row here may be flipped by T2 or T3.
func TestOracleLocalePresenceHeads(t *testing.T) {
	app := testhelper.NewApp(t)
	slugA, slugB, slugC, slugD := setupLocalePresenceFixture(t, app)

	cases := []struct {
		name string
		path string
		want string
	}{
		{"petition_en", "/en/", `<link rel="canonical" href="/en/">
<link rel="alternate" hreflang="en" href="/en/">
<link rel="alternate" hreflang="de" href="/de/">
<link rel="alternate" hreflang="fr" href="/fr/">
<link rel="alternate" hreflang="x-default" href="/en/">
<meta property="og:locale" content="en_US">
<meta property="og:locale:alternate" content="de_DE">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"petition_de", "/de/", `<link rel="canonical" href="/de/">
<link rel="alternate" hreflang="en" href="/en/">
<link rel="alternate" hreflang="de" href="/de/">
<link rel="alternate" hreflang="fr" href="/fr/">
<link rel="alternate" hreflang="x-default" href="/en/">
<meta property="og:locale" content="de_DE">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"petition_fr", "/fr/", `<link rel="canonical" href="/fr/">
<link rel="alternate" hreflang="en" href="/en/">
<link rel="alternate" hreflang="de" href="/de/">
<link rel="alternate" hreflang="fr" href="/fr/">
<link rel="alternate" hreflang="x-default" href="/en/">
<meta property="og:locale" content="fr_FR">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="de_DE">`},

		{"news_list_en", "/en/news", `<link rel="canonical" href="/en/news">
<link rel="alternate" hreflang="en" href="/en/news">
<link rel="alternate" hreflang="de" href="/de/news">
<link rel="alternate" hreflang="fr" href="/fr/news">
<link rel="alternate" hreflang="x-default" href="/en/news">
<meta property="og:locale" content="en_US">
<meta property="og:locale:alternate" content="de_DE">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"news_list_de", "/de/news", `<link rel="canonical" href="/de/news">
<link rel="alternate" hreflang="en" href="/en/news">
<link rel="alternate" hreflang="de" href="/de/news">
<link rel="alternate" hreflang="fr" href="/fr/news">
<link rel="alternate" hreflang="x-default" href="/en/news">
<meta property="og:locale" content="de_DE">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"news_list_fr", "/fr/news", `<link rel="canonical" href="/fr/news">
<link rel="alternate" hreflang="en" href="/en/news">
<link rel="alternate" hreflang="de" href="/de/news">
<link rel="alternate" hreflang="fr" href="/fr/news">
<link rel="alternate" hreflang="x-default" href="/en/news">
<meta property="og:locale" content="fr_FR">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="de_DE">`},

		// Article A: en only. Falls back to en at de/fr; canonical and
		// x-default both follow the resolved locale.
		{"article_a_en", "/en/news/" + slugA, `<link rel="canonical" href="/en/news/` + slugA + `">
<link rel="alternate" hreflang="en" href="/en/news/` + slugA + `">
<link rel="alternate" hreflang="x-default" href="/en/news/` + slugA + `">
<meta property="og:locale" content="en_US">
<meta property="og:locale:alternate" content="de_DE">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"article_a_de", "/de/news/" + slugA, `<link rel="canonical" href="/en/news/` + slugA + `">
<link rel="alternate" hreflang="en" href="/en/news/` + slugA + `">
<link rel="alternate" hreflang="x-default" href="/en/news/` + slugA + `">
<meta property="og:locale" content="de_DE">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"article_a_fr", "/fr/news/" + slugA, `<link rel="canonical" href="/en/news/` + slugA + `">
<link rel="alternate" hreflang="en" href="/en/news/` + slugA + `">
<link rel="alternate" hreflang="x-default" href="/en/news/` + slugA + `">
<meta property="og:locale" content="fr_FR">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="de_DE">`},

		// Article B: en, de, fr. Always self-canonical; alternates in
		// stored (alphabetical) order de, en, fr; x-default en (present).
		{"article_b_en", "/en/news/" + slugB, `<link rel="canonical" href="/en/news/` + slugB + `">
<link rel="alternate" hreflang="de" href="/de/news/` + slugB + `">
<link rel="alternate" hreflang="en" href="/en/news/` + slugB + `">
<link rel="alternate" hreflang="fr" href="/fr/news/` + slugB + `">
<link rel="alternate" hreflang="x-default" href="/en/news/` + slugB + `">
<meta property="og:locale" content="en_US">
<meta property="og:locale:alternate" content="de_DE">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"article_b_de", "/de/news/" + slugB, `<link rel="canonical" href="/de/news/` + slugB + `">
<link rel="alternate" hreflang="de" href="/de/news/` + slugB + `">
<link rel="alternate" hreflang="en" href="/en/news/` + slugB + `">
<link rel="alternate" hreflang="fr" href="/fr/news/` + slugB + `">
<link rel="alternate" hreflang="x-default" href="/en/news/` + slugB + `">
<meta property="og:locale" content="de_DE">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"article_b_fr", "/fr/news/" + slugB, `<link rel="canonical" href="/fr/news/` + slugB + `">
<link rel="alternate" hreflang="de" href="/de/news/` + slugB + `">
<link rel="alternate" hreflang="en" href="/en/news/` + slugB + `">
<link rel="alternate" hreflang="fr" href="/fr/news/` + slugB + `">
<link rel="alternate" hreflang="x-default" href="/en/news/` + slugB + `">
<meta property="og:locale" content="fr_FR">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="de_DE">`},

		// Article C: de, fr (de source). The Default Locale "en" has no
		// row, so x-default walks the chain fr,de,en to the first present
		// Locale: fr, in every requested Locale. At en, resolution itself
		// also walks the chain (fr is its head among {de,fr}), so canonical
		// follows to fr too; at de/fr the requested Locale resolves to
		// itself and canonical is self.
		{"article_c_en", "/en/news/" + slugC, `<link rel="canonical" href="/fr/news/` + slugC + `">
<link rel="alternate" hreflang="de" href="/de/news/` + slugC + `">
<link rel="alternate" hreflang="fr" href="/fr/news/` + slugC + `">
<link rel="alternate" hreflang="x-default" href="/fr/news/` + slugC + `">
<meta property="og:locale" content="en_US">
<meta property="og:locale:alternate" content="de_DE">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"article_c_de", "/de/news/" + slugC, `<link rel="canonical" href="/de/news/` + slugC + `">
<link rel="alternate" hreflang="de" href="/de/news/` + slugC + `">
<link rel="alternate" hreflang="fr" href="/fr/news/` + slugC + `">
<link rel="alternate" hreflang="x-default" href="/fr/news/` + slugC + `">
<meta property="og:locale" content="de_DE">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"article_c_fr", "/fr/news/" + slugC, `<link rel="canonical" href="/fr/news/` + slugC + `">
<link rel="alternate" hreflang="de" href="/de/news/` + slugC + `">
<link rel="alternate" hreflang="fr" href="/fr/news/` + slugC + `">
<link rel="alternate" hreflang="x-default" href="/fr/news/` + slugC + `">
<meta property="og:locale" content="fr_FR">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="de_DE">`},

		// Article D: de, pl (pl unregistered, de source). The page drops
		// pl from hreflang entirely; canonical and x-default both resolve
		// to de in every requested locale.
		{"article_d_en", "/en/news/" + slugD, `<link rel="canonical" href="/de/news/` + slugD + `">
<link rel="alternate" hreflang="de" href="/de/news/` + slugD + `">
<link rel="alternate" hreflang="x-default" href="/de/news/` + slugD + `">
<meta property="og:locale" content="en_US">
<meta property="og:locale:alternate" content="de_DE">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"article_d_de", "/de/news/" + slugD, `<link rel="canonical" href="/de/news/` + slugD + `">
<link rel="alternate" hreflang="de" href="/de/news/` + slugD + `">
<link rel="alternate" hreflang="x-default" href="/de/news/` + slugD + `">
<meta property="og:locale" content="de_DE">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="fr_FR">`},
		{"article_d_fr", "/fr/news/" + slugD, `<link rel="canonical" href="/de/news/` + slugD + `">
<link rel="alternate" hreflang="de" href="/de/news/` + slugD + `">
<link rel="alternate" hreflang="x-default" href="/de/news/` + slugD + `">
<meta property="og:locale" content="fr_FR">
<meta property="og:locale:alternate" content="en_US">
<meta property="og:locale:alternate" content="de_DE">`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, c.path, nil)
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("GET %s: status = %d, want 200\nbody: %s", c.path, rr.Code, rr.Body.String())
			}
			if got := oracleLocalePresenceHeadTags(rr.Body.String()); got != c.want {
				t.Errorf("GET %s head tags mismatch\ngot:\n%s\nwant:\n%s", c.path, got, c.want)
			}
		})
	}

	// "/" with no cookie and no Accept-Language resolves to the Default
	// Locale and 302s there.
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusFound {
		t.Errorf("GET /: status = %d, want 302", rr.Code)
	}
	if loc := rr.Header().Get("Location"); loc != "/en/" {
		t.Errorf("GET /: Location = %q, want %q", loc, "/en/")
	}
}

// TestOracleLocalePresenceSitemap pins the status, Content-Type, and whole
// body of /sitemap.xml over the same fixture. See #242/#241/ADR-0044. The
// two lines marked "FLIPS IN T3" below are the only lines T3 (#244) may
// change: Article C's x-default (de -> fr, on both of its entries) and
// Article D's unregistered pl alternate (removed).
func TestOracleLocalePresenceSitemap(t *testing.T) {
	app := testhelper.NewApp(t)
	setupLocalePresenceFixture(t, app)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /sitemap.xml: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/xml; charset=utf-8" {
		t.Errorf("Content-Type = %q, want %q", ct, "application/xml; charset=utf-8")
	}

	wantLines := []string{
		`<?xml version="1.0" encoding="UTF-8"?>`,
		`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">`,
		`  <url>`,
		`    <loc>/en/</loc>`,
		`    <changefreq>daily</changefreq>`,
		`    <priority>1.0</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/de/</loc>`,
		`    <changefreq>daily</changefreq>`,
		`    <priority>1.0</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/fr/</loc>`,
		`    <changefreq>daily</changefreq>`,
		`    <priority>1.0</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/en/news</loc>`,
		`    <changefreq>weekly</changefreq>`,
		`    <priority>0.8</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/news"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/news"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/news"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/news"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/de/news</loc>`,
		`    <changefreq>weekly</changefreq>`,
		`    <priority>0.8</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/news"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/news"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/news"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/news"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/fr/news</loc>`,
		`    <changefreq>weekly</changefreq>`,
		`    <priority>0.8</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/news"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/news"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/news"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/news"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/en/privacy</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.4</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/privacy"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/privacy"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/privacy"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/privacy"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/de/privacy</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.4</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/privacy"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/privacy"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/privacy"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/privacy"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/fr/privacy</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.4</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/privacy"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/privacy"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/privacy"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/privacy"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/en/contact</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.4</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/contact"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/contact"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/contact"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/contact"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/de/contact</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.4</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/contact"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/contact"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/contact"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/contact"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/fr/contact</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.4</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/contact"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/contact"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/contact"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/contact"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/en/news/article-a</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.6</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/news/article-a"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/news/article-a"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/de/news/article-b</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.6</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/news/article-b"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/news/article-b"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/news/article-b"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/news/article-b"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/en/news/article-b</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.6</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/news/article-b"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/news/article-b"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/news/article-b"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/news/article-b"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/fr/news/article-b</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.6</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/news/article-b"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="en" href="/en/news/article-b"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/news/article-b"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/en/news/article-b"></link>`,
		`  </url>`,
		`  <url>`,
		`    <loc>/de/news/article-c</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.6</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/news/article-c"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/news/article-c"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/de/news/article-c"></link>`, // FLIPS IN T3 (#241, ADR-0044): x-default follows the Fallback Chain → fr
		`  </url>`,
		`  <url>`,
		`    <loc>/fr/news/article-c</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.6</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/news/article-c"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="fr" href="/fr/news/article-c"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/de/news/article-c"></link>`, // FLIPS IN T3 (#241, ADR-0044): x-default follows the Fallback Chain → fr
		`  </url>`,
		`  <url>`,
		`    <loc>/de/news/article-d</loc>`,
		`    <changefreq>monthly</changefreq>`,
		`    <priority>0.6</priority>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="de" href="/de/news/article-d"></link>`,
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="pl" href="/pl/news/article-d"></link>`, // FLIPS IN T3 (#241, ADR-0044): unregistered pl alternate removed
		`    <link xmlns="http://www.w3.org/1999/xhtml" rel="alternate" hreflang="x-default" href="/de/news/article-d"></link>`,
		`  </url>`,
		`</urlset>`,
	}
	want := strings.Join(wantLines, "\n")

	if got := rr.Body.String(); got != want {
		t.Errorf("sitemap body mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}
