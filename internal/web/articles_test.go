package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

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

	rr := adminGetPage(t, app, "/news", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news: status = %d, want 200", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "Secret Draft") {
		t.Errorf("draft should not appear on public news index\ngot: %s", rr.Body.String())
	}

	rr2 := adminGetPage(t, app, "/news/secret-draft", nil)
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
	}, allCookies)

	rr := adminGetPage(t, app, "/news", nil)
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
	}, allCookies)

	rr := adminGetPage(t, app, "/news", nil)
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

	rr := adminGetPage(t, app, "/news", nil)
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
	}, allCookies)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := adminGetPage(t, app, "/news/"+slug, nil)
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
	}, allCookies)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := adminGetPage(t, app, "/news/"+slug, nil)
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
	}, allCookies)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := adminGetPage(t, app, "/news/"+slug, nil)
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
	}, allCookies)

	var publishCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_published'`).Scan(&publishCount) //nolint:errcheck
	if publishCount != 1 {
		t.Errorf("audit_log article_published count = %d, want 1", publishCount)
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

	var storedBody string
	app.DB.QueryRow(`SELECT body FROM articles WHERE id = ?`, id).Scan(&storedBody) //nolint:errcheck
	if storedBody != "<p>Original content</p>" {
		t.Errorf("body changed after rejected save: got %q, want %q", storedBody, "<p>Original content</p>")
	}
}

func TestArticles_publishEmptyBodyRejected(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	var id int64
	res, err := app.DB.Exec("INSERT INTO articles (title, body, status, created_at) VALUES ('Empty Publish', '', 'draft', ?)", app.Clock.Now())
	if err != nil {
		t.Fatalf("seed empty article: %v", err)
	}
	id, _ = res.LastInsertId()

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
	}, allCookies)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("publish with empty stored body: status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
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
