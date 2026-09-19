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
	"strings"
	"testing"
	"time"

	"petition/internal/testhelper"
)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Secret Draft"},
		"body":       {"<p>Not yet published</p>"},
	}
	postForm(app, "/admin/articles", form, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Published Article"},
		"body":       {"<p>This is now live</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Published Article'`).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("article not created")
	}

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Published Article"},
		"body":       {"<p>This is now live</p>"},
	}, allCookies)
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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Slug Test Article"},
		"body":       {"<p>Content</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Slug Test Article'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Slug Test Article"},
		"body":       {"<p>Content</p>"},
	}, allCookies)

	var slug string
	app.DB.QueryRow(`SELECT COALESCE(slug,'') FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck
	if slug == "" {
		t.Fatal("slug should be set after publish")
	}
	if slug != "slug-test-article" {
		t.Errorf("slug = %q, want 'slug-test-article'", slug)
	}

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Different Title Now"},
		"body":       {"<p>Updated content</p>"},
	}, allCookies)

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Different Title Now"},
		"body":       {"<p>Updated content</p>"},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Public News"},
		"body":       {"<p>Something happened</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Public News'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Public News"},
		"body":       {"<p>Something happened</p>"},
	}, allCookies)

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
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Excerpt Test"},
		"body":       {longBody},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Excerpt Test'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Excerpt Test"},
		"body":       {longBody},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Detail Test"},
		"body":       {"<p>Article body text</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Detail Test'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Detail Test"},
		"body":       {"<p>Article body text</p>"},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Typography Test"},
		"body":       {"<p>Article body text</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Typography Test'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Typography Test"},
		"body":       {"<p>Article body text</p>"},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"XSS Test"},
		"body":       {xssBody},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'XSS Test'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"XSS Test"},
		"body":       {xssBody},
	}, allCookies)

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

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Audit Article"},
		"body":       {"<p>Audited</p>"},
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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Edit Image Test"},
		"body":       {"<p>Has an image</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Edit Image Test'`).Scan(&id)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Listed Article"},
		"body":       {"<p>body</p>"},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Save Empty Test"},
		"body":       {"<p>Original content</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Save Empty Test'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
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

func TestArticles_publishEmptyBodyRejected(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Create article through the API
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Empty Publish"},
		"body":       {"<p>Content</p>"},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("create article: status = %d", rr.Code)
	}

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Empty Publish'`).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("article not created")
	}

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr = postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Empty Publish"},
		"body":       {""},
	}, allCookies)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("publish with empty body: status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
	}

	var status string
	app.DB.QueryRow(`SELECT status FROM articles WHERE id = ?`, id).Scan(&status) //nolint:errcheck
	if status != "draft" {
		t.Errorf("publish rejected but status changed to %q, want 'draft'", status)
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

func TestArticles_publishCommitsEditorContent(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Original Title"},
		"body":       {"<p>Original body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Original Title'`).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("article not created")
	}

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Original Title"},
		"body":       {"<p>Editor content typed just before publish</p>"},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	// Check body from working content_document (the editor content was saved before publish)
	var storedBody = getArticleBodyHTML(app.DB, id, "working")
	if storedBody != "<p>Editor content typed just before publish</p>" {
		t.Errorf("publish did not commit editor content: body = %q, want %q",
			storedBody, "<p>Editor content typed just before publish</p>")
	}

	var status string
	app.DB.QueryRow(`SELECT status FROM articles WHERE id = ?`, id).Scan(&status) //nolint:errcheck
	if status != "published" {
		t.Errorf("article status = %q, want 'published'", status)
	}
}

func TestArticles_publishRejectsEmptyBody(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Valid Title"},
		"body":       {"<p>Valid body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Valid Title'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Valid Title"},
		"body":       {""},
	}, allCookies)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("publish with empty body: status = %d, want 422", rr.Code)
	}

	// Body should remain unchanged
	var storedBody = getArticleBodyHTML(app.DB, id, "working")
	if storedBody != "<p>Valid body</p>" {
		t.Errorf("body changed after rejected publish: got %q, want %q", storedBody, "<p>Valid body</p>")
	}
}

