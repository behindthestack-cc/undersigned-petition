package web_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"petition/internal/blocks"
	"petition/internal/testhelper"
)

// oraclePublishDumpArticleRow dumps the Article row's publish-relevant
// columns: status, slug, published_at, published_image_path and
// last_published_at. See issue #231.
func oraclePublishDumpArticleRow(t *testing.T, app *testhelper.App, id int64) string {
	t.Helper()
	var status, slug, publishedImagePath string
	var publishedAt, lastPublishedAt sql.NullTime
	err := app.DB.QueryRow(`
		SELECT status, COALESCE(slug,''), published_at, COALESCE(published_image_path,''), last_published_at
		FROM articles WHERE id = ?`, id,
	).Scan(&status, &slug, &publishedAt, &publishedImagePath, &lastPublishedAt)
	if err != nil {
		t.Fatalf("dump article row: %v", err)
	}
	pubAt := "NULL"
	if publishedAt.Valid {
		pubAt = publishedAt.Time.UTC().Format(time.RFC3339)
	}
	lastPubAt := "NULL"
	if lastPublishedAt.Valid {
		lastPubAt = lastPublishedAt.Time.UTC().Format(time.RFC3339)
	}
	return fmt.Sprintf("ARTICLE id=%d status=%s slug=%q published_at=%s published_image_path=%q last_published_at=%s\n",
		id, status, slug, pubAt, publishedImagePath, lastPubAt)
}

// oraclePublishDumpArticle combines the Article row dump with the
// content_documents + audit_log dump oracleCDDumpRows already provides.
func oraclePublishDumpArticle(t *testing.T, app *testhelper.App, id int64) string {
	t.Helper()
	return oraclePublishDumpArticleRow(t, app, id) + oracleCDDumpRows(t, app, "article", id)
}

// oraclePublishCreateDraft creates a draft Article through autosave create
// (never audited), returning its id. This is the T1b fixtures ticket's
// future "Create: through autosave create" seam, used here only because it
// starts every row from a clean (zero audit rows) state.
func oraclePublishCreateDraft(t *testing.T, app *testhelper.App, cookies []*http.Cookie, docJSON string) int64 {
	t.Helper()
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/autosave", csrfToken, allCookies, docJSON, 0)
	if status != http.StatusOK {
		t.Fatalf("create draft: status = %d, want 200\nbody: %s", status, body)
	}
	var resp struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("create draft: decode response: %v", err)
	}
	return resp.ID
}

