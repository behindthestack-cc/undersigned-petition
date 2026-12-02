package web_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"petition/internal/testhelper"
)

// articleEditPublishButtonLabelRe extracts the Publish button's visible
// text, distinct from its always-present data-label-dirty attribute (which
// carries the "dirty" label text regardless of the article's actual state,
// for client-side use).
var articleEditPublishButtonLabelRe = regexp.MustCompile(`<button type="submit" class="btn-primary"[^>]*>\s*([^<\s][^<]*?)\s*</button>`)

func articleEditPublishButtonLabel(t *testing.T, body string) string {
	t.Helper()
	m := articleEditPublishButtonLabelRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no publish button found\nbody: %s", body)
	}
	return m[1]
}

// getArticleBodyHTML queries the given stage content_document for an article and
// returns the rich_text block's HTML. Returns empty if no document exists.
func getArticleBodyHTML(db *sql.DB, id int64, stage string) string {
	var docJSON string
	db.QueryRow(`SELECT COALESCE(document,'') FROM content_documents WHERE entity_type = 'article' AND entity_id = ? AND stage = ? AND locale = 'en'`, id, stage).Scan(&docJSON) //nolint:errcheck
	if docJSON == "" {
		return ""
	}
	var raw struct {
		Blocks []struct {
			Type string `json:"type"`
			HTML string `json:"html"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(docJSON), &raw); err != nil {
		return ""
	}
	for _, b := range raw.Blocks {
		if b.Type == "rich_text" {
			return b.HTML
		}
	}
	return ""
}

// getArticleDocTitle queries the content_document for an article and returns the
// envelope title. Returns "" if no document exists or no title.
func getArticleDocTitle(db *sql.DB, id int64, stage string) string {
	var docJSON string
	db.QueryRow(`SELECT COALESCE(document,'') FROM content_documents WHERE entity_type = 'article' AND entity_id = ? AND stage = ? AND locale = 'en'`, id, stage).Scan(&docJSON) //nolint:errcheck
	if docJSON == "" {
		return ""
	}
	var raw struct {
		Title  *string `json:"title"`
		Blocks []struct {
			Type string `json:"type"`
			HTML string `json:"html"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(docJSON), &raw); err != nil {
		return ""
	}
	if raw.Title != nil {
		return *raw.Title
	}
	return ""
}

func TestArticles_requiresAuth(t *testing.T) {
	app := testhelper.NewApp(t)

	for _, path := range []string{"/admin/articles", "/admin/articles/new"} {
		rr := adminGetPage(t, app, path, nil)
		if rr.Code != http.StatusSeeOther {
			t.Errorf("GET %s without auth: status = %d, want 303", path, rr.Code)
		}
	}
}

func TestArticles_createDraft(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"title":      {"My First Article"},
		"body":       {"<p>Hello world</p>"},
	}
	rr := postForm(app, "/admin/articles", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/articles: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM articles WHERE title = 'My First Article' AND status = 'draft'`).Scan(&count) //nolint:errcheck
	if count != 1 {
		t.Errorf("articles draft count = %d, want 1", count)
	}
}

func TestArticles_draftNotPublic(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	fixtureCreateArticle(t, app, cookies, "Secret Draft", "<p>Not yet published</p>")

	rr := adminGetPage(t, app, "/en/news", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news: status = %d, want 200", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "Secret Draft") {
		t.Errorf("draft should not appear on public news index\ngot: %s", rr.Body.String())
	}

	rr2 := adminGetPage(t, app, "/en/news/secret-draft", nil)
	if rr2.Code != http.StatusNotFound {
		t.Errorf("GET /news/secret-draft: status = %d, want 404", rr2.Code)
	}
}

func TestArticles_publish(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Published Article", "<p>This is now live</p>")

	rr := fixturePublishArticle(t, app, cookies, id)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/articles/%d/publish: status = %d, want 303\nbody: %s", id, rr.Code, rr.Body.String())
	}

	var status string
	app.DB.QueryRow(`SELECT status FROM articles WHERE id = ?`, id).Scan(&status) //nolint:errcheck
	if status != "published" {
		t.Errorf("article status = %q, want 'published'", status)
	}
}

func TestArticles_slugFrozenOnPublish(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Slug Test Article", "<p>Content</p>")

	fixturePublishArticle(t, app, cookies, id)

	var slug string
	app.DB.QueryRow(`SELECT COALESCE(slug,'') FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck
	if slug == "" {
		t.Fatal("slug should be set after publish")
	}
	if slug != "slug-test-article" {
		t.Errorf("slug = %q, want 'slug-test-article'", slug)
	}

	rev := fixtureArticleRev(t, app, cookies, id)
	fixtureEditArticle(t, app, cookies, id, rev, "Different Title Now", "<p>Updated content</p>")

	fixturePublishArticle(t, app, cookies, id)

	var slugAfterEdit string
	app.DB.QueryRow(`SELECT COALESCE(slug,'') FROM articles WHERE id = ?`, id).Scan(&slugAfterEdit) //nolint:errcheck
	if slugAfterEdit != slug {
		t.Errorf("slug changed after re-publish: before=%q after=%q", slug, slugAfterEdit)
	}
}

func TestArticles_publicIndexShowsPublished(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Public News", "<p>Something happened</p>")

	fixturePublishArticle(t, app, cookies, id)

	rr := adminGetPage(t, app, "/en/news", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news: status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Public News") {
		t.Errorf("public news page missing 'Public News'\ngot: %s", rr.Body.String())
	}
}

func TestArticles_publicIndexShowsExcerpt(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	longBody := "<p>" + strings.Repeat("word ", 60) + "</p>"
	id := fixtureCreateArticle(t, app, cookies, "Excerpt Test", longBody)

	fixturePublishArticle(t, app, cookies, id)

	rr := adminGetPage(t, app, "/en/news", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "<p>word word") {
		t.Errorf("public news page rendered raw HTML tags instead of a stripped excerpt\ngot: %s", body)
	}
	wantExcerpt := strings.TrimSpace(strings.Repeat("word ", 32))
	if !strings.Contains(body, wantExcerpt) {
		t.Errorf("public news page missing derived excerpt %q\ngot: %s", wantExcerpt, body)
	}
	if !strings.Contains(body, "…") {
		t.Errorf("public news page excerpt missing truncation ellipsis\ngot: %s", body)
	}
}

func TestArticles_publicIndexEmptyState(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := adminGetPage(t, app, "/en/news", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news: status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "No articles yet.") {
		t.Errorf("public news page missing empty-state message\ngot: %s", rr.Body.String())
	}
}

func TestArticles_publicDetail(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Detail Test", "<p>Article body text</p>")

	fixturePublishArticle(t, app, cookies, id)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news/%s: status = %d, want 200\nbody: %s", slug, rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Detail Test") {
		t.Errorf("article detail page missing title\ngot: %s", body)
	}
	if !strings.Contains(body, "Article body text") {
		t.Errorf("article detail page missing body text\ngot: %s", body)
	}
}

