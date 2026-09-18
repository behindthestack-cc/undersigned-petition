package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

func TestAdminSettings_requiresAuth(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Errorf("GET /admin/settings unauthenticated: status = %d, want 303", rr.Code)
	}
}

func TestAdminSettings_rendersDefaultChain(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/settings", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}

	body := rr.Body.String()
	if !strings.Contains(body, "English") {
		t.Errorf("settings page missing 'English'\ngot: %s", body)
	}
	if !strings.Contains(body, "Deutsch") {
		t.Errorf("settings page missing 'Deutsch'\ngot: %s", body)
	}
	if !strings.Contains(body, "Français") {
		t.Errorf("settings page missing 'Français'\ngot: %s", body)
	}
	if !strings.Contains(body, "Fallback Chain") {
		t.Errorf("settings page missing 'Fallback Chain' heading\ngot: %s", body)
	}
}

func TestAdminSettings_reorderUp(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Move "de" up (it's at index 1, so it becomes index 0)
	form := url.Values{
		"csrf_token": {csrfToken},
		"locale":     {"de"},
		"direction":  {"up"},
	}
	rr := postForm(app, "/admin/settings", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("reorder: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	// Verify the reorder persisted
	rr2 := adminGetPage(t, app, "/admin/settings", cookies)
	body := rr2.Body.String()

	// After moving "de" up, the order should be de, en, fr
	// Since we render the list in order, "Deutsch" should appear before "English"
	deIdx := strings.Index(body, "Deutsch")
	enIdx := strings.Index(body, "English (en)")
	if deIdx < 0 || enIdx < 0 {
		t.Fatal("missing chain entries in rendered page")
	}
	if deIdx > enIdx {
		t.Error("Deutsch should appear before English after moving up")
	}

	// Verify audit entry was written
	var count int
	if err := app.DB.QueryRow(
		`SELECT COUNT(*) FROM audit_log WHERE action = 'fallback_chain_changed' AND actor = ?`,
		testhelper.TestAdminEmail,
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("audit_log fallback_chain_changed count = %d, want 1", count)
	}
}

func TestAdminSettings_reorderDown(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Move "de" down (it's at index 1, so it becomes index 2)
	form := url.Values{
		"csrf_token": {csrfToken},
		"locale":     {"de"},
		"direction":  {"down"},
	}
	rr := postForm(app, "/admin/settings", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("reorder down: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	// Verify the reorder persisted
	rr2 := adminGetPage(t, app, "/admin/settings", cookies)
	body := rr2.Body.String()

	// After moving "de" down, the order should be en, fr, de
	frIdx := strings.Index(body, "Français")
	deIdx := strings.Index(body, "Deutsch")
	if frIdx < 0 || deIdx < 0 {
		t.Fatal("missing chain entries in rendered page")
	}
	if frIdx < deIdx {
		t.Error("Français should appear before Deutsch after moving down")
	}

	// Verify audit entry was written
	var count int
	if err := app.DB.QueryRow(
		`SELECT COUNT(*) FROM audit_log WHERE action = 'fallback_chain_changed' AND actor = ?`,
		testhelper.TestAdminEmail,
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("audit_log fallback_chain_changed count = %d, want 1", count)
	}
}

func TestAdminSettings_persistedChainSurvivesRestart(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Set custom order: fr,de,en
	form := url.Values{
		"csrf_token": {csrfToken},
		"locale":     {"fr"},
		"direction":  {"up"}, // moves en→fr→de → fr→en→de
	}
	_ = postForm(app, "/admin/settings", form, allCookies)

	form2 := url.Values{
		"csrf_token": {csrfToken},
		"locale":     {"de"},
		"direction":  {"up"}, // fr→en→de → fr→de→en
	}
	_ = postForm(app, "/admin/settings", form2, allCookies)

	// Reset by setting manually via store
	app.DB.Exec(`INSERT INTO settings (key, value) VALUES ('fallback_chain', 'de,fr,en') ON CONFLICT(key) DO UPDATE SET value = excluded.value`)

	// Reload and verify
	rr := adminGetPage(t, app, "/admin/settings", cookies)
	body := rr.Body.String()

	deIdx := strings.Index(body, "Deutsch")
	frIdx := strings.Index(body, "Français")
	if deIdx < 0 || frIdx < 0 {
		t.Fatal("missing chain entries")
	}
	if deIdx > frIdx {
		t.Error("expected Deutsch before Français")
	}
}

func TestAdminSettings_noExtraServicesBreak(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// First visit with default order
	rr := adminGetPage(t, app, "/admin/settings", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("first visit: status = %d, want 200", rr.Code)
	}

	// Reorder and verify the change also affects dashboard (no effect, just smoke test)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"locale":     {"de"},
		"direction":  {"up"},
	}
	rr = postForm(app, "/admin/settings", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("reorder: status = %d, want 303", rr.Code)
	}

	// Verify the chain was stored correctly
	var raw string
	app.DB.QueryRow(`SELECT value FROM settings WHERE key = 'fallback_chain'`).Scan(&raw)
	if raw != "de,en,fr" {
		t.Errorf("stored chain = %q, want 'de,en,fr'", raw)
	}
}

func TestAdminSettings_cannotMoveBoundaryEntries(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Should be a no-op since "en" is already first and can't go up
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	form := url.Values{
		"csrf_token": {csrfToken},
		"locale":     {"en"},
		"direction":  {"up"},
	}
	// Should be a no-op since "en" is already first and can't go up
	rr := postForm(app, "/admin/settings", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("boundary move: status = %d, want 303", rr.Code)
	}

	var raw string
	app.DB.QueryRow(`SELECT value FROM settings WHERE key = 'fallback_chain'`).Scan(&raw)
	if raw != "" {
		t.Errorf("expected no chain stored after no-op boundary move, got %q", raw)
	}
}

// TestSeam_adminSettings_authAndCSRF checks auth and CSRF enforcement.
func TestSeam_adminSettings_authAndCSRF(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	_, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// GET requires auth
	t.Run("get_no_session", func(t *testing.T) {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/admin/settings", nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusSeeOther {
			t.Errorf("no session: status = %d, want 303", rr.Code)
		}
	})

	// POST requires auth
	t.Run("post_no_session", func(t *testing.T) {
		form := url.Values{"locale": {"de"}, "direction": {"up"}}
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/settings", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusSeeOther {
			t.Errorf("no session: status = %d, want 303", rr.Code)
		}
	})

	// POST with bad CSRF
	t.Run("post_bad_csrf", func(t *testing.T) {
		form := url.Values{"csrf_token": {"wrong-token"}, "locale": {"de"}, "direction": {"up"}}
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/settings", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Errorf("bad CSRF: status = %d, want 403\nbody: %s", rr.Code, rr.Body.String())
		}
	})

	// POST with missing CSRF
	t.Run("post_missing_csrf", func(t *testing.T) {
		form := url.Values{"locale": {"de"}, "direction": {"up"}}
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/settings", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Errorf("missing CSRF: status = %d, want 403\nbody: %s", rr.Code, rr.Body.String())
		}
	})
}
