package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"petition/internal/blocks"
	"petition/internal/testhelper"
)

// oracleSummaryGlued is the "words glued together" string today's rendered-HTML
// tag-stripper produces for the shared multi-block fixture document (issue
// #211): a Heading, a two-paragraph Rich Text Block with a list and a line
// break, a Quote with attribution, and a captioned Image. The Summary ticket
// (T2) is the only ticket allowed to flip this literal.
const oracleSummaryGlued = "Why we actThe council meets on Friday.Bring a friendand a sign.WaterTreesEvery tree countsA neighbourPlanting day in March"

// oracleSummarySpaced is the Summary-derived, never-glued form of the same
// fixture document, per issue #212 (T2): a space between every Text Slot and
// at the p, li and br boundaries inside the Rich Text Block's markup.
const oracleSummarySpaced = "Why we act The council meets on Friday. Bring a friend and a sign. Water Trees Every tree counts A neighbour Planting day in March"

// oracleSummaryFixtureBlocks returns the shared Block Document fixture from
// issue #211: Heading, Rich Text, Quote, Image.
func oracleSummaryFixtureBlocks() []blocks.Block {
	return []blocks.Block{
		{ID: "heading", Type: blocks.BlockTypeHeading, Heading: &blocks.HeadingFields{Text: "Why we act", Level: 2}},
		{ID: "richtext", Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{
			HTML: "<p>The council meets on Friday.</p><p>Bring a friend<br>and a sign.</p><ul><li>Water</li><li>Trees</li></ul>",
		}},
		{ID: "quote", Type: blocks.BlockTypeQuote, Quote: &blocks.QuoteFields{Text: "Every tree counts", Attribution: "A neighbour"}},
		{ID: "image", Type: blocks.BlockTypeImage, Image: &blocks.ImageFields{
			Src: "/uploads/ab/oracle.jpg", Alt: "Volunteers planting", Title: "Planting day", Caption: "Planting day in March", Decorative: false,
		}},
	}
}

func oracleSummaryFixtureDoc(title *string) *blocks.Document {
	return &blocks.Document{Schema: 1, Title: title, Blocks: oracleSummaryFixtureBlocks()}
}

// setupOracleSummaryArticle creates and publishes an Article titled "Oracle
// Article" whose body is the shared fixture document. Returns its slug.
// Goes through autosave create (not form create): the web fixtures'
// fixtureCreateArticle only builds a single Rich Text Block from title+HTML,
// so this reuses the same autosave-create seam directly to carry the
// multi-block fixture document (issue #232).
func setupOracleSummaryArticle(t *testing.T, app *testhelper.App) string {
	t.Helper()

	title := "Oracle Article"
	doc := oracleSummaryFixtureDoc(&title)
	docJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal fixture doc: %v", err)
	}

	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/autosave", csrfToken, allCookies, string(docJSON), 0)
	if status != http.StatusOK {
		t.Fatalf("create oracle article: status = %d, want 200\nbody: %s", status, body)
	}
	var resp struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode autosave create response: %v", err)
	}

	fixturePublishArticle(t, app, cookies, resp.ID)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, resp.ID).Scan(&slug) //nolint:errcheck
	return slug
}

// setupOracleSummaryPetitionBody publishes the shared fixture document as the
// Petition Body, through autosave and the real admin publish endpoint.
func setupOracleSummaryPetitionBody(t *testing.T, app *testhelper.App) {
	t.Helper()

	doc := oracleSummaryFixtureDoc(nil)
	docJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal fixture doc: %v", err)
	}

	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rev := fixturePetitionRev(t, app, cookies)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	status, body := oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies, string(docJSON), rev)
	if status != http.StatusOK {
		t.Fatalf("autosave oracle petition body: status = %d, want 200\nbody: %s", status, body)
	}

	rr := fixturePublishPetition(t, app, cookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish oracle petition body: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}
}

// TestOracleSummary pinned the "glued together" meta descriptions,
// og:description and News excerpt derived from rendered-HTML tag-stripping
// (issue #211). The Summary ticket (T2, issue #212) flips the five subtests
// below to the never-glued, spaced form; petition_seed_meta_description stays
// unchanged because its single-sentence seed body is byte-identical either way.
func TestOracleSummary(t *testing.T) {
	t.Run("article_meta_description", func(t *testing.T) {
		app := testhelper.NewApp(t)
		slug := setupOracleSummaryArticle(t, app)

		rr := adminGetPage(t, app, "/en/news/"+slug, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /en/news/%s: status = %d, want 200", slug, rr.Code)
		}
		want := `<meta name="description" content="` + oracleSummarySpaced + `">`
		if !strings.Contains(rr.Body.String(), want) {
			t.Errorf("article page missing spaced meta description\nwant substring: %s\ngot: %s", want, rr.Body.String())
		}
	})

	t.Run("article_og_description", func(t *testing.T) {
		app := testhelper.NewApp(t)
		slug := setupOracleSummaryArticle(t, app)

		rr := adminGetPage(t, app, "/en/news/"+slug, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /en/news/%s: status = %d, want 200", slug, rr.Code)
		}
		want := `<meta property="og:description" content="` + oracleSummarySpaced + `">`
		if !strings.Contains(rr.Body.String(), want) {
			t.Errorf("article page missing spaced og:description\nwant substring: %s\ngot: %s", want, rr.Body.String())
		}
	})

	t.Run("news_excerpt", func(t *testing.T) {
		app := testhelper.NewApp(t)
		setupOracleSummaryArticle(t, app)

		rr := adminGetPage(t, app, "/en/news", nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /en/news: status = %d, want 200", rr.Code)
		}
		if !strings.Contains(rr.Body.String(), oracleSummarySpaced) {
			t.Errorf("news list missing spaced excerpt\nwant substring: %s\ngot: %s", oracleSummarySpaced, rr.Body.String())
		}
	})

	t.Run("petition_meta_description", func(t *testing.T) {
		app := testhelper.NewApp(t)
		setupOracleSummaryPetitionBody(t, app)

		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/en/", nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /en/: status = %d, want 200", rr.Code)
		}
		want := `<meta name="description" content="` + oracleSummarySpaced + `">`
		if !strings.Contains(rr.Body.String(), want) {
			t.Errorf("petition page missing spaced meta description\nwant substring: %s\ngot: %s", want, rr.Body.String())
		}
	})

	t.Run("petition_meta_description_closed", func(t *testing.T) {
		app := testhelper.NewApp(t)
		setupOracleSummaryPetitionBody(t, app)

		if _, err := app.DB.Exec(`UPDATE petitions SET open = 0`); err != nil {
			t.Fatalf("close petition: %v", err)
		}

		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/en/", nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /en/: status = %d, want 200", rr.Code)
		}
		want := `<meta name="description" content="` + oracleSummarySpaced + `">`
		if !strings.Contains(rr.Body.String(), want) {
			t.Errorf("closed petition page missing spaced meta description\nwant substring: %s\ngot: %s", want, rr.Body.String())
		}
	})

	t.Run("petition_seed_meta_description", func(t *testing.T) {
		// T2 must not flip this one: the seeded single-sentence Petition Body
		// is a single short paragraph, byte-identical before and after.
		app := testhelper.NewApp(t)

		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/en/", nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /en/: status = %d, want 200", rr.Code)
		}
		want := `<meta name="description" content="` + testhelper.InitialPetitionBody + `">`
		if !strings.Contains(rr.Body.String(), want) {
			t.Errorf("seeded petition page missing meta description\nwant substring: %s\ngot: %s", want, rr.Body.String())
		}
	})
}