func TestArticles_publicDetail_articleBodyTypography(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Typography Test", "<p>Article body text</p>")

	fixturePublishArticle(t, app, cookies, id)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news/%s: status = %d, want 200\nbody: %s", slug, rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "article-body") {
		t.Errorf("article detail page missing article-body class\ngot: %s", body)
	}
	if strings.Contains(body, "prose") {
		t.Errorf("article detail page still emits prose/prose-stone markup\ngot: %s", body)
	}
}

func TestArticles_sanitizationStripsScript(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	xssBody := `<p>Hello</p><script>alert('xss')</script><p>World</p>`

	id := fixtureCreateArticle(t, app, cookies, "XSS Test", xssBody)

	fixturePublishArticle(t, app, cookies, id)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news/%s: status = %d", slug, rr.Code)
	}

	if strings.Contains(rr.Body.String(), "<script>") {
		t.Errorf("rendered page contains <script> tag — sanitization failed\ngot: %s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "Hello") {
		t.Errorf("rendered page missing legitimate content\ngot: %s", rr.Body.String())
	}
}

func TestArticles_auditLog(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Audit Article"},
		"body":       {"<p>Audited</p>"},
	}, allCookies)

	var saveCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_saved'`).Scan(&saveCount) //nolint:errcheck
	if saveCount != 1 {
		t.Errorf("audit_log article_saved count = %d, want 1", saveCount)
	}

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Audit Article'`).Scan(&id) //nolint:errcheck

	rev := fixtureArticleRev(t, app, cookies, id)
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"rev":        {strconv.Itoa(rev)},
	}, allCookies)

	var publishCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_published'`).Scan(&publishCount) //nolint:errcheck
	if publishCount != 1 {
		t.Errorf("audit_log article_published count = %d, want 1", publishCount)
	}
}

func TestArticles_fileInputNewPage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/articles/new", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles/new: status = %d, want 200", rr.Code)
	}

	body := rr.Body.String()

	if !strings.Contains(body, `x-data="{ fileName: 'No image selected' }"`) {
		t.Error("new article form missing x-data with 'No image selected' default")
	}
	if !strings.Contains(body, `class="sr-only"`) {
		t.Error("file input missing sr-only class")
	}
	if !strings.Contains(body, `type="file"`) {
		t.Error("file input missing")
	}
	if !strings.Contains(body, `x-on:change="fileName = $event.target.files[0] ? $event.target.files[0].name : 'No image selected'"`) {
		t.Error("file input missing x-on:change handler")
	}
	if !strings.Contains(body, `x-text="fileName"`) {
		t.Error("missing x-text readout for file name")
	}
	if !strings.Contains(body, `for="image"`) {
		t.Error("missing label for='image'")
	}
	if !strings.Contains(body, "Choose image") {
		t.Error("missing 'Choose image' button label")
	}
}

func TestArticles_fileInputEditPage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Edit Image Test", "<p>Has an image</p>")

	app.DB.Exec(`UPDATE articles SET image_path = '/uploads/1.jpg' WHERE id = ?`, id)

	rr := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles/%d/edit: status = %d, want 200", id, rr.Code)
	}

	body := rr.Body.String()

	if !strings.Contains(body, `x-data="{ fileName: 'Keep current image' }"`) {
		t.Error("edit page missing x-data with 'Keep current image' default")
	}
	if !strings.Contains(body, `class="sr-only"`) {
		t.Error("edit page file input missing sr-only class")
	}
	if !strings.Contains(body, `x-text="fileName"`) {
		t.Error("edit page missing x-text readout for file name")
	}
	if !strings.Contains(body, "Choose image") {
		t.Error("edit page missing 'Choose image' button label")
	}
	if !strings.Contains(body, `<img src="/uploads/1.jpg"`) {
		t.Error("edit page missing existing image thumbnail")
	}
}

func TestArticles_adminListPage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	fixtureCreateArticle(t, app, cookies, "Listed Article", "<p>body</p>")

	rr := adminGetPage(t, app, "/admin/articles", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles: status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Listed Article") {
		t.Errorf("admin articles page missing 'Listed Article'\ngot: %s", rr.Body.String())
	}
}

