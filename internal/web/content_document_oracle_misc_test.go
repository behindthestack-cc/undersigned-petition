package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"petition/internal/testhelper"
)

// TestOracleContentDocumentAutosaveNoWorkingCopy pins today's behaviour of
// autosaving an Article whose Working Copy row was removed directly: a 500
// whose body is the handler error text verbatim (adminJSON's http.Error
// wrapper). See issue #225/#224.
func TestOracleContentDocumentAutosaveNoWorkingCopy(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	id := oracleCDPublishedArticle(t, app, cookies, "No Working Copy Article")

	if _, err := app.DB.Exec(`DELETE FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage='working' AND locale='en'`, id); err != nil {
		t.Fatal(err)
	}

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	payload := autosavePayload{Document: json.RawMessage(`{"schema":1,"title":"x","blocks":[]}`), Rev: 1}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/admin/articles/"+itoa(id)+"/autosave", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500\nbody: %s", rr.Code, rr.Body.String())
	}
	wantBody := "article " + itoa(id) + " has no working copy\n"
	if rr.Body.String() != wantBody {
		t.Errorf("body = %q, want %q", rr.Body.String(), wantBody)
	}
}

// oracleCDDuplicateBlockIDDoc is a Content Document JSON string with two
// Blocks sharing the same id — genuinely undecodable: blocks.Document's
// custom UnmarshalJSON rejects duplicate Block ids at json.Unmarshal time.
const oracleCDDuplicateBlockIDDoc = `{"schema":1,"title":"Broken","blocks":[` +
	`{"id":"00000000-0000-0000-0000-000000000001","type":"rich_text","html":"<p>One</p>"},` +
	`{"id":"00000000-0000-0000-0000-000000000001","type":"rich_text","html":"<p>Two</p>"}` +
	`]}`

// TestOracleContentDocumentDecodeFailure pins today's per-reader decode-error
// policy against a Content Document with a duplicate Block id, written
// directly with SQL: the admin reads and signature detail swallow the error
// (empty title/body), while the public reads propagate it as a 500. See
// issue #225/#224.
func TestOracleContentDocumentDecodeFailure(t *testing.T) {
	t.Run("admin_article_list", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		id := oracleCDPublishedArticle(t, app, cookies, "Decode Failure List Article")
		if _, err := app.DB.Exec(`UPDATE content_documents SET document=? WHERE entity_type='article' AND entity_id=? AND stage='working' AND locale='en'`, oracleCDDuplicateBlockIDDoc, id); err != nil {
			t.Fatal(err)
		}

		rr := adminGetPage(t, app, "/admin/articles", cookies)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
		}
		if strings.Contains(rr.Body.String(), "Decode Failure List Article") {
			t.Error("undecodable Article should show an empty title, not the stale articles.title column value")
		}
	})

	t.Run("admin_article_edit", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		id := oracleCDPublishedArticle(t, app, cookies, "Decode Failure Edit Article")
		if _, err := app.DB.Exec(`UPDATE content_documents SET document=? WHERE entity_type='article' AND entity_id=? AND stage='working' AND locale='en'`, oracleCDDuplicateBlockIDDoc, id); err != nil {
			t.Fatal(err)
		}

		rr := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
		}
		if strings.Contains(rr.Body.String(), "<p>One</p>") || strings.Contains(rr.Body.String(), "<p>Two</p>") {
			t.Error("undecodable Article's edit page should show an empty body, not the raw block HTML")
		}
	})

	t.Run("signature_detail", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		signPending(t, app, "Decode Failure Signer", "decode-failure-signer@example.com")

		var versionID int64
		if err := app.DB.QueryRow(`SELECT MAX(id) FROM petition_versions`).Scan(&versionID); err != nil {
			t.Fatal(err)
		}
		if _, err := app.DB.Exec(`UPDATE content_documents SET document=? WHERE entity_type='petition_version' AND entity_id=? AND stage='published' AND locale='en'`, oracleCDDuplicateBlockIDDoc, versionID); err != nil {
			t.Fatal(err)
		}

		var sigID int64
		if err := app.DB.QueryRow(`SELECT id FROM signatures WHERE email='decode-failure-signer@example.com'`).Scan(&sigID); err != nil {
			t.Fatal(err)
		}

		rr := adminGetPage(t, app, "/admin/signatures/"+itoa(sigID), cookies)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
		}
		if strings.Contains(rr.Body.String(), "<p>One</p>") || strings.Contains(rr.Body.String(), "<p>Two</p>") {
			t.Error("undecodable Version's signature detail should show an empty body, not the raw block HTML")
		}
	})

	t.Run("public_article", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		id := oracleCDPublishedArticle(t, app, cookies, "Decode Failure Public Article")
		var slug string
		if err := app.DB.QueryRow(`SELECT slug FROM articles WHERE id=?`, id).Scan(&slug); err != nil {
			t.Fatal(err)
		}
		if _, err := app.DB.Exec(`UPDATE content_documents SET document=? WHERE entity_type='article' AND entity_id=? AND stage='published' AND locale='en'`, oracleCDDuplicateBlockIDDoc, id); err != nil {
			t.Fatal(err)
		}

		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/en/news/"+slug, nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500\nbody: %s", rr.Code, rr.Body.String())
		}
		if rr.Body.String() != "internal server error\n" {
			t.Errorf("body = %q, want %q", rr.Body.String(), "internal server error\n")
		}
	})

	t.Run("public_petition", func(t *testing.T) {
		app := testhelper.NewApp(t)
		var versionID int64
		if err := app.DB.QueryRow(`SELECT id FROM petition_versions ORDER BY id DESC LIMIT 1`).Scan(&versionID); err != nil {
			t.Fatal(err)
		}
		if _, err := app.DB.Exec(`UPDATE content_documents SET document=? WHERE entity_type='petition_version' AND entity_id=? AND stage='published' AND locale='en'`, oracleCDDuplicateBlockIDDoc, versionID); err != nil {
			t.Fatal(err)
		}

		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/en/", nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500\nbody: %s", rr.Code, rr.Body.String())
		}
		if rr.Body.String() != "internal server error\n" {
			t.Errorf("body = %q, want %q", rr.Body.String(), "internal server error\n")
		}
	})
}