// TestOraclePublishArticle pins today's behaviour of
// POST /admin/articles/{id}/publish, before spec #230's Article Publish
// ticket (T5) replaces it with one Publish operation. Every expected value
// below is a literal observed by running the current code. Rows A1-A7 are
// issue #231's.
func TestOraclePublishArticle(t *testing.T) {
	t.Run("A1_publish_a_draft", func(t *testing.T) { // FLIPPED BY: T5 Article Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		id := oraclePublishCreateDraft(t, app, cookies,
			`{"schema":1,"title":"A1 Seed","blocks":[{"id":"a1000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>seed</p>"}]}`)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken},
			"title":      {"A1 Published"},
			"body":       {`{"schema":1,"title":"A1 Published","blocks":[{"id":"a1000000-0000-4000-8000-000000000002","type":"rich_text","html":"<p>Published body</p>"}]}`},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		wantLocation := "/admin/articles/" + itoa(id) + "/edit"
		if got := rr.Header().Get("Location"); got != wantLocation {
			t.Errorf("Location = %q, want %q", got, wantLocation)
		}

		oracleCDAssertRows(t, "A1", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=published slug="a1-published" published_at=2025-01-01T00:00:01Z published_image_path="" last_published_at=2025-01-01T00:00:01Z`+"\n"+
			`CD entity=article/1 stage=published locale=en rev=2 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003ePublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"A1 Published"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=2 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:00Z last_saved_hash="8dfad03cd7a2251e0bfab0921e679db94d89d9f8fe0576296052cc0c04b9d5df" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003ePublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"A1 Published"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n")
		// article_saved + article_published: Publish today still re-saves the
		// posted body as the Working Copy (an audited Edit) before promoting it.
	})

	t.Run("A2_publish_changes_on_published", func(t *testing.T) { // FLIPPED BY: T5 Article Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		id := oraclePublishCreateDraft(t, app, cookies,
			`{"schema":1,"title":"A2 Seed","blocks":[{"id":"a2000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>seed</p>"}]}`)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken},
			"title":      {"A2 First"},
			"body":       {`{"schema":1,"title":"A2 First","blocks":[{"id":"a2000000-0000-4000-8000-000000000002","type":"rich_text","html":"<p>First publish</p>"}]}`},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("first publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		app.Clock.Advance(time.Second)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies,
			`{"schema":1,"title":"A2 Autosaved","blocks":[{"id":"a2000000-0000-4000-8000-000000000003","type":"rich_text","html":"<p>Autosaved change</p>"}]}`, 2)
		if status != http.StatusOK {
			t.Fatalf("autosave: status = %d, want 200\nbody: %s", status, body)
		}

		app.Clock.Advance(time.Second)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr = postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken},
			"title":      {"A2 Second"},
			"body":       {`{"schema":1,"title":"A2 Second","blocks":[{"id":"a2000000-0000-4000-8000-000000000004","type":"rich_text","html":"<p>Second publish</p>"}]}`},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("second publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		wantLocation := "/admin/articles/" + itoa(id) + "/edit"
		if got := rr.Header().Get("Location"); got != wantLocation {
			t.Errorf("Location = %q, want %q", got, wantLocation)
		}

		oracleCDAssertRows(t, "A2", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=published slug="a2-first" published_at=2025-01-01T00:00:01Z published_image_path="" last_published_at=2025-01-01T00:00:03Z`+"\n"+
			`CD entity=article/1 stage=published locale=en rev=5 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:03Z document={"blocks":[{"html":"\u003cp\u003eSecond publish\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"A2 Second"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=4 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:02Z last_saved_hash="cc0c49f38b5ec843cfb62e96f4f7ec89e2f21d2470e02bcc3a3c79c141618b50" updated_at=2025-01-01T00:00:03Z document={"blocks":[{"html":"\u003cp\u003eSecond publish\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"A2 Second"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n"+
			`AUDIT id=4 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=5 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n")
		// Same shape as A1: the second publish adds exactly two more audit
		// rows (article_saved, article_published) on top of the first
		// publish's two.
	})

	t.Run("A3_publish_when_up_to_date", func(t *testing.T) { // FLIPPED BY: T5 Article Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		id := oraclePublishCreateDraft(t, app, cookies,
			`{"schema":1,"title":"A3 Seed","blocks":[{"id":"a3000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>seed</p>"}]}`)

		app.Clock.Advance(time.Second)
		publishDoc := `{"schema":1,"title":"A3","blocks":[{"id":"a3000000-0000-4000-8000-000000000002","type":"rich_text","html":"<p>Up to date body</p>"}]}`
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken}, "title": {"A3"}, "body": {publishDoc},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("first publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		app.Clock.Advance(time.Second)
		// Publish again with the exact same title and document: nothing
		// changed, but today's code has no up-to-date check.
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr = postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken}, "title": {"A3"}, "body": {publishDoc},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("up-to-date publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		oracleCDAssertRows(t, "A3", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=published slug="a3" published_at=2025-01-01T00:00:01Z published_image_path="" last_published_at=2025-01-01T00:00:02Z`+"\n"+
			`CD entity=article/1 stage=published locale=en rev=4 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:02Z document={"blocks":[{"html":"\u003cp\u003eUp to date body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"A3"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=3 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:00Z last_saved_hash="2bc3d570493ccdb2a0a5f5514f6af99a50ae3334ce5cc7be3ae32fe5e39682b0" updated_at=2025-01-01T00:00:02Z document={"blocks":[{"html":"\u003cp\u003eUp to date body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"A3"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n"+
			`AUDIT id=4 timestamp=2025-01-01T00:00:02Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=5 timestamp=2025-01-01T00:00:02Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n")
		// It promotes again, writes two more audit rows, and moves
		// last-published-at even though nothing actually changed.
	})

	t.Run("A4_empty_title", func(t *testing.T) { // FLIPPED BY: T5 Article Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		id := oraclePublishCreateDraft(t, app, cookies,
			`{"schema":1,"title":"A4 Seed","blocks":[{"id":"a4000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>seed</p>"}]}`)

		before := oraclePublishDumpArticle(t, app, id)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken},
			"title":      {""},
			"body":       {`{"schema":1,"title":"","blocks":[{"id":"a4000000-0000-4000-8000-000000000002","type":"rich_text","html":"<p>Body</p>"}]}`},
		}, allCookies)
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
		}
		if got := rr.Body.String(); got != "title is required\n" {
			t.Errorf("body = %q, want %q", got, "title is required\n")
		}

		if got := oraclePublishDumpArticle(t, app, id); got != before {
			t.Errorf("A4: a refusal wrote something\n--- got ---\n%s--- before ---\n%s", got, before)
		}
	})

	t.Run("A5_no_visible_text", func(t *testing.T) { // FLIPPED BY: T5 Article Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		id := oraclePublishCreateDraft(t, app, cookies,
			`{"schema":1,"title":"A5 Seed","blocks":[{"id":"a5000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>seed</p>"}]}`)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken},
			"title":      {"A5 Title"},
			"body":       {`{"schema":1,"title":"A5 Title","blocks":[{"id":"a5000000-0000-4000-8000-000000000002","type":"rich_text","html":""}]}`},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		oracleCDAssertRows(t, "A5", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=published slug="a5-title" published_at=2025-01-01T00:00:01Z published_image_path="" last_published_at=2025-01-01T00:00:01Z`+"\n"+
			`CD entity=article/1 stage=published locale=en rev=2 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"A5 Title"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=2 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:00Z last_saved_hash="fcf66e4a21f55da312ce51ee07fb8510f77d460ad43ee846e50dbba4eea94ae7" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"A5 Title"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n")
		// A document whose only Block has no Visible Text still publishes:
		// today's emptiness check runs on the raw posted "body" string (the
		// document's JSON text), never on the decoded document.
	})

	t.Run("A6_image_no_alt", func(t *testing.T) { // FLIPPED BY: T5 Article Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		id := oraclePublishCreateDraft(t, app, cookies,
			`{"schema":1,"title":"A6 Seed","blocks":[{"id":"a6000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>seed</p>"}]}`)

		before := oraclePublishDumpArticle(t, app, id)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken},
			"title":      {"A6 Title"},
			"body":       {`{"schema":1,"title":"A6 Title","blocks":[{"id":"a6000000-0000-4000-8000-000000000002","type":"image","src":"https://example.org/x.jpg","alt":""}]}`},
		}, allCookies)
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
		}
		wantBody := "image block a6000000-0000-4000-8000-000000000002 has no alt text and is not marked decorative\n"
		if got := rr.Body.String(); got != wantBody {
			t.Errorf("body = %q, want %q", got, wantBody)
		}

		if got := oraclePublishDumpArticle(t, app, id); got != before {
			t.Errorf("A6: a refusal wrote something\n--- got ---\n%s--- before ---\n%s", got, before)
		}
	})

	t.Run("A7_save_landed_after_editor_loaded", func(t *testing.T) { // FLIPPED BY: T5 Article Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		firstDoc := `{"schema":1,"title":"A7 First","blocks":[{"id":"a7000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>First document</p>"}]}`
		id := oraclePublishCreateDraft(t, app, cookies, firstDoc)
		// The editor has now loaded rev 1 / firstDoc.

		app.Clock.Advance(time.Second)
		// A second client autosaves a different document at the rev the
		// editor also holds.
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies,
			`{"schema":1,"title":"A7 Second Client","blocks":[{"id":"a7000000-0000-4000-8000-000000000002","type":"rich_text","html":"<p>Second client body</p>"}]}`, 1)
		if status != http.StatusOK {
			t.Fatalf("second client autosave: status = %d, want 200\nbody: %s", status, body)
		}

		app.Clock.Advance(time.Second)
		// The editor publishes, posting the first document it loaded — it
		// never learned about the second client's save.
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken}, "title": {"A7 First"}, "body": {firstDoc},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		oracleCDAssertRows(t, "A7", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=published slug="a7-first" published_at=2025-01-01T00:00:02Z published_image_path="" last_published_at=2025-01-01T00:00:02Z`+"\n"+
			`CD entity=article/1 stage=published locale=en rev=3 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:02Z document={"blocks":[{"html":"\u003cp\u003eFirst document\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"A7 First"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=3 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:01Z last_saved_hash="7ae8834b6492dc81ccc570e2450a95cd30c584f8cc34f0f391fceca8daf101e4" updated_at=2025-01-01T00:00:02Z document={"blocks":[{"html":"\u003cp\u003eFirst document\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"A7 First"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:02Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:02Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n")
		// The first document is re-saved and published; the second
		// client's save is silently overwritten and never published.
	})
}

// oraclePublishLatestVersionID returns the most recently created
// petition_versions row's id.
func oraclePublishLatestVersionID(t *testing.T, app *testhelper.App) int64 {
	t.Helper()
	var id int64
	if err := app.DB.QueryRow(`SELECT id FROM petition_versions ORDER BY id DESC LIMIT 1`).Scan(&id); err != nil {
		t.Fatalf("latest version id: %v", err)
	}
	return id
}

// TestOraclePublishPetition pinned today's behaviour of
// POST /admin/petition/publish in #231. Rows P1-P6 below are spec #230's
// Petition Publish ticket (T7)'s flips of that oracle: one Publish
// operation, the rev pins what was validated, and the false conflict after
// publishing (#223) is gone.
func TestOraclePublishPetition(t *testing.T) {
	t.Run("P1_publish_changes", func(t *testing.T) { // FLIPPED BY: T7 Petition Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		origVersionID := oraclePublishLatestVersionID(t, app)

		doc := `{"schema":1,"title":"P1 Changed","blocks":[{"id":"p1000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>P1 changed body</p>"}]}`
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies, doc, 1)
		if status != http.StatusOK {
			t.Fatalf("autosave: status = %d, want 200\nbody: %s", status, body)
		}

		app.Clock.Advance(time.Second)
		rev := fixturePetitionRev(t, app, cookies)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/petition/publish", url.Values{
			"csrf_token": {csrfToken}, "rev": {strconv.Itoa(rev)},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		if loc := rr.Header().Get("Location"); loc != "/admin/petition" {
			t.Errorf("Location = %q, want /admin/petition (no code; a plain success)", loc)
		}

		newVersionID := oraclePublishLatestVersionID(t, app)
		if newVersionID != origVersionID+1 {
			t.Fatalf("newVersionID = %d, want %d", newVersionID, origVersionID+1)
		}
		oracleCDAssertRows(t, "P1", oracleCDDumpRows(t, app, "petition_version", newVersionID), ""+
			`CD entity=petition_version/2 stage=published locale=en rev=1 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003eP1 changed body\u003c/p\u003e","id":"p1000000-0000-4000-8000-000000000001","type":"rich_text"}],"schema":1,"title":"P1 Changed"}`+"\n"+
			`CD entity=petition_version/2 stage=working locale=en rev=1 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:01Z last_saved_hash="e32d1c27ff215202da45a8ff91698f6b235c49333e86af29d7311f8fe5ecf2c5" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003eP1 changed body\u003c/p\u003e","id":"p1000000-0000-4000-8000-000000000001","type":"rich_text"}],"schema":1,"title":"P1 Changed"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=petition_published target_id=2 detail=""`+"\n")
		// 303 to /admin/petition with no code; a new Version with both
		// copies at rev 1 — the minted Working Copy stamped with the actor,
		// the time and the digest of the stored bytes (#221), the minted
		// Published Copy unstamped; one petition_published entry.
	})

	t.Run("P2_publish_when_up_to_date", func(t *testing.T) { // FLIPPED BY: T7 Petition Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		origVersionID := oraclePublishLatestVersionID(t, app)

		doc := `{"schema":1,"title":"P2 Body","blocks":[{"id":"p2000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>P2 body</p>"}]}`
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies, doc, 1)
		if status != http.StatusOK {
			t.Fatalf("autosave: status = %d, want 200\nbody: %s", status, body)
		}

		app.Clock.Advance(time.Second)
		rev := fixturePetitionRev(t, app, cookies)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/petition/publish", url.Values{
			"csrf_token": {csrfToken}, "rev": {strconv.Itoa(rev)},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("first publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		firstVersionID := oraclePublishLatestVersionID(t, app)
		if firstVersionID != origVersionID+1 {
			t.Fatalf("firstVersionID = %d, want %d", firstVersionID, origVersionID+1)
		}

		app.Clock.Advance(time.Second)
		// Publish again with nothing changed since: the minted Version's
		// Working and Published Copies are still identical.
		rev = fixturePetitionRev(t, app, cookies)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr = postForm(app, "/admin/petition/publish", url.Values{
			"csrf_token": {csrfToken}, "rev": {strconv.Itoa(rev)},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("up-to-date publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		if loc := rr.Header().Get("Location"); loc != "/admin/petition" {
			t.Errorf("Location = %q, want /admin/petition (nothing to publish is not an error)", loc)
		}

		secondVersionID := oraclePublishLatestVersionID(t, app)
		if secondVersionID != firstVersionID {
			t.Fatalf("secondVersionID = %d, want %d (no duplicate Version minted)", secondVersionID, firstVersionID)
		}
		var auditCount int
		if err := app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_published'`).Scan(&auditCount); err != nil {
			t.Fatal(err)
		}
		if auditCount != 1 {
			t.Errorf("petition_published audit entries = %d, want 1 (the up-to-date publish wrote nothing)", auditCount)
		}
	})

	t.Run("P3_autosave_with_pages_rev_succeeds", func(t *testing.T) { // FLIPPED BY: T7 Petition Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		doc := `{"schema":1,"title":"P3 Body","blocks":[{"id":"p3000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>P3 body</p>"}]}`
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies, doc, 1)
		if status != http.StatusOK {
			t.Fatalf("autosave: status = %d, want 200\nbody: %s", status, body)
		}

		app.Clock.Advance(time.Second)
		rev := fixturePetitionRev(t, app, cookies)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/petition/publish", url.Values{
			"csrf_token": {csrfToken}, "rev": {strconv.Itoa(rev)},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		// Follow the redirect: the editor page now carries the new
		// Version's rev (1), not a stale rev — #223's false conflict is
		// gone.
		app.Clock.Advance(time.Second)
		pageRev := fixturePetitionRev(t, app, cookies)
		if pageRev != 1 {
			t.Fatalf("page rev after publish = %d, want 1", pageRev)
		}

		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		status, body = oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies,
			`{"schema":1,"title":"P3 Next","blocks":[{"id":"p3000000-0000-4000-8000-000000000002","type":"rich_text","html":"<p>P3 next</p>"}]}`, pageRev)
		if status != http.StatusOK {
			t.Fatalf("autosave at the page's rev: status = %d, want 200\nbody: %s", status, body)
		}
	})

	t.Run("P4_image_no_alt_refused", func(t *testing.T) { // FLIPPED BY: T7 Petition Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		origVersionID := oraclePublishLatestVersionID(t, app)

		doc := `{"schema":1,"title":"P4 Body","blocks":[{"id":"p4000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>P4 has visible text</p>"},{"id":"p4000000-0000-4000-8000-000000000002","type":"image","src":"https://example.org/x.jpg","alt":""}]}`
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies, doc, 1)
		if status != http.StatusOK {
			t.Fatalf("autosave: status = %d, want 200\nbody: %s", status, body)
		}

		app.Clock.Advance(time.Second)
		rev := fixturePetitionRev(t, app, cookies)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/petition/publish", url.Values{
			"csrf_token": {csrfToken}, "rev": {strconv.Itoa(rev)},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		if loc := rr.Header().Get("Location"); loc != "/admin/petition?publish=image_alt" {
			t.Errorf("Location = %q, want /admin/petition?publish=image_alt", loc)
		}

		newVersionID := oraclePublishLatestVersionID(t, app)
		if newVersionID != origVersionID {
			t.Fatalf("newVersionID = %d, want %d (a refusal mints nothing)", newVersionID, origVersionID)
		}
		var auditCount int
		if err := app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_published'`).Scan(&auditCount); err != nil {
			t.Fatal(err)
		}
		if auditCount != 0 {
			t.Errorf("petition_published audit entries = %d, want 0", auditCount)
		}
	})

	t.Run("P5_no_visible_text_refused", func(t *testing.T) { // FLIPPED BY: T7 Petition Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		origVersionID := oraclePublishLatestVersionID(t, app)

		doc := `{"schema":1,"title":"P5 Body","blocks":[{"id":"p5000000-0000-4000-8000-000000000001","type":"rich_text","html":""}]}`
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies, doc, 1)
		if status != http.StatusOK {
			t.Fatalf("autosave: status = %d, want 200\nbody: %s", status, body)
		}

		app.Clock.Advance(time.Second)
		rev := fixturePetitionRev(t, app, cookies)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/petition/publish", url.Values{
			"csrf_token": {csrfToken}, "rev": {strconv.Itoa(rev)},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		if loc := rr.Header().Get("Location"); loc != "/admin/petition?publish=no_visible_text" {
			t.Errorf("Location = %q, want /admin/petition?publish=no_visible_text", loc)
		}

		newVersionID := oraclePublishLatestVersionID(t, app)
		if newVersionID != origVersionID {
			t.Fatalf("newVersionID = %d, want %d (a refusal mints nothing)", newVersionID, origVersionID)
		}
		var auditCount int
		if err := app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_published'`).Scan(&auditCount); err != nil {
			t.Fatal(err)
		}
		if auditCount != 0 {
			t.Errorf("petition_published audit entries = %d, want 0", auditCount)
		}
	})

	t.Run("P6_save_landed_after_editor_loaded", func(t *testing.T) { // FLIPPED BY: T7 Petition Publish
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		origVersionID := oraclePublishLatestVersionID(t, app)

		firstDoc := `{"schema":1,"title":"P6 First","blocks":[{"id":"p6000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>P6 first document</p>"}]}`
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies, firstDoc, 1)
		if status != http.StatusOK {
			t.Fatalf("first autosave: status = %d, want 200\nbody: %s", status, body)
		}
		var firstResp struct {
			Rev int `json:"rev"`
		}
		if err := json.Unmarshal([]byte(body), &firstResp); err != nil {
			t.Fatalf("decode first autosave response: %v", err)
		}
		// The editor loaded (or last saved at) firstResp.Rev; it holds this
		// rev in its Publish form until the Admin clicks Publish.

		app.Clock.Advance(time.Second)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		status, body = oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies,
			`{"schema":1,"title":"P6 Second Client","blocks":[{"id":"p6000000-0000-4000-8000-000000000002","type":"rich_text","html":"<p>P6 second client body</p>"}]}`, firstResp.Rev)
		if status != http.StatusOK {
			t.Fatalf("second client autosave: status = %d, want 200\nbody: %s", status, body)
		}

		app.Clock.Advance(time.Second)
		// The editor publishes, posting the rev it loaded before the
		// second client's save landed.
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/petition/publish", url.Values{
			"csrf_token": {csrfToken}, "rev": {strconv.Itoa(firstResp.Rev)},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		if loc := rr.Header().Get("Location"); loc != "/admin/petition?publish=conflict" {
			t.Errorf("Location = %q, want /admin/petition?publish=conflict", loc)
		}

		newVersionID := oraclePublishLatestVersionID(t, app)
		if newVersionID != origVersionID {
			t.Fatalf("newVersionID = %d, want %d (a conflict mints nothing)", newVersionID, origVersionID)
		}
		oracleCDAssertRows(t, "P6", oracleCDDumpRows(t, app, "petition_version", origVersionID), ""+
			`CD entity=petition_version/1 stage=published locale=en rev=1 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:00Z document={"blocks":[{"html":"\u003cp\u003eWe the undersigned call upon our leaders to act.\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1}`+"\n"+
			`CD entity=petition_version/1 stage=working locale=en rev=3 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:01Z last_saved_hash="00e698894a969a713f01901eb9b542364fbefc12b133ee106d48143ad46a3025" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003eP6 second client body\u003c/p\u003e","id":"p6000000-0000-4000-8000-000000000002","type":"rich_text"}],"schema":1,"title":"P6 Second Client"}`+"\n")
		// Nothing is minted; the second client's save stays in the Working
		// Copy — it is never published.
	})
}