func TestArticles_createEmptyBodyRejected(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	tests := []struct {
		name string
		body string
	}{
		{"empty_string", ""},
		{"whitespace_only", "   "},
		{"br_tag", "<br>"},
		{"nbsp_entity", "&nbsp;"},
		{"empty_div", "<div></div>"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
			rr := postForm(app, "/admin/articles", url.Values{
				"csrf_token": {csrfToken},
				"title":      {"Empty Body Test"},
				"body":       {tt.body},
			}, allCookies)
			if rr.Code != http.StatusUnprocessableEntity {
				t.Errorf("POST /admin/articles with body=%q: status = %d, want 422\nbody: %s", tt.body, rr.Code, rr.Body.String())
			}
		})
	}

	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM articles WHERE title = 'Empty Body Test'`).Scan(&count) //nolint:errcheck
	if count != 0 {
		t.Errorf("empty-body create wrote %d rows, want 0", count)
	}
}

func TestArticles_saveEmptyBodyRejected(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Save Empty Test", "<p>Original content</p>")

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Save Empty Test"},
		"body":       {"   "},
	}, allCookies)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("POST /admin/articles/%d with whitespace body: status = %d, want 422\nbody: %s", id, rr.Code, rr.Body.String())
	}

	var storedBody = getArticleBodyHTML(app.DB, id, "working")
	if storedBody == "" {
		t.Fatal("working content_document not found or empty body")
	}
	if storedBody != "<p>Original content</p>" {
		t.Errorf("body changed after rejected save: got %q, want %q", storedBody, "<p>Original content</p>")
	}
}

// FLIPPED BY: T5 Article Publish -- replaces both the old
// TestArticles_publishEmptyBodyRejected and TestArticles_publishRejectsEmptyBody:
// Publish no longer reads a posted body at all (ADR-0043), so a posted empty
// body can no longer trigger a 422 -- it is simply ignored, and the Working
// Copy already on file (non-empty) is what gets published.
func TestArticles_publishIgnoresPostedBody(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Valid Title", "<p>Valid body</p>")
	rev := fixtureArticleRev(t, app, cookies, id)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Different Title"},
		"body":       {""},
		"rev":        {strconv.Itoa(rev)},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish with empty posted body: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	var status string
	app.DB.QueryRow(`SELECT status FROM articles WHERE id = ?`, id).Scan(&status) //nolint:errcheck
	if status != "published" {
		t.Errorf("article status = %q, want 'published'", status)
	}

	storedBody := getArticleBodyHTML(app.DB, id, "working")
	if storedBody != "<p>Valid body</p>" {
		t.Errorf("posted body/title were not ignored: working body = %q, want %q", storedBody, "<p>Valid body</p>")
	}
}

// FLIPPED BY: T5 Article Publish -- the Publish form now carries the rev
// as its only non-CSRF field (ADR-0043); a missing or unparsable rev can
// never match a real Working Copy rev, so it is treated as a conflict,
// same as a stale one.
func TestArticles_publishMissingOrUnparsableRevConflicts(t *testing.T) {
	tests := []struct {
		name string
		rev  string
	}{
		{"missing", ""},
		{"unparsable", "not-a-number"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := testhelper.NewApp(t)
			testhelper.SeedTestAdmin(t, app.DB, app.Clock)
			cookies := adminLogin(t, app)

			id := fixtureCreateArticle(t, app, cookies, "Missing Rev", "<p>Content</p>")

			csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
			form := url.Values{"csrf_token": {csrfToken}}
			if tt.rev != "" {
				form.Set("rev", tt.rev)
			}
			rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", form, allCookies)
			if rr.Code != http.StatusSeeOther {
				t.Fatalf("publish with rev=%q: status = %d, want 303\nbody: %s", tt.rev, rr.Code, rr.Body.String())
			}
			wantLocation := "/admin/articles/" + itoa(id) + "/edit?publish=conflict"
			if got := rr.Header().Get("Location"); got != wantLocation {
				t.Errorf("Location = %q, want %q", got, wantLocation)
			}

			var status string
			app.DB.QueryRow(`SELECT status FROM articles WHERE id = ?`, id).Scan(&status) //nolint:errcheck
			if status != "draft" {
				t.Errorf("publish with rev=%q changed status to %q, want 'draft'", tt.rev, status)
			}
		})
	}
}

func TestArticles_scriptOnlyBodyIsEmpty(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Script Only Test"},
		"body":       {"<script>alert(1)</script>"},
	}, allCookies)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("script-only body: status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
	}

	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM articles WHERE title = 'Script Only Test'`).Scan(&count) //nolint:errcheck
	if count != 0 {
		t.Errorf("script-only body create wrote %d rows, want 0", count)
	}
}

// FLIPPED BY: T5 Article Publish -- Publish now reads and publishes the
// stored Working Copy; a title/body posted alongside the rev (as the
// pre-flip form did) is ignored (ADR-0043).
func TestArticles_publishCommitsEditorContent(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Original Title", "<p>Original body</p>")
	rev := fixtureArticleRev(t, app, cookies, id)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Original Title"},
		"body":       {"<p>Editor content typed just before publish</p>"},
		"rev":        {strconv.Itoa(rev)},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	// The posted body is ignored; the Working Copy already on file (from
	// autosave) is what gets published.
	var storedBody = getArticleBodyHTML(app.DB, id, "working")
	if storedBody != "<p>Original body</p>" {
		t.Errorf("publish did not publish the stored Working Copy: body = %q, want %q",
			storedBody, "<p>Original body</p>")
	}

	var status string
	app.DB.QueryRow(`SELECT status FROM articles WHERE id = ?`, id).Scan(&status) //nolint:errcheck
	if status != "published" {
		t.Errorf("article status = %q, want 'published'", status)
	}
}

// TestArticles_imageUploadLeavesWorkingCopyUntouched replaces the old
// "image upload commits editor content" test (ADR-0043, spec #230's T6):
// a hero image upload no longer saves the Working Copy at all, so a posted
// title/body is simply ignored and the stored document is unchanged.
func TestArticles_imageUploadLeavesWorkingCopyUntouched(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Image Upload Test", "<p>Original body</p>")
	before := getArticleBodyHTML(app.DB, id, "working")

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	imgContent := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	t.Cleanup(func() { os.Remove(filepath.Join("uploads", sha256Hex(imgContent)+".png")) })
	body, contentType, _ := multipartFileUpload("image", "photo.png", imgContent, url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Ignored Title"},
		"body":       {"<p>Editor content typed just before image upload</p>"},
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), body)
	req.Header.Set("Content-Type", contentType)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("image upload: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	var storedBody = getArticleBodyHTML(app.DB, id, "working")
	if storedBody != before {
		t.Errorf("image upload changed the Working Copy: body = %q, want unchanged %q",
			storedBody, before)
	}

	var saveCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_saved' AND target_id = ?`, id).Scan(&saveCount) //nolint:errcheck
	if saveCount != 0 {
		t.Errorf("audit_log article_saved count = %d, want 0 (hero upload is not audited)", saveCount)
	}
}

