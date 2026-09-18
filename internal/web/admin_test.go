package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"petition/internal/testhelper"
)

// adminLogin performs the admin login flow and returns the session cookie.
func adminLogin(t *testing.T, app *testhelper.App) []*http.Cookie {
	t.Helper()

	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"email":      {testhelper.TestAdminEmail},
		"password":   {testhelper.TestAdminPassword},
		"csrf_token": {csrfToken},
	}
	rr := postForm(app, "/admin/login", form, cookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("admin login: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}
	return rr.Result().Cookies()
}

func TestAdmin_loginPageRendered(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/login", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `action="/admin/login"`) {
		t.Error("login page missing login form")
	}
}

func TestAdmin_loginSuccess(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"email":      {testhelper.TestAdminEmail},
		"password":   {testhelper.TestAdminPassword},
		"csrf_token": {csrfToken},
	}
	rr := postForm(app, "/admin/login", form, cookies)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Location") != "/admin/" {
		t.Errorf("redirect = %q, want /admin/", rr.Header().Get("Location"))
	}

	var hasSession bool
	for _, c := range rr.Result().Cookies() {
		if c.Name == "session" {
			hasSession = true
		}
	}
	if !hasSession {
		t.Error("no session cookie set after login")
	}

	// Audit log records the successful login
	var count int
	if err := app.DB.QueryRow(
		`SELECT COUNT(*) FROM audit_log WHERE action = 'login_success' AND actor = ?`, testhelper.TestAdminEmail,
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("audit_log login_success count = %d, want 1", count)
	}
}

func TestAdmin_loginFailureWrongPassword(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"email":      {testhelper.TestAdminEmail},
		"password":   {"wrongpassword"},
		"csrf_token": {csrfToken},
	}
	rr := postForm(app, "/admin/login", form, cookies)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rr.Code)
	}
	// Generic error message — no user enumeration
	body := rr.Body.String()
	if !strings.Contains(body, "Invalid credentials") {
		t.Errorf("body missing 'Invalid credentials'\ngot: %s", body)
	}
	if strings.Contains(body, "wrong password") || strings.Contains(body, "not found") {
		t.Error("error message leaks user enumeration info")
	}

	// Audit log records the failure
	var count int
	if err := app.DB.QueryRow(
		`SELECT COUNT(*) FROM audit_log WHERE action = 'login_failed' AND actor = ?`, testhelper.TestAdminEmail,
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("audit_log login_failed count = %d, want 1", count)
	}
}

func TestAdmin_loginFailureUnknownEmail(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"email":      {"nobody@example.com"},
		"password":   {"whatever"},
		"csrf_token": {csrfToken},
	}
	rr := postForm(app, "/admin/login", form, cookies)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Invalid credentials") {
		t.Error("unknown email should return generic 'Invalid credentials'")
	}
}

func TestAdmin_loginThrottle(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	// Submit 3 failed logins
	for i := 0; i < 3; i++ {
		csrfToken, cookies := getCSRFToken(t, app)
		form := url.Values{
			"email":      {testhelper.TestAdminEmail},
			"password":   {"wrong"},
			"csrf_token": {csrfToken},
		}
		rr := postForm(app, "/admin/login", form, cookies)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i+1, rr.Code)
		}
	}

	// 4th attempt should be throttled even with the correct password
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"email":      {testhelper.TestAdminEmail},
		"password":   {testhelper.TestAdminPassword},
		"csrf_token": {csrfToken},
	}
	rr := postForm(app, "/admin/login", form, cookies)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("throttled attempt: status = %d, want 401", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Too many failed") {
		t.Errorf("throttle message missing\ngot: %s", rr.Body.String())
	}

	// After advancing clock past backoff window, login succeeds
	app.Clock.Advance(31 * time.Second)
	csrfToken2, cookies2 := getCSRFToken(t, app)
	form2 := url.Values{
		"email":      {testhelper.TestAdminEmail},
		"password":   {testhelper.TestAdminPassword},
		"csrf_token": {csrfToken2},
	}
	rr2 := postForm(app, "/admin/login", form2, cookies2)
	if rr2.Code != http.StatusSeeOther {
		t.Fatalf("after backoff: status = %d, want 303\nbody: %s", rr2.Code, rr2.Body.String())
	}
}

