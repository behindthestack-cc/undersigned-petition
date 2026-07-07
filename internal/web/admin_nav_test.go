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
		name    string
		path    string
		wantNav string // expected ActiveAdminNav value; empty = no highlight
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
				// Two aria-current="page" — one on the desktop inline link, one on the mobile sheet link.
				if strings.Count(body, `aria-current="page"`) != 2 {
					t.Errorf("expected two aria-current=\"page\" (desktop + mobile sheet), got:\n%s", body)
				}
			}
		})
	}
}

// TestAdminNav_mobileSheetRenders asserts every admin page renders the hamburger toggle
// and the full-screen mobile sheet with four nav links, the admin locale switch
// (form POST /admin/locale with <select name="lang">), the admin email, and the logout form.
func TestAdminNav_mobileSheetRenders(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	cases := []struct {
		name string
		path string
	}{
		{"dashboard", "/admin/"},
		{"signatures", "/admin/signatures"},
		{"edit petition", "/admin/petition"},
		{"articles", "/admin/articles"},
		{"purge pii", "/admin/purge"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rr := adminGetPage(t, app, c.path, cookies)
			body := rr.Body.String()

			// Toggle button with correct attributes
			if !strings.Contains(body, `aria-controls="admin-sheet"`) {
				t.Errorf("response missing aria-controls=\"admin-sheet\":\n%s", body)
			}
			if !strings.Contains(body, `:aria-expanded="open"`) {
				t.Errorf("response missing :aria-expanded=\"open\" Alpine binding:\n%s", body)
			}
			if !strings.Contains(body, `aria-label="Toggle admin menu"`) {
				t.Errorf("response missing accessible toggle label:\n%s", body)
			}

			// Mobile sheet container
			if !strings.Contains(body, `id="admin-sheet"`) {
				t.Errorf("response missing mobile sheet id=\"admin-sheet\":\n%s", body)
			}
			if !strings.Contains(body, `x-cloak`) {
				t.Errorf("response missing x-cloak on sheet:\n%s", body)
			}

			// Four nav links in the sheet
			for _, link := range []string{"/admin/signatures", "/admin/petition", "/admin/articles", "/admin/purge"} {
				if !strings.Contains(body, `href="`+link+`"`) {
					t.Errorf("sheet missing link %q:\n%s", link, body)
				}
			}

			// Locale switch form in the sheet (after nav links, before email + logout)
			if !strings.Contains(body, `action="/admin/locale"`) {
				t.Errorf("sheet missing locale switch form:\n%s", body)
			}
			if !strings.Contains(body, `<select name="lang"`) {
				t.Errorf("sheet missing locale <select name=\"lang\">:\n%s", body)
			}
			for _, opt := range []string{"English", "Deutsch", "Français"} {
				if !strings.Contains(body, opt) {
					t.Errorf("sheet missing locale option %q:\n%s", opt, body)
				}
			}

			// Admin email rendered
			if !strings.Contains(body, "admin@example.com") {
				t.Errorf("sheet missing admin email:\n%s", body)
			}

			// Logout form present
			if !strings.Contains(body, `action="/admin/logout"`) {
				t.Errorf("sheet missing logout form:\n%s", body)
			}
		})
	}
}