func TestArticles_createWithImage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	imgContent := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46}

	body, contentType, _ := multipartFileUpload("image", "photo.jpg", imgContent, url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Article With Image"},
		"body":       {"<p>This has a featured image</p>"},
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/articles", body)
	req.Header.Set("Content-Type", contentType)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/articles (multipart with image): status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	var id int64
	var imagePath string
	app.DB.QueryRow(`SELECT id, COALESCE(image_path,'') FROM articles WHERE title = 'Article With Image'`).Scan(&id, &imagePath) //nolint:errcheck
	if id == 0 {
		t.Fatal("article not created")
	}

	// Verify body via content_documents
	var storedBody = getArticleBodyHTML(app.DB, id, "working")
	if storedBody != "<p>This has a featured image</p>" {
		t.Errorf("stored body = %q, want %q", storedBody, "<p>This has a featured image</p>")
	}

	// Content-addressed path
	wantPath := "/uploads/" + sha256Hex(imgContent) + ".jpg"
	if imagePath != wantPath {
		t.Errorf("image_path = %q, want %q", imagePath, wantPath)
	}

	// Verify the uploaded file is served
	uploadReq := httptest.NewRequest("GET", imagePath, nil)
	uploadRR := httptest.NewRecorder()
	app.Handler.ServeHTTP(uploadRR, uploadReq)
	if uploadRR.Code != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200", imagePath, uploadRR.Code)
	}
	got, _ := io.ReadAll(uploadRR.Body)
	if !bytes.Equal(got, imgContent) {
		t.Errorf("uploaded file bytes mismatch: got %q, want %q", got, imgContent)
	}
}

func TestArticles_createWithoutImage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	body, contentType, _ := multipartFileUpload("", "", nil, url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Text Only Article"},
		"body":       {"<p>No image here</p>"},
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/articles", body)
	req.Header.Set("Content-Type", contentType)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/articles (multipart no image): status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	var imagePath string
	app.DB.QueryRow(`SELECT COALESCE(image_path,'') FROM articles WHERE title = 'Text Only Article'`).Scan(&imagePath) //nolint:errcheck

	// Verify body via content_documents
	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Text Only Article'`).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("article not created")
	}
	var storedBody = getArticleBodyHTML(app.DB, id, "working")
	if storedBody != "<p>No image here</p>" {
		t.Errorf("stored body = %q, want %q", storedBody, "<p>No image here</p>")
	}
	if imagePath != "" {
		t.Errorf("image_path = %q, want empty", imagePath)
	}
}