func TestAdmin_gateRedirectsUnauthenticated(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rr.Code)
	}
	if rr.Header().Get("Location") != "/admin/login" {
		t.Errorf("redirect = %q, want /admin/login", rr.Header().Get("Location"))
	}
}

func TestAdmin_dashboardAccessWithValidSession(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	sessionCookies := adminLogin(t, app)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	for _, c := range sessionCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), testhelper.TestAdminEmail) {
		t.Errorf("dashboard should show admin email\ngot: %s", rr.Body.String())
	}
}

func TestAdmin_logout(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	sessionCookies := adminLogin(t, app)

	// Get a CSRF token with the session cookies attached
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, sessionCookies)
	form := url.Values{"csrf_token": {csrfToken}}
	rr := postForm(app, "/admin/logout", form, allCookies)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("logout: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	// Session is now invalid — /admin/ redirects back to login
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	for _, c := range sessionCookies {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusSeeOther {
		t.Fatalf("after logout: status = %d, want 303", rr2.Code)
	}
}

// getCSRFTokenWithCookies gets a CSRF token while sending existing cookies.
func getCSRFTokenWithCookies(t *testing.T, app *testhelper.App, existing []*http.Cookie) (string, []*http.Cookie) {
	t.Helper()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	for _, c := range existing {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /: status = %d", rr.Code)
	}
	result := rr.Result()
	var allCookies []*http.Cookie
	allCookies = append(allCookies, existing...)
	allCookies = append(allCookies, result.Cookies()...)

	for _, c := range result.Cookies() {
		if c.Name == "csrf_token" {
			return c.Value, allCookies
		}
	}
	// Might already have csrf_token in existing
	for _, c := range existing {
		if c.Name == "csrf_token" {
			return c.Value, allCookies
		}
	}
	t.Fatal("no csrf_token cookie found")
	return "", nil
}

func TestAdmin_dashboardShowsConfirmedCountReadout(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	// Insert a confirmed signature so count is 1
	var petitionID, versionID int64
	app.DB.QueryRow(`SELECT id FROM petitions ORDER BY id LIMIT 1`).Scan(&petitionID)
	app.DB.QueryRow(`SELECT id FROM petition_versions WHERE petition_id = ? ORDER BY id LIMIT 1`, petitionID).Scan(&versionID)

	now := app.Clock.Now()
	app.DB.Exec(`INSERT INTO signatures (petition_id, petition_version_id, name, email, status, verification_method, created_at)
		VALUES (?, ?, 'Test', 'test@example.com', 'confirmed', 'email', ?)`,
		petitionID, versionID, now)
	app.DB.Exec(`UPDATE petitions SET confirmed_count = confirmed_count + 1 WHERE id = ?`, petitionID)

	sessionCookies := adminLogin(t, app)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	for _, c := range sessionCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("dashboard: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Confirmed Count") {
		t.Errorf("dashboard should contain Confirmed Count section:\n%s", body)
	}
	if !strings.Contains(body, "✓") {
		t.Errorf("dashboard should show synced indicator:\n%s", body)
	}
}

func TestAdmin_dashboardShowsDriftedWhenCorrupted(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	// Insert a confirmed signature
	var petitionID, versionID int64
	app.DB.QueryRow(`SELECT id FROM petitions ORDER BY id LIMIT 1`).Scan(&petitionID)
	app.DB.QueryRow(`SELECT id FROM petition_versions WHERE petition_id = ? ORDER BY id LIMIT 1`, petitionID).Scan(&versionID)

	now := app.Clock.Now()
	app.DB.Exec(`INSERT INTO signatures (petition_id, petition_version_id, name, email, status, verification_method, created_at)
		VALUES (?, ?, 'Test', 'test@example.com', 'confirmed', 'email', ?)`,
		petitionID, versionID, now)
	// But don't update confirmed_count — it stays 0 while actual is 1

	sessionCookies := adminLogin(t, app)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	for _, c := range sessionCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("dashboard: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "✗") {
		t.Errorf("dashboard should show drifted indicator when count is wrong:\n%s", body)
	}
}