func TestArticles_imageUploadCommitsEditorContent(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Image Upload Test"},
		"body":       {"<p>Original body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Image Upload Test'`).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("article not created")
	}

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	imgContent := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	body, contentType, _ := multipartFileUpload("image", "photo.png", imgContent, url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Image Upload Test"},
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
	if storedBody != "<p>Editor content typed just before image upload</p>" {
		t.Errorf("image upload did not commit editor content: body = %q, want %q",
			storedBody, "<p>Editor content typed just before image upload</p>")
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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Original Published"},
		"body":       {"<p>Original body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Original Published'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Original Published"},
		"body":       {"<p>Original body</p>"},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish: status = %d, want 303", rr.Code)
	}

	// Edit the working copy (without re-publishing)
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Edited Title"},
		"body":       {"<p>Edited body</p>"},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"First Publish"},
		"body":       {"<p>First body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'First Publish'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"First Publish"},
		"body":       {"<p>First body</p>"},
	}, allCookies)

	// Edit working copy
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Updated Title"},
		"body":       {"<p>Updated body</p>"},
	}, allCookies)

	// Publish changes (re-publish)
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Updated Title"},
		"body":       {"<p>Updated body</p>"},
	}, allCookies)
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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Original T"},
		"body":       {"<p>Original B</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Original T'`).Scan(&id) //nolint:errcheck

	// Publish
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Original T"},
		"body":       {"<p>Original B</p>"},
	}, allCookies)

	// Edit: change title but NOT body
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {"New Title"},
		"body":       {"<p>Original B</p>"},
	}, allCookies)

	// Publish changes
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"New Title"},
		"body":       {"<p>Original B</p>"},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Draft Only Article"},
		"body":       {"<p>Draft content</p>"},
	}, allCookies)

	rr := adminGetPage(t, app, "/en/news", nil)
	if strings.Contains(rr.Body.String(), "Draft Only Article") {
		t.Errorf("draft article should not appear on /news")
	}
}

func TestArticles_staging_firstPublishedAtFrozen(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Frozen Time"},
		"body":       {"<p>Body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Frozen Time'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Frozen Time"},
		"body":       {"<p>Body</p>"},
	}, allCookies)

	var firstPublishedAt time.Time
	app.DB.QueryRow(`SELECT published_at FROM articles WHERE id = ?`, id).Scan(&firstPublishedAt) //nolint:errcheck
	if firstPublishedAt.IsZero() {
		t.Fatal("first published_at should be set")
	}

	app.Clock.Advance(1 * time.Hour)

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Frozen Time"},
		"body":       {"<p>Updated body</p>"},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Dirty Article"},
		"body":       {"<p>Original</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Dirty Article'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Dirty Article"},
		"body":       {"<p>Original</p>"},
	}, allCookies)

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Edited Title"},
		"body":       {"<p>Edited body</p>"},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Clean Article"},
		"body":       {"<p>Clean</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Clean Article'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Clean Article"},
		"body":       {"<p>Clean</p>"},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Draft Only"},
		"body":       {"<p>Draft</p>"},
	}, allCookies)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Dirty Edit"},
		"body":       {"<p>Original</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Dirty Edit'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Dirty Edit"},
		"body":       {"<p>Original</p>"},
	}, allCookies)

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Dirty Edit"},
		"body":       {"<p>Edited body</p>"},
	}, allCookies)

	rr := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles/%d/edit: status = %d, want 200", id, rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Unpublished changes") {
		t.Errorf("edit page should show 'Unpublished changes' badge for dirty article\ngot: %s", body)
	}
	if !strings.Contains(body, "Publish changes") {
		t.Errorf("publish button should read 'Publish changes' for dirty published article\ngot: %s", body)
	}
}

func TestArticles_staging_editScreenUpToDate(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Clean Edit"},
		"body":       {"<p>Clean</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Clean Edit'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Clean Edit"},
		"body":       {"<p>Clean</p>"},
	}, allCookies)

	rr := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles/%d/edit: status = %d, want 200", id, rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "Unpublished changes") {
		t.Errorf("edit page should NOT show 'Unpublished changes' badge for clean published article\ngot: %s", body)
	}
	if !strings.Contains(body, "Up to date") {
		t.Errorf("publish button should read 'Up to date' for clean published article\ngot: %s", body)
	}
}

func TestArticles_staging_editScreenDraftShowsPublishLabel(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Draft Publish"},
		"body":       {"<p>Draft body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Draft Publish'`).Scan(&id) //nolint:errcheck

	rr := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/articles/%d/edit: status = %d, want 200", id, rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "Unpublished changes") {
		t.Errorf("edit page should NOT show 'Unpublished changes' badge for draft\ngot: %s", body)
	}
	if strings.Contains(body, "Publish changes") || strings.Contains(body, "Up to date") {
		t.Errorf("publish button should read 'Publish' for draft, got: %s", body)
	}
}