func TestArticles_createUrlEncodedBackwardsCompat(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"title":      {"URL Encoded Create"},
		"body":       {"<p>Still works</p>"},
	}
	rr := postForm(app, "/admin/articles", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/articles (url-encoded): status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM articles WHERE title = 'URL Encoded Create' AND status = 'draft'`).Scan(&count) //nolint:errcheck
	if count != 1 {
		t.Errorf("articles draft count = %d, want 1", count)
	}
}

func TestArticles_staging_editAfterPublishDoesNotChangePublicView(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Original Published", "<p>Original body</p>")

	rr := fixturePublishArticle(t, app, cookies, id)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish: status = %d, want 303", rr.Code)
	}

	// Edit the working copy (without re-publishing)
	rev := fixtureArticleRev(t, app, cookies, id)
	fixtureEditArticle(t, app, cookies, id, rev, "Edited Title", "<p>Edited body</p>")

	// Public page should still show the published copy
	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr = adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news/%s: status = %d, want 200", slug, rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Original Published") {
		t.Errorf("public page should show published title 'Original Published', not edited one\ngot: %s", body)
	}
	if !strings.Contains(body, "Original body") {
		t.Errorf("public page should show published body 'Original body'\ngot: %s", body)
	}
	if strings.Contains(body, "Edited Title") {
		t.Errorf("public page should NOT show edited working copy title 'Edited Title'\ngot: %s", body)
	}
	if strings.Contains(body, "Edited body") {
		t.Errorf("public page should NOT show edited working copy body\ngot: %s", body)
	}

	// News index should also show the published copy
	rr = adminGetPage(t, app, "/en/news", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news: status = %d, want 200", rr.Code)
	}
	body = rr.Body.String()
	if !strings.Contains(body, "Original Published") {
		t.Errorf("/news should show published title, got: %s", body)
	}
}

func TestArticles_staging_publishChangesPromotesWorkingCopy(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "First Publish", "<p>First body</p>")

	fixturePublishArticle(t, app, cookies, id)

	// Edit working copy
	rev := fixtureArticleRev(t, app, cookies, id)
	fixtureEditArticle(t, app, cookies, id, rev, "Updated Title", "<p>Updated body</p>")

	// Publish changes (re-publish)
	rr := fixturePublishArticle(t, app, cookies, id)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("re-publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	// Public page should now show the updated content
	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr = adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news/%s: status = %d, want 200", slug, rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Updated Title") {
		t.Errorf("public page should show promoted title 'Updated Title'\ngot: %s", body)
	}
	if !strings.Contains(body, "Updated body") {
		t.Errorf("public page should show promoted body 'Updated body'\ngot: %s", body)
	}
}

func TestArticles_staging_promotionIsWholeContent(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Original T", "<p>Original B</p>")

	// Publish
	fixturePublishArticle(t, app, cookies, id)

	// Edit: change title but NOT body
	rev := fixtureArticleRev(t, app, cookies, id)
	fixtureEditArticle(t, app, cookies, id, rev, "New Title", "<p>Original B</p>")

	// Publish changes
	fixturePublishArticle(t, app, cookies, id)

	// Both title and body should be promoted atomically — check via published document
	publishedTitle := getArticleDocTitle(app.DB, id, "published")
	publishedBody := getArticleBodyHTML(app.DB, id, "published")

	if publishedTitle != "New Title" {
		t.Errorf("published_title = %q, want 'New Title'", publishedTitle)
	}
	if publishedBody != "<p>Original B</p>" {
		t.Errorf("published_body = %q, want '<p>Original B</p>'", publishedBody)
	}
}

func TestArticles_staging_draftNotVisibleToPublic(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	fixtureCreateArticle(t, app, cookies, "Draft Only Article", "<p>Draft content</p>")

	rr := adminGetPage(t, app, "/en/news", nil)
	if strings.Contains(rr.Body.String(), "Draft Only Article") {
		t.Errorf("draft article should not appear on /news")
	}
}

func TestArticles_staging_firstPublishedAtFrozen(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Frozen Time", "<p>Body</p>")

	fixturePublishArticle(t, app, cookies, id)

	var firstPublishedAt time.Time
	app.DB.QueryRow(`SELECT published_at FROM articles WHERE id = ?`, id).Scan(&firstPublishedAt) //nolint:errcheck
	if firstPublishedAt.IsZero() {
		t.Fatal("first published_at should be set")
	}

	app.Clock.Advance(1 * time.Hour)

	// A genuine change before the second publish, through autosave.
	rev := fixtureArticleRev(t, app, cookies, id)
	fixtureEditArticle(t, app, cookies, id, rev, "Frozen Time", "<p>Updated body</p>")
	fixturePublishArticle(t, app, cookies, id)

	var afterRePublish time.Time
	app.DB.QueryRow(`SELECT published_at FROM articles WHERE id = ?`, id).Scan(&afterRePublish) //nolint:errcheck
	if !afterRePublish.Equal(firstPublishedAt) {
		t.Errorf("first-published-at changed after re-publish: before=%v after=%v", firstPublishedAt, afterRePublish)
	}

	// Last published at should advance
	var lastPublishedAt sql.NullTime
	app.DB.QueryRow(`SELECT last_published_at FROM articles WHERE id = ?`, id).Scan(&lastPublishedAt) //nolint:errcheck
	if !lastPublishedAt.Valid {
		t.Fatal("last_published_at should be set after re-publish")
	}
	if lastPublishedAt.Time.Equal(firstPublishedAt) {
		t.Errorf("last_published_at should differ from first-published-at after re-publish")
	}
}

func TestArticles_staging_listShowsUnpublishedMarker(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Dirty Article", "<p>Original</p>")

	fixturePublishArticle(t, app, cookies, id)

	rev := fixtureArticleRev(t, app, cookies, id)
	fixtureEditArticle(t, app, cookies, id, rev, "Edited Title", "<p>Edited body</p>")

	rr := adminGetPage(t, app, "/admin/articles", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Unpublished changes") {
		t.Errorf("admin list page should show 'Unpublished changes' marker for dirty article\ngot: %s", body)
	}
}

func TestArticles_staging_listNoMarkerForCleanPublished(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Clean Article", "<p>Clean</p>")

	fixturePublishArticle(t, app, cookies, id)

	rr := adminGetPage(t, app, "/admin/articles", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "Unpublished changes") {
		t.Errorf("admin list page should NOT show 'Unpublished changes' marker for clean published article\ngot: %s", body)
	}
}

func TestArticles_staging_listNoMarkerForDraft(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	fixtureCreateArticle(t, app, cookies, "Draft Only", "<p>Draft</p>")

	rr := adminGetPage(t, app, "/admin/articles", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "Unpublished changes") {
		t.Errorf("admin list page should NOT show 'Unpublished changes' marker for draft article\ngot: %s", body)
	}
}

func TestArticles_staging_editScreenShowsBadgeForDirty(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Dirty Edit", "<p>Original</p>")

	fixturePublishArticle(t, app, cookies, id)

	rev := fixtureArticleRev(t, app, cookies, id)
	fixtureEditArticle(t, app, cookies, id, rev, "Dirty Edit", "<p>Edited body</p>")

	rr := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles/%d/edit: status = %d, want 200", id, rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Unpublished changes") {
		t.Errorf("edit page should show 'Unpublished changes' badge for dirty article\ngot: %s", body)
	}
	if label := articleEditPublishButtonLabel(t, body); label != "Publish changes" {
		t.Errorf("publish button label = %q, want 'Publish changes' for dirty published article", label)
	}
	if !strings.Contains(body, `data-label-dirty="Publish changes"`) {
		t.Errorf("publish button missing data-label-dirty attribute\ngot: %s", body)
	}
	if strings.Contains(body, `class="btn-primary" disabled`) {
		t.Errorf("publish button should not be disabled for a dirty published article\ngot: %s", body)
	}
}

func TestArticles_staging_editScreenUpToDate(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Clean Edit", "<p>Clean</p>")

	fixturePublishArticle(t, app, cookies, id)

	rr := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles/%d/edit: status = %d, want 200", id, rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "Unpublished changes") {
		t.Errorf("edit page should NOT show 'Unpublished changes' badge for clean published article\ngot: %s", body)
	}
	if label := articleEditPublishButtonLabel(t, body); label != "Up to date" {
		t.Errorf("publish button label = %q, want 'Up to date' for clean published article", label)
	}
	if !strings.Contains(body, `class="btn-primary" disabled`) {
		t.Errorf("publish button should be disabled for an up-to-date published article\ngot: %s", body)
	}
}

func TestArticles_staging_editScreenDraftShowsPublishLabel(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Draft Publish", "<p>Draft body</p>")

	rr := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles/%d/edit: status = %d, want 200", id, rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "Unpublished changes") {
		t.Errorf("edit page should NOT show 'Unpublished changes' badge for draft\ngot: %s", body)
	}
	if label := articleEditPublishButtonLabel(t, body); label != "Publish" {
		t.Errorf("publish button label = %q, want 'Publish' for draft", label)
	}
	if strings.Contains(body, `class="btn-primary" disabled`) {
		t.Errorf("publish button should not be disabled for a draft (a draft always publishes)\ngot: %s", body)
	}
}

func TestArticles_staging_discardResetsWorkingCopy(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Discard Test", "<p>Original body</p>")

	fixturePublishArticle(t, app, cookies, id)

	// Edit working copy
	rev := fixtureArticleRev(t, app, cookies, id)
	fixtureEditArticle(t, app, cookies, id, rev, "Edited Title", "<p>Edited body</p>")

	// Verify working copy changed. The denormalized articles.title column is
	// only written by autosave create and the form path (see CONTEXT.md),
	// never by an autosave edit, so this reads the Working Copy document
	// itself rather than that column.
	workingTitleBeforeDiscard := getArticleDocTitle(app.DB, id, "working")
	if workingTitleBeforeDiscard != "Edited Title" {
		t.Fatalf("working title = %q, want 'Edited Title' before discard", workingTitleBeforeDiscard)
	}

	// Discard changes
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/discard", url.Values{
		"csrf_token": {csrfToken},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("discard: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	// Working copy should be reset to published copy
	workingTitle := getArticleDocTitle(app.DB, id, "working")
	workingBody := getArticleBodyHTML(app.DB, id, "working")
	publishedTitle := getArticleDocTitle(app.DB, id, "published")
	publishedBody := getArticleBodyHTML(app.DB, id, "published")
	if workingTitle != "Discard Test" {
		t.Errorf("title after discard = %q, want 'Discard Test' (published copy)", workingTitle)
	}
	if workingBody != "<p>Original body</p>" {
		t.Errorf("body after discard = %q, want '<p>Original body</p>' (published copy)", workingBody)
	}
	if workingTitle != publishedTitle {
		t.Errorf("title should equal published_title after discard: %q vs %q", workingTitle, publishedTitle)
	}
	if workingBody != publishedBody {
		t.Errorf("body should equal published_body after discard: %q vs %q", workingBody, publishedBody)
	}

	// Audit entry written
	var discardCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_changes_discarded'`).Scan(&discardCount) //nolint:errcheck
	if discardCount != 1 {
		t.Errorf("audit_log discard count = %d, want 1", discardCount)
	}
}