// TestOraclePublishDiscard pins today's behaviour of
// POST /admin/articles/{id}/discard, before spec #230's Discard + hero
// ticket (T6) fixes the rev arithmetic (#219) and the stamps (#221). Every
// expected value below is a literal observed by running the current code.
// Rows D1-D2 are issue #231's.
//
// Both rows share the same setup: publish an Article (Working Copy lands at
// rev 2, Published Copy inserted at rev 2 too — promote's insert branch
// copies the Working Copy's own rev), then autosave once more (rev 3). The
// Working Copy's rev before Discard (3) and Discard's computed rev
// (published rev 2 + 1 = 3) coincide here: that is #219's bug, not a
// contrivance of this test — it holds for any first publish followed by
// exactly one autosave.
func TestOraclePublishDiscard(t *testing.T) {
	t.Run("D2_stamps_after_discard_describe_discarded_save", func(t *testing.T) { // FLIPPED BY: T6 Discard + hero
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		id := oraclePublishCreateDraft(t, app, cookies,
			`{"schema":1,"title":"D2 Seed","blocks":[{"id":"d2000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>seed</p>"}]}`)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken},
			"title":      {"D2 Published"},
			"body":       {`{"schema":1,"title":"D2 Published","blocks":[{"id":"d2000000-0000-4000-8000-000000000002","type":"rich_text","html":"<p>Published body</p>"}]}`},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		app.Clock.Advance(time.Second)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies,
			`{"schema":1,"title":"D2 Autosaved","blocks":[{"id":"d2000000-0000-4000-8000-000000000003","type":"rich_text","html":"<p>Autosaved over the publish</p>"}]}`, 2)
		if status != http.StatusOK {
			t.Fatalf("autosave: status = %d, want 200\nbody: %s", status, body)
		}

		app.Clock.Advance(time.Second)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr = postForm(app, "/admin/articles/"+itoa(id)+"/discard", url.Values{"csrf_token": {csrfToken}}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("discard: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		oracleCDAssertRows(t, "D2", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=published slug="d2-published" published_at=2025-01-01T00:00:01Z published_image_path="" last_published_at=2025-01-01T00:00:01Z`+"\n"+
			`CD entity=article/1 stage=published locale=en rev=2 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003ePublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"D2 Published"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=3 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:02Z last_saved_hash="331930aff3fe6589764d6366bd90c87535148ce57ef82b7540dee47b6dfb8564" updated_at=2025-01-01T00:00:03Z document={"blocks":[{"html":"\u003cp\u003ePublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"D2 Published"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n"+
			`AUDIT id=4 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_changes_discarded target_id=1 detail=""`+"\n")
		// The Working Copy's document is now the Published Copy's (the
		// publish-form's content), but its last_saved_by/at/hash still name
		// the autosave from the step before Discard (#221): reset's stamp
		// columns are untouched, not cleared and not set to the discard
		// itself.
	})

	t.Run("D1_stale_autosave_writes_discarded_content_back", func(t *testing.T) { // FLIPPED BY: T6 Discard + hero
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		id := oraclePublishCreateDraft(t, app, cookies,
			`{"schema":1,"title":"D1 Seed","blocks":[{"id":"d1000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>seed</p>"}]}`)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken},
			"title":      {"D1 Published"},
			"body":       {`{"schema":1,"title":"D1 Published","blocks":[{"id":"d1000000-0000-4000-8000-000000000002","type":"rich_text","html":"<p>Published body</p>"}]}`},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		// Working Copy rev is now 2 (N). One autosave takes it to N+1 (3) —
		// this is the content a second, still-open tab believes is current.
		discardedDoc := `{"schema":1,"title":"D1 Autosaved","blocks":[{"id":"d1000000-0000-4000-8000-000000000003","type":"rich_text","html":"<p>Content that will be discarded</p>"}]}`
		app.Clock.Advance(time.Second)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies, discardedDoc, 2)
		if status != http.StatusOK {
			t.Fatalf("autosave: status = %d, want 200\nbody: %s", status, body)
		}

		app.Clock.Advance(time.Second)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr = postForm(app, "/admin/articles/"+itoa(id)+"/discard", url.Values{"csrf_token": {csrfToken}}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("discard: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		// Discard computes the new Working Copy rev as the Published Copy's
		// rev (2) + 1 = 3 — the same number the second tab already holds as
		// "current" from its own autosave above. PRESERVED: see #219.

		app.Clock.Advance(time.Second)
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		status, body = oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies, discardedDoc, 3)
		if status != http.StatusOK {
			t.Fatalf("stale autosave at Discard's rev: status = %d, want 200 (accepted, not a conflict)\nbody: %s", status, body)
		}

		oracleCDAssertRows(t, "D1", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=published slug="d1-published" published_at=2025-01-01T00:00:01Z published_image_path="" last_published_at=2025-01-01T00:00:01Z`+"\n"+
			`CD entity=article/1 stage=published locale=en rev=2 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003ePublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"D1 Published"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=4 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:04Z last_saved_hash="eab524a5f126eef4530402369933383dc2267412c4201db63d815b912b86c4e5" updated_at=2025-01-01T00:00:04Z document={"blocks":[{"html":"\u003cp\u003eContent that will be discarded\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"D1 Autosaved"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n"+
			`AUDIT id=4 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_changes_discarded target_id=1 detail=""`+"\n")
		// The autosave at rev 3 — the rev Discard computed — is accepted as
		// an ordinary save, not refused as a conflict. Its content is the
		// very document Discard had just thrown away, so it is written
		// straight back: the Discard does not stick.
	})
}

// oraclePublishHeroSeedDoc returns a Working Copy document JSON with three
// Blocks (a Heading, a Rich Text Block and an Image Block) at fixed ids, so
// the resulting document — and its saved hash — are deterministic. Compare
// heroWorkingCopyDoc in oracle_hero_image_test.go, whose ids come from
// uuid.New() and so cannot be pinned byte-for-byte.
func oraclePublishHeroSeedDoc(prefix, title string) (docJSON string, blockIDs map[string]bool) {
	headingID := prefix + "-0000-4000-8000-000000000001"
	richTextID := prefix + "-0000-4000-8000-000000000002"
	imageID := prefix + "-0000-4000-8000-000000000003"
	docJSON = fmt.Sprintf(
		`{"schema":1,"title":%q,"blocks":[`+
			`{"id":%q,"type":"heading","text":"A Heading","level":2},`+
			`{"id":%q,"type":"rich_text","html":"<p>Rich text</p>"},`+
			`{"id":%q,"type":"image","src":"https://example.org/x.jpg","alt":"alt text"}`+
			`]}`,
		title, headingID, richTextID, imageID,
	)
	return docJSON, map[string]bool{headingID: true, richTextID: true, imageID: true}
}

// oraclePublishCurrentBodyField reads an article's Working Copy and renders
// it exactly as the edit page's hidden "body" field does today
// (store.Article.Body / blocks.RenderHTML) — see renderedBodyField in
// oracle_hero_image_test.go.
func oraclePublishCurrentBodyField(t *testing.T, app *testhelper.App, id int64) string {
	t.Helper()
	var docJSON string
	if err := app.DB.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'article' AND entity_id = ? AND stage = 'working' AND locale = 'en'`, id).Scan(&docJSON); err != nil {
		t.Fatalf("read working copy: %v", err)
	}
	return renderedBodyField(docJSON)
}

// TestOraclePublishHero pins today's behaviour of
// POST /admin/articles/{id}/image, before spec #230's Discard + hero ticket
// (T6) makes a hero image upload change only the hero image. Every expected
// value below is a literal observed by running the current code. Rows
// H1-H3 are issue #231's; see also #214/#215's TestOracleHeroImage, which
// this does not duplicate beyond what T6's rows need.
func TestOraclePublishHero(t *testing.T) {
	t.Run("H1_success_rewrites_working_copy", func(t *testing.T) { // FLIPPED BY: T6 Discard + hero
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		docJSON, originalIDs := oraclePublishHeroSeedDoc("11000000", "H1 Hero")
		id := oraclePublishCreateDraft(t, app, cookies, docJSON)
		body := oraclePublishCurrentBodyField(t, app, id)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		imgContent := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x21}
		t.Cleanup(func() { os.Remove(filepath.Join("uploads", sha256Hex(imgContent)+".jpg")) })
		reqBody, contentType, _ := multipartFileUpload("image", "f.jpg", imgContent, url.Values{
			"csrf_token": {csrfToken}, "title": {"H1 Hero"}, "body": {body},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/articles/"+itoa(id)+"/image", reqBody)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		wantLocation := "/admin/articles/" + itoa(id) + "/edit"
		if got := rr.Header().Get("Location"); got != wantLocation {
			t.Errorf("Location = %q, want %q", got, wantLocation)
		}

		var imagePath string
		if err := app.DB.QueryRow(`SELECT COALESCE(image_path,'') FROM articles WHERE id = ?`, id).Scan(&imagePath); err != nil {
			t.Fatal(err)
		}
		wantPath := "/uploads/" + sha256Hex(imgContent) + ".jpg"
		if imagePath != wantPath {
			t.Errorf("image_path = %q, want %q", imagePath, wantPath)
		}

		gotBlocks := workingCopyBlocks(t, app, id)
		if len(gotBlocks) != 1 || gotBlocks[0].Type != blocks.BlockTypeRichText {
			t.Fatalf("working copy blocks = %+v, want one rich_text block", gotBlocks)
		}
		if originalIDs[gotBlocks[0].ID] {
			t.Errorf("working copy block id = %q, want a new id", gotBlocks[0].ID)
		}

		oracleCDAssertRows(t, "H1", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=draft slug="" published_at=NULL published_image_path="" last_published_at=NULL`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=2 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:00Z last_saved_hash="93ca6dd87351fb6cc26f6649cc63c22e3f89540d9b5721410c7f6f74e632ed41" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003eA Heading\u003c/p\u003e\u003cp\u003eRich text\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"H1 Hero"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n")
		// The three-block Working Copy collapses to one Rich Text Block
		// with a fresh id, and an article_saved entry is written —
		// SUPERSEDED-BY-C3: T6 removes this re-save.
	})

	t.Run("H2_refused_upload_rewrites_anyway", func(t *testing.T) { // FLIPPED BY: T6 Discard + hero
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		docJSON, originalIDs := oraclePublishHeroSeedDoc("22000000", "H2 Hero")
		id := oraclePublishCreateDraft(t, app, cookies, docJSON)
		body := oraclePublishCurrentBodyField(t, app, id)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		svgContent := []byte(`<?xml version="1.0"?><svg></svg>`)
		reqBody, contentType, _ := multipartFileUpload("image", "f.svg", svgContent, url.Values{
			"csrf_token": {csrfToken}, "title": {"H2 Hero"}, "body": {body},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/articles/"+itoa(id)+"/image", reqBody)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
		}
		if got := rr.Body.String(); got != "unsupported file type\n" {
			t.Errorf("body = %q, want %q", got, "unsupported file type\n")
		}

		var imagePath string
		if err := app.DB.QueryRow(`SELECT COALESCE(image_path,'') FROM articles WHERE id = ?`, id).Scan(&imagePath); err != nil {
			t.Fatal(err)
		}
		if imagePath != "" {
			t.Errorf("image_path = %q, want empty (the upload was refused)", imagePath)
		}

		gotBlocks := workingCopyBlocks(t, app, id)
		if len(gotBlocks) != 1 || gotBlocks[0].Type != blocks.BlockTypeRichText {
			t.Fatalf("working copy blocks = %+v, want one rich_text block", gotBlocks)
		}
		if originalIDs[gotBlocks[0].ID] {
			t.Errorf("working copy block id = %q, want a new id", gotBlocks[0].ID)
		}

		oracleCDAssertRows(t, "H2", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=draft slug="" published_at=NULL published_image_path="" last_published_at=NULL`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=2 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:00Z last_saved_hash="a34230376c737750b371b4a6ec68c12173826c6146d540b76fd6a67092a1cf28" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003eA Heading\u003c/p\u003e\u003cp\u003eRich text\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"H2 Hero"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n")
		// Even a refused upload rewrites the Working Copy to the one
		// Rich Text Block and writes article_saved — SUPERSEDED-BY-C3:
		// T6 removes this re-save.
	})

	t.Run("H3_no_visible_text_refused", func(t *testing.T) { // FLIPPED BY: T6 Discard + hero
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		id := oraclePublishCreateDraft(t, app, cookies,
			`{"schema":1,"title":"H3 Hero","blocks":[{"id":"h3000000-0000-4000-8000-000000000001","type":"rich_text","html":""}]}`)
		before := oraclePublishDumpArticle(t, app, id)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		imgContent := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x22}
		reqBody, contentType, _ := multipartFileUpload("image", "f.jpg", imgContent, url.Values{
			"csrf_token": {csrfToken}, "title": {"H3 Hero"}, "body": {""},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/articles/"+itoa(id)+"/image", reqBody)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
		}
		if got := rr.Body.String(); got != "body must have visible text\n" {
			t.Errorf("body = %q, want %q", got, "body must have visible text\n")
		}

		if got := oraclePublishDumpArticle(t, app, id); got != before {
			t.Errorf("H3: a refusal wrote something\n--- got ---\n%s--- before ---\n%s", got, before)
		}
	})
}

// TestOraclePublishForm pins today's behaviour of the form create and form
// save routes (POST /admin/articles and POST /admin/articles/{id}), before
// spec #230's new-Article page ticket (T8) deletes them along with the
// "Save draft" button. Every expected value below is a literal observed by
// running the current code. Rows F1-F2 are issue #231's.
func TestOraclePublishForm(t *testing.T) {
	t.Run("F1_form_create", func(t *testing.T) { // FLIPPED BY: T8 new-Article page
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles", url.Values{
			"csrf_token": {csrfToken}, "title": {"F1 Form Created"}, "body": {"<p>Form created</p>"},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		var id int64
		if err := app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'F1 Form Created'`).Scan(&id); err != nil || id == 0 {
			t.Fatalf("article not created: %v", err)
		}
		wantLocation := "/admin/articles/" + itoa(id) + "/edit"
		if got := rr.Header().Get("Location"); got != wantLocation {
			t.Errorf("Location = %q, want %q", got, wantLocation)
		}

		oracleCDAssertRows(t, "F1", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=draft slug="" published_at=NULL published_image_path="" last_published_at=NULL`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=1 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:00Z document={"blocks":[{"html":"\u003cp\u003eForm created\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"F1 Form Created"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:00Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n")
	})

	t.Run("F2_form_save", func(t *testing.T) { // FLIPPED BY: T8 new-Article page
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		id := oraclePublishCreateDraft(t, app, cookies,
			`{"schema":1,"title":"F2 Seed","blocks":[{"id":"f2000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>seed</p>"}]}`)

		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles/"+itoa(id), url.Values{
			"csrf_token": {csrfToken}, "title": {"F2 Form Saved"}, "body": {"<p>Form saved</p>"},
		}, allCookies)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
		}

		oracleCDAssertRows(t, "F2", oraclePublishDumpArticle(t, app, id), ""+
			`ARTICLE id=1 status=draft slug="" published_at=NULL published_image_path="" last_published_at=NULL`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=2 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:00Z last_saved_hash="6957b8d25adf046bd9e57a9fd5a3a16482f826ba19dd146925e01b84a6341526" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003eForm saved\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"F2 Form Saved"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n")
		// The rev is bumped (EditArticle's upsertWorking, nil stamp); the
		// stamps from the original autosave-create are untouched;
		// article_saved is written.
	})
}