func TestArticles_staging_discardResetsWorkingCopy(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Discard Test"},
		"body":       {"<p>Original body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Discard Test'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Discard Test"},
		"body":       {"<p>Original body</p>"},
	}, allCookies)

	// Edit working copy
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Edited Title"},
		"body":       {"<p>Edited body</p>"},
	}, allCookies)

	// Verify working copy changed
	var sqlTitle string
	app.DB.QueryRow(`SELECT title FROM articles WHERE id = ?`, id).Scan(&sqlTitle) //nolint:errcheck
	if sqlTitle != "Edited Title" {
		t.Fatalf("working title = %q, want 'Edited Title' before discard", sqlTitle)
	}

	// Discard changes
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Multi-Block Article"},
		"body":       {"<p>Initial</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Multi-Block Article'`).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("article not created")
	}

	// Publish with a multi-block JSON document containing rich_text, heading, and quote blocks
	multiBlockJSON := `{"schema":1,"title":"Multi-Block Article","blocks":[{"id":"rb1","type":"rich_text","html":"<p>First paragraph text.</p>"},{"id":"hb1","type":"heading","text":"Section Heading","level":2},{"id":"qb1","type":"quote","text":"A memorable quote.","attribution":"Author Name"}]}`

	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken2},
		"title":      {"Multi-Block Article"},
		"body":       {multiBlockJSON},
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
	body := rr.Body.String()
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

func TestArticles_publishRejectsImageBlockWithoutAltOrDecorative(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Image Alt Gate"},
		"body":       {"<p>test</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Image Alt Gate'`).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("article not created")
	}

	// Publish with an image block that has no alt and is not decorative — should fail
	badJSON := `{"schema":1,"title":"Image Alt Gate","blocks":[{"id":"img1","type":"image","src":"/uploads/abc.jpg","alt":"","decorative":false,"title":"","caption":""}]}`
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken2},
		"title":      {"Image Alt Gate"},
		"body":       {badJSON},
	}, allCookies2)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("publish with bad image: status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "img1") {
		t.Errorf("response should name the offending block (img1), got: %s", rr.Body.String())
	}

	// Publish with decorative=true should work
	decorativeJSON := `{"schema":1,"title":"Image Alt Gate","blocks":[{"id":"img2","type":"image","src":"/uploads/abc.jpg","alt":"","decorative":true,"title":"","caption":""}]}`
	csrfToken3, allCookies3 := getCSRFTokenWithCookies(t, app, cookies)
	rr2 := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken3},
		"title":      {"Image Alt Gate"},
		"body":       {decorativeJSON},
	}, allCookies3)
	if rr2.Code != http.StatusSeeOther {
		t.Fatalf("publish with decorative image: status = %d, want 303\nbody: %s", rr2.Code, rr2.Body.String())
	}

	// Publish with alt text should work
	altJSON := `{"schema":1,"title":"Image Alt Gate","blocks":[{"id":"img3","type":"image","src":"/uploads/abc.jpg","alt":"Description","decorative":false,"title":"","caption":""}]}`
	csrfToken4, allCookies4 := getCSRFTokenWithCookies(t, app, cookies)
	rr3 := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken4},
		"title":      {"Image Alt Gate"},
		"body":       {altJSON},
	}, allCookies4)
	if rr3.Code != http.StatusSeeOther {
		t.Fatalf("publish with alt text: status = %d, want 303\nbody: %s", rr3.Code, rr3.Body.String())
	}
}

func TestArticles_staging_discardOnDraftFails(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Draft No Discard"},
		"body":       {"<p>Body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Draft No Discard'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Content-Addressed Hero"},
		"body":       {"<p>Body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Content-Addressed Hero'`).Scan(&id)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Reject SVG Hero"},
		"body":       {"<p>Body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Reject SVG Hero'`).Scan(&id)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Oversized Hero"},
		"body":       {"<p>Body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Oversized Hero'`).Scan(&id)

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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Published Image Path"},
		"body":       {"<p>Body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Published Image Path'`).Scan(&id)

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
	csrfToken3, allCookies3 := getCSRFTokenWithCookies(t, app, cookies)
	rr2 := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken3},
		"title":      {"Published Image Path"},
		"body":       {`{"schema":1,"title":"Published Image Path","blocks":[{"id":"b1","type":"rich_text","html":"<p>Body</p>"}]}`},
	}, allCookies3)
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

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Empty Hero"},
		"body":       {"<p>Body</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Empty Hero'`).Scan(&id)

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
