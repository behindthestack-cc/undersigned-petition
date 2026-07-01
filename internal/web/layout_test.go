package web_test

import (
	"net/http"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// TestAdminLayout_sharedNavLinksOnAllPages checks the shared admin nav is present across admin pages.
func TestAdminLayout_sharedNavLinksOnAllPages(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	pages := []string{"/admin/", "/admin/signatures", "/admin/petition"}

	wantLinks := []string{
		`href="/admin/"`,
		`href="/admin/signatures"`,
		`href="/admin/petition"`,
		`href="/admin/articles"`,
	}

	for _, path := range pages {
		rr := adminGetPage(t, app, path, cookies)
		if rr.Code != http.StatusOK {
			t.Errorf("GET %s: status = %d, want 200", path, rr.Code)
			continue
		}
		body := rr.Body.String()
		for _, link := range wantLinks {
			if !strings.Contains(body, link) {
				t.Errorf("GET %s: body missing shared nav link %q", path, link)
			}
		}
	}
}

// TestAdminLayout_logoutInSharedNav checks logout form appears on non-login admin pages.
func TestAdminLayout_logoutInSharedNav(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	for _, path := range []string{"/admin/signatures", "/admin/petition", "/admin/articles"} {
		rr := adminGetPage(t, app, path, cookies)
		if rr.Code != http.StatusOK {
			t.Errorf("GET %s: status = %d, want 200", path, rr.Code)
			continue
		}
		body := rr.Body.String()
		if !strings.Contains(body, `action="/admin/logout"`) {
			t.Errorf("GET %s: body missing logout form in shared nav", path)
		}
		if !strings.Contains(body, testhelper.TestAdminEmail) {
			t.Errorf("GET %s: body missing admin email in shared nav", path)
		}
	}
}
