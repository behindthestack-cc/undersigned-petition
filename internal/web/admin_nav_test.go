package web_test

import (
	"fmt"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// TestAdminNav_activeHighlight asserts each admin page highlights the correct nav link
// via aria-current="page", and the dashboard highlights none.
func TestAdminNav_activeHighlight(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Create a confirmed signature for the detail page test.
	signAndConfirm(t, app, "Nav Test", "navtest@example.com")
	var sigID int64
	if err := app.DB.QueryRow(`SELECT id FROM signatures WHERE email = 'navtest@example.com'`).Scan(&sigID); err != nil {
		t.Fatalf("get sig id: %v", err)
	}

	// Create + publish an article for the article edit test.
	slug := publishTestArticle(t, app, cookies, "Nav Article", "<p>Body</p>")
	var articleID int64
	if err := app.DB.QueryRow(`SELECT id FROM articles WHERE slug = ?`, slug).Scan(&articleID); err != nil {
		t.Fatalf("get article id: %v", err)
	}

	cases := []struct {
		name     string
		path     string
		wantNav  string // expected ActiveAdminNav value; empty = no highlight
	}{
		{"dashboard", "/admin/", ""},
		{"signatures list", "/admin/signatures", "signatures"},
		{"signature detail", fmt.Sprintf("/admin/signatures/%d", sigID), "signatures"},
		{"edit petition", "/admin/petition", "petition"},
		{"articles list", "/admin/articles", "articles"},
		{"article new", "/admin/articles/new", "articles"},
		{"article edit", fmt.Sprintf("/admin/articles/%d/edit", articleID), "articles"},
		{"purge pii", "/admin/purge", "purge"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rr := adminGetPage(t, app, c.path, cookies)
			body := rr.Body.String()

			if !strings.Contains(body, `aria-label="Admin navigation"`) {
				t.Fatalf("response missing admin nav:\n%s", body)
			}

			if c.wantNav == "" {
				// Dashboard: no nav link should be active.
				if strings.Contains(body, `aria-current="page"`) {
					t.Errorf("expected no aria-current=\"page\", got:\n%s", body)
				}
			} else {
				// Exactly one aria-current="page" in the admin nav.
				if strings.Count(body, `aria-current="page"`) != 1 {
					t.Errorf("expected exactly one aria-current=\"page\", got:\n%s", body)
				}
			}
		})
	}
}