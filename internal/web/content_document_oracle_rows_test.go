package web_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"testing"
	"time"

	"petition/internal/testhelper"
)

// oracleCDUUIDRe matches a v4 UUID: the one other per-request random value
// found while building these oracles, besides the CSRF token pinned in
// TestOracleContentDocumentPublicPages. blocks.NewBlockID (used by every
// form-path document, i.e. every step below except the explicit JSON
// autosaves, which carry a Block id this test fixes itself) calls
// uuid.New(), so a form-created Block's id is unpredictable. It is
// normalized to a fixed placeholder before a dump is pinned.
var oracleCDUUIDRe = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func oracleCDNormalizeDoc(doc string) string {
	return oracleCDUUIDRe.ReplaceAllString(doc, "BLOCK-ID")
}

// oracleCDDumpRows dumps every column of every content_documents row for
// (entityType, entityID), ordered by stage then Locale, followed by every
// audit_log row whose target_id is entityID, ordered by id. One line per
// row. See issue #225/#224.
func oracleCDDumpRows(t *testing.T, app *testhelper.App, entityType string, entityID int64) string {
	t.Helper()
	var buf bytes.Buffer

	rows, err := app.DB.Query(`
		SELECT entity_type, entity_id, stage, locale, document, rev, last_saved_by, last_saved_at, last_saved_hash, updated_at
		FROM content_documents WHERE entity_type = ? AND entity_id = ? ORDER BY stage, locale`, entityType, entityID)
	if err != nil {
		t.Fatalf("dump content_documents: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var et, stage, locale, doc string
		var eid int64
		var rev int
		var lastBy, lastHash sql.NullString
		var lastAt sql.NullTime
		var updatedAt time.Time
		if err := rows.Scan(&et, &eid, &stage, &locale, &doc, &rev, &lastBy, &lastAt, &lastHash, &updatedAt); err != nil {
			t.Fatalf("scan content_documents row: %v", err)
		}
		lastAtStr := "NULL"
		if lastAt.Valid {
			lastAtStr = lastAt.Time.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(&buf, "CD entity=%s/%d stage=%s locale=%s rev=%d last_saved_by=%q last_saved_at=%s last_saved_hash=%q updated_at=%s document=%s\n",
			et, eid, stage, locale, rev, lastBy.String, lastAtStr, lastHash.String, updatedAt.UTC().Format(time.RFC3339), oracleCDNormalizeDoc(doc))
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate content_documents: %v", err)
	}

	auditRows, err := app.DB.Query(`SELECT id, timestamp, actor, action, target_id, detail FROM audit_log WHERE target_id = ? ORDER BY id`, entityID)
	if err != nil {
		t.Fatalf("dump audit_log: %v", err)
	}
	defer auditRows.Close()
	for auditRows.Next() {
		var id, targetID int64
		var ts time.Time
		var actor, action string
		var detail sql.NullString
		if err := auditRows.Scan(&id, &ts, &actor, &action, &targetID, &detail); err != nil {
			t.Fatalf("scan audit_log row: %v", err)
		}
		fmt.Fprintf(&buf, "AUDIT id=%d timestamp=%s actor=%s action=%s target_id=%d detail=%q\n",
			id, ts.UTC().Format(time.RFC3339), actor, action, targetID, detail.String)
	}
	if err := auditRows.Err(); err != nil {
		t.Fatalf("iterate audit_log: %v", err)
	}

	return buf.String()
}

func oracleCDAssertRows(t *testing.T, label, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: rows dump mismatch\n--- got ---\n%s--- want ---\n%s", label, got, want)
	}
}

func oracleCDAutosaveJSON(t *testing.T, app *testhelper.App, path, csrfToken string, cookies []*http.Cookie, doc string, rev int) (status int, body string) {
	t.Helper()
	payload := struct {
		Document json.RawMessage `json:"document"`
		Rev      int             `json:"rev"`
	}{Document: json.RawMessage(doc), Rev: rev}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	app.Handler.ServeHTTP(rr, req)
	return rr.Code, rr.Body.String()
}

// TestOracleContentDocumentRows pins, as literals observed by running
// unchanged code, every content_documents column and every audit_log row
// after each step of the Article and Petition staging sequences from issue
// #225/#224. The fake clock advances one second between steps so every
// timestamp column is distinguishable. Block ids coming from a form-path
// write are random (uuid.New()) and are normalized to "BLOCK-ID" before
// pinning, exactly as the CSRF token is normalized in
// TestOracleContentDocumentPublicPages.
func TestOracleContentDocumentRows(t *testing.T) {
	t.Run("article_sequence", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		// 1. Form create.
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, "/admin/articles", url.Values{
			"csrf_token": {csrfToken}, "title": {"Sequence Article"}, "body": {"<p>Form created</p>"},
		}, allCookies)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("form create: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		var id int64
		if err := app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Sequence Article'`).Scan(&id); err != nil || id == 0 {
			t.Fatalf("article not created: %v", err)
		}
		oracleCDAssertRows(t, "1_form_create", oracleCDDumpRows(t, app, "article", id), ""+
			`CD entity=article/1 stage=working locale=en rev=1 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:00Z document={"blocks":[{"html":"\u003cp\u003eForm created\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Sequence Article"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:00Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n")

		app.Clock.Advance(time.Second)
		// 2. Form save.
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		postForm(app, "/admin/articles/"+itoa(id), url.Values{
			"csrf_token": {csrfToken}, "title": {"Sequence Article Edited"}, "body": {"<p>Form saved</p>"},
		}, allCookies)
		oracleCDAssertRows(t, "2_form_save", oracleCDDumpRows(t, app, "article", id), ""+
			`CD entity=article/1 stage=working locale=en rev=2 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003eForm saved\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Sequence Article Edited"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:00Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n")

		app.Clock.Advance(time.Second)
		// 3. Autosave with the current rev.
		var curRev int
		if err := app.DB.QueryRow(`SELECT rev FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage='working' AND locale='en'`, id).Scan(&curRev); err != nil {
			t.Fatal(err)
		}
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies,
			`{"schema":1,"title":"Autosaved Title","blocks":[{"id":"00000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>Autosaved body</p>"}]}`, curRev)
		if status != http.StatusOK {
			t.Fatalf("autosave 1: status = %d, want 200\nbody: %s", status, body)
		}
		if body != `{"rev":3,"hash":"31842da1036791303143c081318b733e18c1af076b07169b9c69313a6015df31"}`+"\n" {
			t.Errorf("autosave 1 response = %q", body)
		}
		oracleCDAssertRows(t, "3_autosave", oracleCDDumpRows(t, app, "article", id), ""+
			`CD entity=article/1 stage=working locale=en rev=3 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:02Z last_saved_hash="31842da1036791303143c081318b733e18c1af076b07169b9c69313a6015df31" updated_at=2025-01-01T00:00:02Z document={"blocks":[{"html":"\u003cp\u003eAutosaved body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Autosaved Title"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:00Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n")
		// Autosave is deliberately not audited (ADR-0038): no new audit_log
		// row appears, even though the Working Copy changed.

		app.Clock.Advance(time.Second)
		// 4. First Publish — promote's insert branch. The publish form's
		// title/body are re-saved as the Working Copy (an ordinary
		// upsertWorking call) before promote runs, so the Published Copy
		// that is created is the publish form's content, not step 3's.
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr4 := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken}, "title": {"Sequence Article Published"}, "body": {"<p>Published body</p>"},
		}, allCookies)
		if rr4.Code != http.StatusSeeOther {
			t.Fatalf("first publish: status = %d, want 303\nbody: %s", rr4.Code, rr4.Body.String())
		}
		oracleCDAssertRows(t, "4_first_publish", oracleCDDumpRows(t, app, "article", id), ""+
			`CD entity=article/1 stage=published locale=en rev=4 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:03Z document={"blocks":[{"html":"\u003cp\u003ePublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Sequence Article Published"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=4 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:02Z last_saved_hash="31842da1036791303143c081318b733e18c1af076b07169b9c69313a6015df31" updated_at=2025-01-01T00:00:03Z document={"blocks":[{"html":"\u003cp\u003ePublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Sequence Article Published"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:00Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=4 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=5 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n")
		// Observed: the Working Copy's own last_saved_* stamp from step 3 is
		// untouched by publish's upsertWorking call, which never stamps —
		// the #221 defect this spec tracks separately.

		app.Clock.Advance(time.Second)
		// 5. Autosave.
		if err := app.DB.QueryRow(`SELECT rev FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage='working' AND locale='en'`, id).Scan(&curRev); err != nil {
			t.Fatal(err)
		}
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		status, body = oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies,
			`{"schema":1,"title":"Autosaved Title 2","blocks":[{"id":"00000000-0000-4000-8000-000000000002","type":"rich_text","html":"<p>Autosaved body 2</p>"}]}`, curRev)
		if status != http.StatusOK {
			t.Fatalf("autosave 2: status = %d, want 200\nbody: %s", status, body)
		}
		if body != `{"rev":5,"hash":"10c149b8fc43c67212f72e61f7449cbf33ea67259f3008d0711a4fc92db57164"}`+"\n" {
			t.Errorf("autosave 2 response = %q", body)
		}
		oracleCDAssertRows(t, "5_autosave", oracleCDDumpRows(t, app, "article", id), ""+
			`CD entity=article/1 stage=published locale=en rev=4 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:03Z document={"blocks":[{"html":"\u003cp\u003ePublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Sequence Article Published"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=5 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:04Z last_saved_hash="10c149b8fc43c67212f72e61f7449cbf33ea67259f3008d0711a4fc92db57164" updated_at=2025-01-01T00:00:04Z document={"blocks":[{"html":"\u003cp\u003eAutosaved body 2\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Autosaved Title 2"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:00Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=4 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=5 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n")

		app.Clock.Advance(time.Second)
		// 6. Re-publish — promote's update branch: published rev = working
		// rev (at publish time, after its own pre-promote upsertWorking) + 1.
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr6 := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
			"csrf_token": {csrfToken}, "title": {"Sequence Article Republished"}, "body": {"<p>Republished body</p>"},
		}, allCookies)
		if rr6.Code != http.StatusSeeOther {
			t.Fatalf("re-publish: status = %d, want 303\nbody: %s", rr6.Code, rr6.Body.String())
		}
		oracleCDAssertRows(t, "6_republish", oracleCDDumpRows(t, app, "article", id), ""+
			`CD entity=article/1 stage=published locale=en rev=7 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:05Z document={"blocks":[{"html":"\u003cp\u003eRepublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Sequence Article Republished"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=6 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:04Z last_saved_hash="10c149b8fc43c67212f72e61f7449cbf33ea67259f3008d0711a4fc92db57164" updated_at=2025-01-01T00:00:05Z document={"blocks":[{"html":"\u003cp\u003eRepublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Sequence Article Republished"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:00Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=4 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=5 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n"+
			`AUDIT id=6 timestamp=2025-01-01T00:00:05Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=7 timestamp=2025-01-01T00:00:05Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n")
		// Observed: published.rev (7) is now ahead of working.rev (6) —
		// promote's update branch is always +1 over the Working Copy's rev
		// at that instant, with no attempt to track the Published Copy's
		// own prior rev.

		app.Clock.Advance(time.Second)
		// 7. Autosave.
		if err := app.DB.QueryRow(`SELECT rev FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage='working' AND locale='en'`, id).Scan(&curRev); err != nil {
			t.Fatal(err)
		}
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		status, body = oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies,
			`{"schema":1,"title":"Autosaved Title 3","blocks":[{"id":"00000000-0000-4000-8000-000000000003","type":"rich_text","html":"<p>Autosaved body 3</p>"}]}`, curRev)
		if status != http.StatusOK {
			t.Fatalf("autosave 3: status = %d, want 200\nbody: %s", status, body)
		}
		if body != `{"rev":7,"hash":"f8ef39b15222181536a6aa09af8fc514776f20df21178e5cab0bfec9b93d07bc"}`+"\n" {
			t.Errorf("autosave 3 response = %q", body)
		}
		oracleCDAssertRows(t, "7_autosave", oracleCDDumpRows(t, app, "article", id), ""+
			`CD entity=article/1 stage=published locale=en rev=7 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:05Z document={"blocks":[{"html":"\u003cp\u003eRepublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Sequence Article Republished"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=7 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:06Z last_saved_hash="f8ef39b15222181536a6aa09af8fc514776f20df21178e5cab0bfec9b93d07bc" updated_at=2025-01-01T00:00:06Z document={"blocks":[{"html":"\u003cp\u003eAutosaved body 3\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Autosaved Title 3"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:00Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=4 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=5 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n"+
			`AUDIT id=6 timestamp=2025-01-01T00:00:05Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=7 timestamp=2025-01-01T00:00:05Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n")

		app.Clock.Advance(time.Second)
		// 8. Discard changes — reset: working rev = published rev + 1,
		// regardless of the Working Copy's own prior rev (7, here coinciding
		// with published's prior rev). PRESERVED: see #219.
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		rr8 := postForm(app, "/admin/articles/"+itoa(id)+"/discard", url.Values{"csrf_token": {csrfToken}}, allCookies)
		if rr8.Code != http.StatusSeeOther {
			t.Fatalf("discard: status = %d, want 303\nbody: %s", rr8.Code, rr8.Body.String())
		}
		oracleCDAssertRows(t, "8_discard", oracleCDDumpRows(t, app, "article", id), ""+ // PRESERVED: see #219
			`CD entity=article/1 stage=published locale=en rev=7 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:05Z document={"blocks":[{"html":"\u003cp\u003eRepublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Sequence Article Republished"}`+"\n"+
			`CD entity=article/1 stage=working locale=en rev=8 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:06Z last_saved_hash="f8ef39b15222181536a6aa09af8fc514776f20df21178e5cab0bfec9b93d07bc" updated_at=2025-01-01T00:00:07Z document={"blocks":[{"html":"\u003cp\u003eRepublished body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Sequence Article Republished"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:00Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=3 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=4 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=5 timestamp=2025-01-01T00:00:03Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n"+
			`AUDIT id=6 timestamp=2025-01-01T00:00:05Z actor=admin@example.com action=article_saved target_id=1 detail=""`+"\n"+
			`AUDIT id=7 timestamp=2025-01-01T00:00:05Z actor=admin@example.com action=article_published target_id=1 detail=""`+"\n"+
			`AUDIT id=8 timestamp=2025-01-01T00:00:07Z actor=admin@example.com action=article_changes_discarded target_id=1 detail=""`+"\n")
	})

	t.Run("article_second_sequence", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		// First autosave create.
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/autosave", csrfToken, allCookies,
			`{"schema":1,"title":"Seq2 Created","blocks":[{"id":"00000000-0000-4000-8000-000000000011","type":"rich_text","html":"<p>Seq2 created body</p>"}]}`, 0)
		if status != http.StatusOK {
			t.Fatalf("autosave create: status = %d, want 200\nbody: %s", status, body)
		}
		var createResp struct {
			ID   int64  `json:"id"`
			Rev  int    `json:"rev"`
			Hash string `json:"hash"`
		}
		if err := json.Unmarshal([]byte(body), &createResp); err != nil {
			t.Fatal(err)
		}
		if body != `{"id":1,"rev":1,"hash":"77615c3b4eb3e7e0b4d5364378d6af5580180f0ef98ac7780a87e0e2b7602794"}`+"\n" {
			t.Errorf("autosave create response = %q", body)
		}
		oracleCDAssertRows(t, "seq2_create", oracleCDDumpRows(t, app, "article", createResp.ID), ""+ // PRESERVED: see #220
			`CD entity=article/1 stage=working locale=en rev=1 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:00Z last_saved_hash="e8d70e61d8ee37f50b21c139ae8dce397017f7f29d84b661a23829322c0823a3" updated_at=2025-01-01T00:00:00Z document={"blocks":[{"html":"\u003cp\u003eSeq2 created body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Seq2 Created"}`+"\n")
		// The hash returned to the client ("7761...2794") differs from the
		// stored last_saved_hash ("e8d7...823a3"): CreateArticleContent
		// hashes its own re-marshaled bytes, while the handler returns a
		// hash of the raw request bytes, whose key order differs from the
		// canonical (alphabetical) MarshalJSON order. PRESERVED: see #220.

		app.Clock.Advance(time.Second)
		// One more autosave.
		csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
		status, body = oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(createResp.ID)+"/autosave", csrfToken, allCookies,
			`{"schema":1,"title":"Seq2 Edited","blocks":[{"id":"00000000-0000-4000-8000-000000000012","type":"rich_text","html":"<p>Seq2 edited body</p>"}]}`, createResp.Rev)
		if status != http.StatusOK {
			t.Fatalf("autosave edit: status = %d, want 200\nbody: %s", status, body)
		}
		if body != `{"rev":2,"hash":"b1240f4846c2348294ae32e54ce242951bf1d2c98f9d34f51647cf050ae408fa"}`+"\n" {
			t.Errorf("autosave edit response = %q", body)
		}
		oracleCDAssertRows(t, "seq2_edit", oracleCDDumpRows(t, app, "article", createResp.ID), ""+
			`CD entity=article/1 stage=working locale=en rev=2 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:01Z last_saved_hash="b1240f4846c2348294ae32e54ce242951bf1d2c98f9d34f51647cf050ae408fa" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003eSeq2 edited body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Seq2 Edited"}`+"\n")
		// Here the returned hash and the stored last_saved_hash match:
		// EditArticleContent stores the handler-computed (raw-bytes) hash
		// directly, unlike CreateArticleContent above.
	})

	t.Run("petition_sequence", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		var origVersionID int64
		if err := app.DB.QueryRow(`SELECT id FROM petition_versions ORDER BY id DESC LIMIT 1`).Scan(&origVersionID); err != nil {
			t.Fatal(err)
		}

		// 1. Autosave.
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		autosaveDoc := `{"schema":1,"title":"Seq Petition Autosaved","blocks":[{"id":"00000000-0000-4000-8000-000000000021","type":"rich_text","html":"<p>Seq petition autosaved body</p>"}]}`
		status, body := oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies, autosaveDoc, 1)
		if status != http.StatusOK {
			t.Fatalf("petition autosave: status = %d, want 200\nbody: %s", status, body)
		}
		if body != `{"rev":2,"hash":"527501f0d680f06753c6257ef64e9868a1c19d3bb7a6e549b193ae32d685eb8a"}`+"\n" {
			t.Errorf("petition autosave response = %q", body)
		}
		oracleCDAssertRows(t, "petition_1_autosave", oracleCDDumpRows(t, app, "petition_version", origVersionID), ""+
			`CD entity=petition_version/1 stage=published locale=en rev=1 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:00Z document={"blocks":[{"html":"\u003cp\u003eWe the undersigned call upon our leaders to act.\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1}`+"\n"+
			`CD entity=petition_version/1 stage=working locale=en rev=2 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:00Z last_saved_hash="527501f0d680f06753c6257ef64e9868a1c19d3bb7a6e549b193ae32d685eb8a" updated_at=2025-01-01T00:00:00Z document={"blocks":[{"html":"\u003cp\u003eSeq petition autosaved body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Seq Petition Autosaved"}`+"\n")

		app.Clock.Advance(time.Second)
		// 2. Publish: spec #230's Petition Publish ticket (T7) removed the
		// pre-save — Publish reads the Working Copy at the rev the editor
		// posts and mints the Version from those bytes, with no save of
		// its own.
		rev := fixturePetitionRev(t, app, cookies)
		csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
		rr2 := postForm(app, "/admin/petition/publish", url.Values{
			"csrf_token": {csrfToken2}, "rev": {strconv.Itoa(rev)},
		}, allCookies2)
		if rr2.Code != http.StatusSeeOther {
			t.Fatalf("petition publish: status = %d, want 303\nbody: %s", rr2.Code, rr2.Body.String())
		}

		var newVersionID int64
		if err := app.DB.QueryRow(`SELECT id FROM petition_versions ORDER BY id DESC LIMIT 1`).Scan(&newVersionID); err != nil {
			t.Fatal(err)
		}
		if newVersionID != origVersionID+1 {
			t.Fatalf("newVersionID = %d, want %d", newVersionID, origVersionID+1)
		}

		oracleCDAssertRows(t, "petition_2_publish_old_version", oracleCDDumpRows(t, app, "petition_version", origVersionID), ""+
			`CD entity=petition_version/1 stage=published locale=en rev=1 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:00Z document={"blocks":[{"html":"\u003cp\u003eWe the undersigned call upon our leaders to act.\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1}`+"\n"+
			`CD entity=petition_version/1 stage=working locale=en rev=2 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:00Z last_saved_hash="527501f0d680f06753c6257ef64e9868a1c19d3bb7a6e549b193ae32d685eb8a" updated_at=2025-01-01T00:00:00Z document={"blocks":[{"html":"\u003cp\u003eSeq petition autosaved body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Seq Petition Autosaved"}`+"\n")
		// Publish no longer pre-saves: the old Version's Working Copy
		// stays exactly where the autosave left it — unchanged from
		// petition_1_autosave's dump above.

		oracleCDAssertRows(t, "petition_2_publish_new_version", oracleCDDumpRows(t, app, "petition_version", newVersionID), ""+
			`CD entity=petition_version/2 stage=published locale=en rev=1 last_saved_by="" last_saved_at=NULL last_saved_hash="" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003eSeq petition autosaved body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Seq Petition Autosaved"}`+"\n"+
			`CD entity=petition_version/2 stage=working locale=en rev=1 last_saved_by="admin@example.com" last_saved_at=2025-01-01T00:00:01Z last_saved_hash="436a1fc49986f708017bccb92f33a7c9b339d8a1308bcaef303c286230c6c659" updated_at=2025-01-01T00:00:01Z document={"blocks":[{"html":"\u003cp\u003eSeq petition autosaved body\u003c/p\u003e","id":"BLOCK-ID","type":"rich_text"}],"schema":1,"title":"Seq Petition Autosaved"}`+"\n"+
			`AUDIT id=2 timestamp=2025-01-01T00:00:01Z actor=admin@example.com action=petition_published target_id=2 detail=""`+"\n")
		// Both the new Version's Working and Published Copy are inserted
		// at rev 1; the minted Working Copy is stamped with the actor,
		// the time and the digest of the stored bytes (#221); the minted
		// Published Copy stays unstamped.
	})
}
