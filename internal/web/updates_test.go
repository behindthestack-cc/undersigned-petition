package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

func TestUpdates_requiresAuth(t *testing.T) {
	app := testhelper.NewApp(t)

	for _, path := range []string{"/admin/updates", "/admin/updates/new"} {
		rr := adminGetPage(t, app, path, nil)
		if rr.Code != http.StatusSeeOther {
			t.Errorf("GET %s without auth: status = %d, want 303", path, rr.Code)
		}
	}
}

func TestUpdates_createDraft(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"title":      {"My First Update"},
		"body":       {"<p>Hello world</p>"},
	}
	rr := postForm(app, "/admin/updates", form, allCookies)
	// Should redirect to the edit page
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/updates: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	// Verify a draft row was created
	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM updates WHERE title = 'My First Update' AND status = 'draft'`).Scan(&count) //nolint:errcheck
	if count != 1 {
		t.Errorf("updates draft count = %d, want 1", count)
	}
}

func TestUpdates_draftNotPublic(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Create a draft
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Secret Draft"},
		"body":       {"<p>Not yet published</p>"},
	}
	postForm(app, "/admin/updates", form, allCookies)

	// The public updates index should be empty
	rr := adminGetPage(t, app, "/updates", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /updates: status = %d, want 200", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "Secret Draft") {
		t.Errorf("draft should not appear on public updates index\ngot: %s", rr.Body.String())
	}

	// A direct slug request should 404 (no slug assigned to drafts)
	rr2 := adminGetPage(t, app, "/updates/secret-draft", nil)
	if rr2.Code != http.StatusNotFound {
		t.Errorf("GET /updates/secret-draft: status = %d, want 404", rr2.Code)
	}
}

func TestUpdates_publish(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Create a draft
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Published Update"},
		"body":       {"<p>This is now live</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM updates WHERE title = 'Published Update'`).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("update not created")
	}

	// Publish it
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/updates/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/updates/%d/publish: status = %d, want 303\nbody: %s", id, rr.Code, rr.Body.String())
	}

	// Verify status changed
	var status string
	app.DB.QueryRow(`SELECT status FROM updates WHERE id = ?`, id).Scan(&status) //nolint:errcheck
	if status != "published" {
		t.Errorf("update status = %q, want 'published'", status)
	}
}

func TestUpdates_slugFrozenOnPublish(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Create and publish
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Slug Test Update"},
		"body":       {"<p>Content</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM updates WHERE title = 'Slug Test Update'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
	}, allCookies)

	var slug string
	app.DB.QueryRow(`SELECT COALESCE(slug,'') FROM updates WHERE id = ?`, id).Scan(&slug) //nolint:errcheck
	if slug == "" {
		t.Fatal("slug should be set after publish")
	}
	if slug != "slug-test-update" {
		t.Errorf("slug = %q, want 'slug-test-update'", slug)
	}

	// Edit the title and re-publish — slug must not change
	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates/"+itoa(id), url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Different Title Now"},
		"body":       {"<p>Updated content</p>"},
	}, allCookies)

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
	}, allCookies)

	var slugAfterEdit string
	app.DB.QueryRow(`SELECT COALESCE(slug,'') FROM updates WHERE id = ?`, id).Scan(&slugAfterEdit) //nolint:errcheck
	if slugAfterEdit != slug {
		t.Errorf("slug changed after re-publish: before=%q after=%q", slug, slugAfterEdit)
	}
}

func TestUpdates_publicIndexShowsPublished(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Create and publish an update
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Public News"},
		"body":       {"<p>Something happened</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM updates WHERE title = 'Public News'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
	}, allCookies)

	// Public index should show the update
	rr := adminGetPage(t, app, "/updates", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /updates: status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Public News") {
		t.Errorf("public updates page missing 'Public News'\ngot: %s", rr.Body.String())
	}
}

func TestUpdates_publicDetail(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Detail Test"},
		"body":       {"<p>Update body text</p>"},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM updates WHERE title = 'Detail Test'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
	}, allCookies)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM updates WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := adminGetPage(t, app, "/updates/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /updates/%s: status = %d, want 200\nbody: %s", slug, rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Detail Test") {
		t.Errorf("update detail page missing title\ngot: %s", body)
	}
	if !strings.Contains(body, "Update body text") {
		t.Errorf("update detail page missing body text\ngot: %s", body)
	}
}

func TestUpdates_sanitizationStripsScript(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	xssBody := `<p>Hello</p><script>alert('xss')</script><p>World</p>`

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"XSS Test"},
		"body":       {xssBody},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM updates WHERE title = 'XSS Test'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
	}, allCookies)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM updates WHERE id = ?`, id).Scan(&slug) //nolint:errcheck

	rr := adminGetPage(t, app, "/updates/"+slug, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /updates/%s: status = %d", slug, rr.Code)
	}

	// The script tag must not appear in the rendered page
	if strings.Contains(rr.Body.String(), "<script>") {
		t.Errorf("rendered page contains <script> tag — sanitization failed\ngot: %s", rr.Body.String())
	}
	// Legitimate content should still be present
	if !strings.Contains(rr.Body.String(), "Hello") {
		t.Errorf("rendered page missing legitimate content\ngot: %s", rr.Body.String())
	}
}

func TestUpdates_auditLog(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Audit Update"},
		"body":       {"<p>Audited</p>"},
	}, allCookies)

	// Check save audit entry
	var saveCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'update_saved'`).Scan(&saveCount) //nolint:errcheck
	if saveCount != 1 {
		t.Errorf("audit_log update_saved count = %d, want 1", saveCount)
	}

	var id int64
	app.DB.QueryRow(`SELECT id FROM updates WHERE title = 'Audit Update'`).Scan(&id) //nolint:errcheck

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
	}, allCookies)

	var publishCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'update_published'`).Scan(&publishCount) //nolint:errcheck
	if publishCount != 1 {
		t.Errorf("audit_log update_published count = %d, want 1", publishCount)
	}
}

func TestUpdates_adminListPage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/updates", url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Listed Update"},
		"body":       {"<p>body</p>"},
	}, allCookies)

	rr := adminGetPage(t, app, "/admin/updates", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/updates: status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Listed Update") {
		t.Errorf("admin updates page missing 'Listed Update'\ngot: %s", rr.Body.String())
	}
}

// itoa converts int64 to string (avoids importing strconv in test file).
func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