// TestOracleContentDocumentNoWinner pins today's behaviour when resolution
// finds no winning Locale at all: a deleted Published Copy for a published
// Article (404 on its own page, a blank entry in the News list), and every
// Published Copy of the latest Petition Version deleted (500 on the public
// page). See issue #225/#224.
func TestOracleContentDocumentNoWinner(t *testing.T) {
	t.Run("article_page", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		id := oracleCDPublishedArticle(t, app, cookies, "No Winner Article")
		var slug string
		if err := app.DB.QueryRow(`SELECT slug FROM articles WHERE id=?`, id).Scan(&slug); err != nil {
			t.Fatal(err)
		}
		if _, err := app.DB.Exec(`DELETE FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage='published'`, id); err != nil {
			t.Fatal(err)
		}

		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/en/news/"+slug, nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404\nbody: %s", rr.Code, rr.Body.String())
		}
		if rr.Body.String() != "not found\n" {
			t.Errorf("body = %q, want %q", rr.Body.String(), "not found\n")
		}
	})

	t.Run("news_list", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		id := oracleCDPublishedArticle(t, app, cookies, "No Winner Listed Article")
		var slug string
		if err := app.DB.QueryRow(`SELECT slug FROM articles WHERE id=?`, id).Scan(&slug); err != nil {
			t.Fatal(err)
		}
		if _, err := app.DB.Exec(`DELETE FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage='published'`, id); err != nil {
			t.Fatal(err)
		}
		app.Clock.Advance(time.Second)
		oracleCDPublishedArticle(t, app, cookies, "Normal Published Article")

		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/en/news", nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
		}
		if !strings.Contains(rr.Body.String(), "Normal Published Article") {
			t.Error("news list should still show the normal published Article")
		}
		wantBlankEntry := `href="/en/news/` + slug + `" x-target.push="main-content site-nav" class="text-stone-900 underline underline-offset-[2px] hover:text-stone-600"></a>`
		if !strings.Contains(rr.Body.String(), wantBlankEntry) {
			t.Errorf("news list should list the no-winner Article as a blank (empty-title) entry\ngot: %s", rr.Body.String())
		}
		var total int
		if err := app.DB.QueryRow(`SELECT COUNT(*) FROM articles WHERE status='published'`).Scan(&total); err != nil {
			t.Fatal(err)
		}
		if total != 2 {
			t.Fatalf("published article count = %d, want 2", total)
		}
	})

	t.Run("petition", func(t *testing.T) {
		app := testhelper.NewApp(t)
		var versionID int64
		if err := app.DB.QueryRow(`SELECT id FROM petition_versions ORDER BY id DESC LIMIT 1`).Scan(&versionID); err != nil {
			t.Fatal(err)
		}
		if _, err := app.DB.Exec(`DELETE FROM content_documents WHERE entity_type='petition_version' AND entity_id=? AND stage='published'`, versionID); err != nil {
			t.Fatal(err)
		}

		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/en/", nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500\nbody: %s", rr.Code, rr.Body.String())
		}
		if rr.Body.String() != "internal server error\n" {
			t.Errorf("body = %q, want %q", rr.Body.String(), "internal server error\n")
		}
	})
}

// TestOracleContentDocumentSignatureDetail pins that signature detail always
// shows the body of the Petition Version the Supporter actually signed —
// even after a later Publish mints a new Version with different text. See
// issue #225/#224.
func TestOracleContentDocumentSignatureDetail(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	var origVersionID int64
	if err := app.DB.QueryRow(`SELECT MAX(id) FROM petition_versions`).Scan(&origVersionID); err != nil {
		t.Fatal(err)
	}
	signPending(t, app, "Old Version Signer", "old-version-signer@example.com")
	var sigID int64
	if err := app.DB.QueryRow(`SELECT id FROM signatures WHERE email='old-version-signer@example.com'`).Scan(&sigID); err != nil {
		t.Fatal(err)
	}

	app.Clock.Advance(time.Second)
	_ = oracleCDPublishedPetitionVersion(t, app, cookies, "Brand new petition text after signing")

	var newVersionID int64
	if err := app.DB.QueryRow(`SELECT id FROM petition_versions ORDER BY id DESC LIMIT 1`).Scan(&newVersionID); err != nil {
		t.Fatal(err)
	}
	if newVersionID == origVersionID {
		t.Fatal("publish should have minted a new version")
	}

	var sigVersionID int64
	if err := app.DB.QueryRow(`SELECT petition_version_id FROM signatures WHERE id=?`, sigID).Scan(&sigVersionID); err != nil {
		t.Fatal(err)
	}
	if sigVersionID != origVersionID {
		t.Fatalf("signature's version_id = %d, want original version %d", sigVersionID, origVersionID)
	}

	rr := adminGetPage(t, app, "/admin/signatures/"+itoa(sigID), cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, testhelper.InitialPetitionBody) {
		t.Errorf("signature detail should show the signed (original) Version's body\ngot: %s", body)
	}
	if strings.Contains(body, "Brand new petition text after signing") {
		t.Error("signature detail should NOT show the new Version's body")
	}
	if !strings.Contains(body, itoa(origVersionID)) {
		t.Errorf("signature detail should show the original version id %d\ngot: %s", origVersionID, body)
	}
}
