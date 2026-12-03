package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"petition/internal/blocks"
	"petition/internal/testhelper"
)

// Shared test fixtures for the Article and Petition editors (issue #232,
// spec #230). These helpers build content through paths that survive specs
// #230's later tickets (T5-T9): Create and Edit go through autosave, and
// Publish posts both today's fields and the rev the new Publish operation
// will read, so one call site works on both sides of the flip. Tests whose
// subject is the form path itself (form create, form save, image-on-create,
// Publish or the hero upload committing posted content, the publish-button
// labels) do not use these helpers — they stay on the form path until their
// own ticket flips or deletes it.

// fixtureDataRevRe matches the editor mount point's data-rev attribute,
// rendered by both the Article edit page and the admin Petition page.
var fixtureDataRevRe = regexp.MustCompile(`data-rev="(\d+)"`)

// fixtureArticleRev reads an Article's current Working Copy rev the same
// way its editor page does: by fetching the edit page and reading its
// data-rev attribute.
func fixtureArticleRev(t *testing.T, app *testhelper.App, cookies []*http.Cookie, id int64) int {
	t.Helper()
	rr := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET article %d edit page: status = %d, want 200\nbody: %s", id, rr.Code, rr.Body.String())
	}
	return fixtureParseDataRev(t, rr.Body.String())
}

// fixturePetitionRev reads the Petition Body's current Working Copy rev the
// same way its editor page does: by fetching the admin Petition page and
// reading its data-rev attribute.
func fixturePetitionRev(t *testing.T, app *testhelper.App, cookies []*http.Cookie) int {
	t.Helper()
	rr := adminGetPage(t, app, "/admin/petition", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/petition: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	return fixtureParseDataRev(t, rr.Body.String())
}

func fixtureParseDataRev(t *testing.T, body string) int {
	t.Helper()
	m := fixtureDataRevRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no data-rev attribute found\nbody: %s", body)
	}
	rev, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatalf("parse data-rev %q: %v", m[1], err)
	}
	return rev
}

// fixtureCreateArticle creates an Article from a title and body HTML through
// autosave create (never the form create): a document with schema 1, the
// title, and one Rich Text Block. Returns the new Article's id.
func fixtureCreateArticle(t *testing.T, app *testhelper.App, cookies []*http.Cookie, title, bodyHTML string) int64 {
	t.Helper()
	doc := blocks.ArticleBodyToDocument(title, bodyHTML)
	docJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/autosave", csrfToken, allCookies, string(docJSON), 0)
	if status != http.StatusOK {
		t.Fatalf("create article via autosave: status = %d, want 200\nbody: %s", status, body)
	}
	var resp struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode autosave create response: %v", err)
	}
	return resp.ID
}

// fixtureEditArticle edits an Article's Working Copy through autosave
// (never the form save), sending the current Working Copy rev. Returns the
// new rev.
func fixtureEditArticle(t *testing.T, app *testhelper.App, cookies []*http.Cookie, id int64, rev int, title, bodyHTML string) int {
	t.Helper()
	doc := blocks.ArticleBodyToDocument(title, bodyHTML)
	docJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies, string(docJSON), rev)
	if status != http.StatusOK {
		t.Fatalf("edit article via autosave: status = %d, want 200\nbody: %s", status, body)
	}
	var resp struct {
		Rev int `json:"rev"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode autosave edit response: %v", err)
	}
	return resp.Rev
}

// fixturePublishArticle publishes an Article by posting the CSRF token,
// title, the stored Working Copy JSON as body, and the current Working
// Copy rev. Today's handler ignores rev; the Article Publish ticket's (T5)
// handler ignores title and body instead — this one call works on both
// sides of that flip. Returns the response.
func fixturePublishArticle(t *testing.T, app *testhelper.App, cookies []*http.Cookie, id int64) *httptest.ResponseRecorder {
	t.Helper()
	a, err := app.ArticleService.GetByID(id)
	if err != nil {
		t.Fatalf("GetByID(%d): %v", id, err)
	}
	if a == nil {
		t.Fatalf("article %d not found", id)
	}
	rev := fixtureArticleRev(t, app, cookies, id)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"title":      {a.Title},
		"body":       {a.DocumentJSON},
		"rev":        {strconv.Itoa(rev)},
	}
	return postForm(app, "/admin/articles/"+itoa(id)+"/publish", form, allCookies)
}

// fixturePublishPetition publishes the Petition Body by posting the CSRF
// token, the stored Working Copy JSON as body, and the current Working
// Copy rev. Today's handler ignores rev; the Petition Publish ticket's (T7)
// handler ignores body instead — this one call works on both sides of that
// flip. Returns the response.
func fixturePublishPetition(t *testing.T, app *testhelper.App, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	info, err := app.Service.GetBodyInfo()
	if err != nil {
		t.Fatalf("GetBodyInfo: %v", err)
	}
	rev := fixturePetitionRev(t, app, cookies)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"body":       {info.WorkingDocJSON},
		"rev":        {strconv.Itoa(rev)},
	}
	return postForm(app, "/admin/petition/publish", form, allCookies)
}

func TestFixtures_createArticle(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Fixture Title", "<p>Fixture body</p>")
	if id == 0 {
		t.Fatal("fixtureCreateArticle returned id=0")
	}

	a, err := app.ArticleService.GetByID(id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if a == nil {
		t.Fatal("article not found after fixtureCreateArticle")
	}
	if a.Title != "Fixture Title" {
		t.Errorf("title = %q, want %q", a.Title, "Fixture Title")
	}
	if a.Body != "<p>Fixture body</p>" {
		t.Errorf("body = %q, want %q", a.Body, "<p>Fixture body</p>")
	}

	// Create goes through autosave, which is never audited.
	var auditCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_saved'`).Scan(&auditCount) //nolint:errcheck
	if auditCount != 0 {
		t.Errorf("audit_log article_saved count after fixtureCreateArticle = %d, want 0", auditCount)
	}
}