func TestArticles_staging_multiBlockDocumentRenders(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Multi-Block Article", "<p>Initial</p>")

	// Publish is one act (ADR-0043): it publishes the stored Working Copy,
	// so the multi-block document is autosaved first.
	rev := fixtureArticleRev(t, app, cookies, id)
	multiBlockJSON := `{"schema":1,"title":"Multi-Block Article","blocks":[{"id":"rb1","type":"rich_text","html":"<p>First paragraph text.</p>"},{"id":"hb1","type":"heading","text":"Section Heading","level":2},{"id":"qb1","type":"quote","text":"A memorable quote.","attribution":"Author Name"}]}`
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken2, allCookies2, multiBlockJSON, rev)
	if status != http.StatusOK {
		t.Fatalf("autosave multi-block: status = %d, want 200\nbody: %s", status, body)
	}
	var autosaveResp struct {
		Rev int `json:"rev"`
	}
	if err := json.Unmarshal([]byte(body), &autosaveResp); err != nil {
		t.Fatalf("decode autosave response: %v", err)
	}
	rev = autosaveResp.Rev

	csrfToken2, allCookies2 = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken2}, "rev": {strconv.Itoa(rev)},
	}, allCookies2)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish multi-block: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	// Verify the stored document has all blocks
	var workingDocJSON string
	app.DB.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'article' AND entity_id = ? AND stage = 'published' AND locale = 'en'`, id).Scan(&workingDocJSON) //nolint:errcheck
	if !strings.Contains(workingDocJSON, "First paragraph text.") {
		t.Error("published document missing rich_text block content")
	}
	if !strings.Contains(workingDocJSON, "Section Heading") {
		t.Error("published document missing heading block content")
	}
	if !strings.Contains(workingDocJSON, "A memorable quote.") {
		t.Error("published document missing quote block content")
	}

	// Public page should render every block type
	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr = adminGetPage(t, app, "/en/news/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news/%s: status = %d, want 200", slug, rr.Code)
	}
	body = rr.Body.String()
	if !strings.Contains(body, "First paragraph text.") {
		t.Errorf("public page missing rich_text content\ngot: %s", body)
	}
	if !strings.Contains(body, "Section Heading") {
		t.Errorf("public page missing heading content\ngot: %s", body)
	}
	if !strings.Contains(body, "A memorable quote.") {
		t.Errorf("public page missing quote content\ngot: %s", body)
	}
	if !strings.Contains(body, "Author Name") {
		t.Errorf("public page missing quote attribution\ngot: %s", body)
	}
}

// FLIPPED BY: T5 Article Publish
func TestArticles_publishRejectsImageBlockWithoutAltOrDecorative(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Image Alt Gate", "<p>test</p>")

	// Publish is one act (ADR-0043): the image-alt check runs on the stored
	// Working Copy, never a posted body, so the document under test is
	// autosaved first. A rich_text block carries the Visible Text so the
	// no_visible_text rule (checked first) never masks the image_alt rule.
	rev := fixtureArticleRev(t, app, cookies, id)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	badJSON := `{"schema":1,"title":"Image Alt Gate","blocks":[{"id":"ia000000-0000-4000-8000-000000000001","type":"rich_text","html":"<p>test</p>"},{"id":"ia000000-0000-4000-8000-000000000002","type":"image","src":"/uploads/abc.jpg","alt":"","decorative":false,"title":"","caption":""}]}`
	status, body := oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies, badJSON, rev)
	if status != http.StatusOK {
		t.Fatalf("autosave bad image: status = %d, want 200\nbody: %s", status, body)
	}
	var autosaveResp struct {
		Rev int `json:"rev"`
	}
	if err := json.Unmarshal([]byte(body), &autosaveResp); err != nil {
		t.Fatalf("decode autosave response: %v", err)
	}
	rev = autosaveResp.Rev

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken}, "rev": {strconv.Itoa(rev)},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish with bad image: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}
	wantLocation := "/admin/articles/" + itoa(id) + "/edit?publish=image_alt"
	if got := rr.Header().Get("Location"); got != wantLocation {
		t.Errorf("Location = %q, want %q", got, wantLocation)
	}
	var status2 string
	app.DB.QueryRow(`SELECT status FROM articles WHERE id = ?`, id).Scan(&status2) //nolint:errcheck
	if status2 != "draft" {
		t.Errorf("publish refused but status = %q, want 'draft'", status2)
	}

	// Autosave decorative=true -- should publish fine.
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	decorativeJSON := `{"schema":1,"title":"Image Alt Gate","blocks":[{"id":"ia000000-0000-4000-8000-000000000003","type":"rich_text","html":"<p>test</p>"},{"id":"ia000000-0000-4000-8000-000000000004","type":"image","src":"/uploads/abc.jpg","alt":"","decorative":true,"title":"","caption":""}]}`
	status, body = oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies, decorativeJSON, rev)
	if status != http.StatusOK {
		t.Fatalf("autosave decorative image: status = %d, want 200\nbody: %s", status, body)
	}
	if err := json.Unmarshal([]byte(body), &autosaveResp); err != nil {
		t.Fatalf("decode autosave response: %v", err)
	}
	rev = autosaveResp.Rev

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr2 := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken}, "rev": {strconv.Itoa(rev)},
	}, allCookies)
	if rr2.Code != http.StatusSeeOther {
		t.Fatalf("publish with decorative image: status = %d, want 303\nbody: %s", rr2.Code, rr2.Body.String())
	}
	if got := rr2.Header().Get("Location"); got != "/admin/articles/"+itoa(id)+"/edit" {
		t.Errorf("Location = %q, want no refusal code", got)
	}

	// Autosave alt text present -- a re-publish should work too.
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	altJSON := `{"schema":1,"title":"Image Alt Gate","blocks":[{"id":"ia000000-0000-4000-8000-000000000005","type":"rich_text","html":"<p>test</p>"},{"id":"ia000000-0000-4000-8000-000000000006","type":"image","src":"/uploads/abc.jpg","alt":"Description","decorative":false,"title":"","caption":""}]}`
	status, body = oracleCDAutosaveJSON(t, app, "/admin/articles/"+itoa(id)+"/autosave", csrfToken, allCookies, altJSON, rev)
	if status != http.StatusOK {
		t.Fatalf("autosave alt-text image: status = %d, want 200\nbody: %s", status, body)
	}
	if err := json.Unmarshal([]byte(body), &autosaveResp); err != nil {
		t.Fatalf("decode autosave response: %v", err)
	}
	rev = autosaveResp.Rev

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr3 := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken}, "rev": {strconv.Itoa(rev)},
	}, allCookies)
	if rr3.Code != http.StatusSeeOther {
		t.Fatalf("publish with alt text: status = %d, want 303\nbody: %s", rr3.Code, rr3.Body.String())
	}
	if got := rr3.Header().Get("Location"); got != "/admin/articles/"+itoa(id)+"/edit" {
		t.Errorf("Location = %q, want no refusal code", got)
	}
}

func TestArticles_staging_discardOnDraftFails(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Draft No Discard", "<p>Body</p>")

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/discard", url.Values{
		"csrf_token": {csrfToken},
	}, allCookies)
	if rr.Code != http.StatusInternalServerError {
		t.Errorf("discard on draft: status = %d, want 500\nbody: %s", rr.Code, rr.Body.String())
	}
}

// TestArticles_imageUpload_contentAddressed asserts that uploading the same
// bytes to the hero endpoint returns the same content-addressed path (idempotent).
func TestArticles_imageUpload_contentAddressed(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Content-Addressed Hero", "<p>Body</p>")

	imgContent := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	wantPath := "/uploads/" + sha256Hex(imgContent) + ".png"

	// First upload
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	body, contentType, _ := multipartFileUpload("image", "img.png", imgContent, url.Values{
		"csrf_token": {csrfToken2},
		"title":      {"Content-Addressed Hero"},
		"body":       {"<p>Body</p>"},
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), body)
	req.Header.Set("Content-Type", contentType)
	for _, c := range allCookies2 {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("first upload: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	var imagePath string
	app.DB.QueryRow(`SELECT COALESCE(image_path,'') FROM articles WHERE id = ?`, id).Scan(&imagePath)
	if imagePath != wantPath {
		t.Errorf("after first upload: image_path = %q, want %q", imagePath, wantPath)
	}

	// Second upload with same bytes — path should be identical
	csrfToken3, allCookies3 := getCSRFTokenWithCookies(t, app, cookies)
	body2, contentType2, _ := multipartFileUpload("image", "other.png", imgContent, url.Values{
		"csrf_token": {csrfToken3},
		"title":      {"Content-Addressed Hero"},
		"body":       {"<p>Body</p>"},
	})
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), body2)
	req2.Header.Set("Content-Type", contentType2)
	for _, c := range allCookies3 {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusSeeOther {
		t.Fatalf("second upload: status = %d, want 303\nbody: %s", rr2.Code, rr2.Body.String())
	}

	var imagePath2 string
	app.DB.QueryRow(`SELECT COALESCE(image_path,'') FROM articles WHERE id = ?`, id).Scan(&imagePath2)
	if imagePath2 != wantPath {
		t.Errorf("after second upload: image_path = %q, want %q", imagePath2, wantPath)
	}
}

// TestArticles_imageUpload_rejectsDisallowedType asserts that the hero endpoint
// refuses a file whose sniffed type is outside the allowlist.
func TestArticles_imageUpload_rejectsDisallowedType(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Reject SVG Hero", "<p>Body</p>")

	svgContent := []byte(`<?xml version="1.0"?><svg></svg>`)

	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	body, contentType, _ := multipartFileUpload("image", "image.svg", svgContent, url.Values{
		"csrf_token": {csrfToken2},
		"title":      {"Reject SVG Hero"},
		"body":       {"<p>Body</p>"},
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), body)
	req.Header.Set("Content-Type", contentType)
	for _, c := range allCookies2 {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("SVG upload: status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "unsupported") {
		t.Errorf("response should explain rejection, got: %s", rr.Body.String())
	}

	var imagePath string
	app.DB.QueryRow(`SELECT COALESCE(image_path,'') FROM articles WHERE id = ?`, id).Scan(&imagePath)
	if imagePath != "" {
		t.Errorf("image_path should remain empty after rejected upload, got %q", imagePath)
	}
}

// TestArticles_imageUpload_rejectsOver10MB asserts that the hero endpoint
// refuses a file whose body exceeds 10MB.
func TestArticles_imageUpload_rejectsOver10MB(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Oversized Hero", "<p>Body</p>")

	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("csrf_token", csrfToken2)
	w.WriteField("title", "Oversized Hero")
	w.WriteField("body", "<p>Body</p>")
	part, err := w.CreateFormFile("image", "test.jpg")
	if err != nil {
		t.Fatal(err)
	}
	part.Write([]byte{0xFF, 0xD8})
	padding := make([]byte, 10<<20)
	part.Write(padding)
	w.Close()

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	for _, c := range allCookies2 {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnprocessableEntity && rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload: status = %d, want 422 or 413\nbody: %s", rr.Code, rr.Body.String())
	}
}

// TestArticles_imageUpload_doesNotChangePublishedPath asserts that re-uploading
// a hero image on a published Article does not change the published_image_path
// until the next Publish — the content-addressed structure kills the ID-based
// overwrite defect.
func TestArticles_imageUpload_doesNotChangePublishedPath(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Published Image Path", "<p>Body</p>")

	// Upload first hero image
	firstImg := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	firstPath := "/uploads/" + sha256Hex(firstImg) + ".png"

	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	body, contentType, _ := multipartFileUpload("image", "first.png", firstImg, url.Values{
		"csrf_token": {csrfToken2},
		"title":      {"Published Image Path"},
		"body":       {"<p>Body</p>"},
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), body)
	req.Header.Set("Content-Type", contentType)
	for _, c := range allCookies2 {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("first image upload: status = %d, want 303", rr.Code)
	}

	// Publish to freeze published_image_path
	rr2 := fixturePublishArticle(t, app, cookies, id)
	if rr2.Code != http.StatusSeeOther {
		t.Fatalf("publish: status = %d, want 303\nbody: %s", rr2.Code, rr2.Body.String())
	}

	var pubImagePath string
	app.DB.QueryRow(`SELECT COALESCE(published_image_path,'') FROM articles WHERE id = ?`, id).Scan(&pubImagePath)
	if pubImagePath != firstPath {
		t.Errorf("published_image_path = %q, want %q", pubImagePath, firstPath)
	}

	// Upload a different hero image (different bytes)
	secondImg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46}
	secondPath := "/uploads/" + sha256Hex(secondImg) + ".jpg"

	csrfToken4, allCookies4 := getCSRFTokenWithCookies(t, app, cookies)
	body2, contentType2, _ := multipartFileUpload("image", "second.jpg", secondImg, url.Values{
		"csrf_token": {csrfToken4},
		"title":      {"Published Image Path"},
		"body":       {"<p>Body</p>"},
	})
	rr3 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), body2)
	req2.Header.Set("Content-Type", contentType2)
	for _, c := range allCookies4 {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr3, req2)
	if rr3.Code != http.StatusSeeOther {
		t.Fatalf("second image upload: status = %d, want 303", rr3.Code)
	}

	// Working copy image_path should have changed
	var imagePath string
	app.DB.QueryRow(`SELECT COALESCE(image_path,'') FROM articles WHERE id = ?`, id).Scan(&imagePath)
	if imagePath != secondPath {
		t.Errorf("image_path = %q, want %q", imagePath, secondPath)
	}

	// Published image_path must NOT have changed
	var pubImagePath2 string
	app.DB.QueryRow(`SELECT COALESCE(published_image_path,'') FROM articles WHERE id = ?`, id).Scan(&pubImagePath2)
	if pubImagePath2 != firstPath {
		t.Errorf("published_image_path changed from %q to %q — content-addressed defect!", firstPath, pubImagePath2)
	}
}

// TestArticles_imageUpload_rejectsEmptyFile asserts that the hero endpoint
// refuses an empty file.
func TestArticles_imageUpload_rejectsEmptyFile(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	id := fixtureCreateArticle(t, app, cookies, "Empty Hero", "<p>Body</p>")

	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	body, contentType, _ := multipartFileUpload("image", "empty.jpg", []byte{}, url.Values{
		"csrf_token": {csrfToken2},
		"title":      {"Empty Hero"},
		"body":       {"<p>Body</p>"},
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), body)
	req.Header.Set("Content-Type", contentType)
	for _, c := range allCookies2 {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty upload: status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
	}
}
