package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// publishTestArticle creates and publishes an article, returning its slug.
func publishTestArticle(t *testing.T, app *testhelper.App, cookies []*http.Cookie, title, body string) string {
	t.Helper()
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken},
		"title":      {title},
		"body":       {body},
	}, allCookies)

	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = ?`, title).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatalf("article %q not created", title)
	}

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken},
		"title":      {title},
		"body":       {body},
	}, allCookies)

	var slug string
	app.DB.QueryRow(`SELECT slug FROM articles WHERE id = ?`, id).Scan(&slug) //nolint:errcheck
	if slug == "" {
		t.Fatalf("article %q has no slug after publish", title)
	}
	return slug
}

// TestSiteHeader_presentOnPublicPages checks the header + nav links render on the petition,
// news index, and article detail pages.
func TestSiteHeader_presentOnPublicPages(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	slug := publishTestArticle(t, app, cookies, "Header Test Article", "<p>Body</p>")

	wantLinks := []string{`href="/en/"`, `href="/en/news"`, `href="/en/contact"`}

	for _, path := range []string{"/en/", "/en/news", "/en/news/" + slug} {
		rr := adminGetPage(t, app, path, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200", path, rr.Code)
		}
		body := rr.Body.String()
		if !strings.Contains(body, `aria-label="Primary navigation"`) {
			t.Errorf("GET %s: body missing site header\ngot: %s", path, body)
		}
		if !strings.Contains(body, "Petition</a>") {
			t.Errorf("GET %s: body missing Petition wordmark", path)
		}
		for _, link := range wantLinks {
			if !strings.Contains(body, link) {
				t.Errorf("GET %s: body missing nav link %q", path, link)
			}
		}
	}
}

// TestSiteHeader_mutuallyExclusiveWithAdminTopbar checks the admin topbar never appears for an
// anonymous request to a public page, and the site header never appears on an admin page.
func TestSiteHeader_mutuallyExclusiveWithAdminTopbar(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/en/", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /: status = %d, want 200", rr.Code)
	}
	if strings.Contains(rr.Body.String(), `aria-label="Admin navigation"`) {
		t.Errorf("anonymous GET /: admin topbar should not render\ngot: %s", rr.Body.String())
	}

	rr2 := adminGetPage(t, app, "/admin/signatures", cookies)
	if rr2.Code != http.StatusOK {
		t.Fatalf("GET /admin/signatures: status = %d, want 200", rr2.Code)
	}
	if strings.Contains(rr2.Body.String(), `aria-label="Primary navigation"`) {
		t.Errorf("GET /admin/signatures: public site header should not render\ngot: %s", rr2.Body.String())
	}
}

// TestSiteHeader_activeNavHighlighting checks aria-current="page" marks the right link per page.
func TestSiteHeader_activeNavHighlighting(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	slug := publishTestArticle(t, app, cookies, "Active Nav Article", "<p>Body</p>")

	cases := []struct {
		path string
	}{
		{"/en/"},
		{"/en/news"},
		{"/en/news/" + slug},
	}

	for _, c := range cases {
		rr := adminGetPage(t, app, c.path, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200", c.path, rr.Code)
		}
		body := rr.Body.String()
		if strings.Count(body, `aria-current="page"`) != 2 {
			t.Errorf("GET %s: expected exactly one aria-current=\"page\"\ngot: %s", c.path, body)
		}
	}
}

// TestSiteHeader_noAdHocBackLinks checks the News index and Article templates no longer carry
// the old ad-hoc back links now that the global header provides navigation.
func TestSiteHeader_noAdHocBackLinks(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	slug := publishTestArticle(t, app, cookies, "Back Link Article", "<p>Body</p>")

	rr := adminGetPage(t, app, "/en/news", nil)
	if strings.Contains(rr.Body.String(), "Back to petition") {
		t.Errorf("GET /news: ad-hoc back link should be removed\ngot: %s", rr.Body.String())
	}

	rr2 := adminGetPage(t, app, "/en/news/"+slug, nil)
	if strings.Contains(rr2.Body.String(), "All articles") {
		t.Errorf("GET /news/%s: ad-hoc back link should be removed\ngot: %s", slug, rr2.Body.String())
	}
}