func TestFixtures_editArticle(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Original Title", "<p>Original body</p>")
	rev := fixtureArticleRev(t, app, cookies, id)

	newRev := fixtureEditArticle(t, app, cookies, id, rev, "Edited Title", "<p>Edited body</p>")
	if newRev != rev+1 {
		t.Errorf("new rev = %d, want %d", newRev, rev+1)
	}

	a, err := app.ArticleService.GetByID(id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if a.Title != "Edited Title" {
		t.Errorf("title = %q, want %q", a.Title, "Edited Title")
	}
	if a.Body != "<p>Edited body</p>" {
		t.Errorf("body = %q, want %q", a.Body, "<p>Edited body</p>")
	}

	// Edit goes through autosave, which is never audited.
	var auditCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_saved'`).Scan(&auditCount) //nolint:errcheck
	if auditCount != 0 {
		t.Errorf("audit_log article_saved count after fixtureEditArticle = %d, want 0", auditCount)
	}
}

func TestFixtures_publishArticle(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Publish Fixture", "<p>Publish body</p>")

	rr := fixturePublishArticle(t, app, cookies, id)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	var status string
	app.DB.QueryRow(`SELECT status FROM articles WHERE id = ?`, id).Scan(&status) //nolint:errcheck
	if status != "published" {
		t.Errorf("status = %q, want 'published'", status)
	}

	a, err := app.ArticleService.GetByID(id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if a.PublishedTitle != "Publish Fixture" {
		t.Errorf("published title = %q, want %q", a.PublishedTitle, "Publish Fixture")
	}
	if a.PublishedBody != "<p>Publish body</p>" {
		t.Errorf("published body = %q, want %q", a.PublishedBody, "<p>Publish body</p>")
	}
}

func TestFixtures_publishPetition(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	newRev := fixtureEditPetitionForTest(t, app, cookies, "Fixture petition body")

	rr := fixturePublishPetition(t, app, cookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}
	if newRev == 0 {
		t.Fatal("expected a non-zero rev from the autosave before publish")
	}

	rr = adminGetPage(t, app, "/en/", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /: status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Fixture petition body") {
		t.Errorf("public page should show the published body\ngot: %s", rr.Body.String())
	}
}

// fixtureEditPetitionForTest autosaves a new Petition Body directly (not
// through fixtureEditArticle, which is Article-only), returning the new rev.
// Used only by this file's own direct tests.
func fixtureEditPetitionForTest(t *testing.T, app *testhelper.App, cookies []*http.Cookie, body string) int {
	t.Helper()
	doc := blocks.PetitionBodyToDocument(body)
	docJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	rev := fixturePetitionRev(t, app, cookies)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	status, respBody := oracleCDAutosaveJSON(t, app, "/admin/petition/autosave", csrfToken, allCookies, string(docJSON), rev)
	if status != http.StatusOK {
		t.Fatalf("autosave petition: status = %d, want 200\nbody: %s", status, respBody)
	}
	var resp struct {
		Rev int `json:"rev"`
	}
	if err := json.Unmarshal([]byte(respBody), &resp); err != nil {
		t.Fatalf("decode autosave response: %v", err)
	}
	return resp.Rev
}
