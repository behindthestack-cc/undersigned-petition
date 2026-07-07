package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/domain"
	"petition/internal/testhelper"
)

func TestPublicPage_rendersBodyAndCount(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}

	body := rr.Body.String()

	if !strings.Contains(body, testhelper.InitialPetitionBody) {
		t.Errorf("page does not contain petition body %q\ngot: %s", testhelper.InitialPetitionBody, body)
	}

	const wantCount = "0 people have signed"
	if !strings.Contains(body, wantCount) {
		t.Errorf("page does not contain %q\ngot: %s", wantCount, body)
	}
}

func TestPublicPage_rendersSignForm(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	body := rr.Body.String()
	if !strings.Contains(body, `action="/en/sign"`) {
		t.Error("page does not contain sign form")
	}
	if !strings.Contains(body, `name="csrf_token"`) {
		t.Error("form missing csrf_token field")
	}
	if !strings.Contains(body, `name="website"`) {
		t.Error("form missing honeypot field")
	}
}

func TestSign_happyPath(t *testing.T) {
	app := testhelper.NewApp(t)

	csrfToken, cookies := getCSRFToken(t, app)

	form := url.Values{
		"name":            {"Alice Supporter"},
		"email":           {"alice@example.com"},
		"country":         {"DE"},
		"profession":      {"Engineer"},
		"comment":         {"I agree"},
		"publish_consent": {"on"},
		"csrf_token":      {csrfToken},
	}

	rr := postForm(app, "/en/sign", form, cookies)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "check your email") {
		t.Errorf("response missing 'check your email'\ngot: %s", rr.Body.String())
	}

	// Pending signature created in DB
	var count int
	if err := app.DB.QueryRow(
		`SELECT COUNT(*) FROM signatures WHERE email=? AND status='pending'`,
		"alice@example.com",
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("pending signatures = %d, want 1", count)
	}

	// Worker delivers the email
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("Worker.Step: %v", err)
	}

	calls := app.Mailer.CallsTo("alice@example.com")
	if len(calls) == 0 {
		t.Fatal("Mailer spy: no calls to alice@example.com")
	}
	if calls[0].Kind != domain.EmailConfirmation {
		t.Errorf("email kind = %q, want confirmation", calls[0].Kind)
	}
}

func TestSign_honeypotDrop(t *testing.T) {
	app := testhelper.NewApp(t)

	csrfToken, cookies := getCSRFToken(t, app)

	form := url.Values{
		"name":       {"Bot"},
		"email":      {"bot@example.com"},
		"website":    {"http://spam.example.com"}, // honeypot filled
		"csrf_token": {csrfToken},
	}

	rr := postForm(app, "/en/sign", form, cookies)

	// Response is identical to success (indistinguishable)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "check your email") {
		t.Errorf("honeypot response missing 'check your email'\ngot: %s", rr.Body.String())
	}

	// No signature created
	var count int
	if err := app.DB.QueryRow(
		`SELECT COUNT(*) FROM signatures WHERE email=?`, "bot@example.com",
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("signatures for bot = %d, want 0", count)
	}
}

func TestSign_csrfRejected(t *testing.T) {
	app := testhelper.NewApp(t)

	_, cookies := getCSRFToken(t, app)

	form := url.Values{
		"name":       {"Alice"},
		"email":      {"alice@example.com"},
		"csrf_token": {"wrong-token"},
	}

	rr := postForm(app, "/en/sign", form, cookies)

	if rr.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rr.Code)
	}
}

// getCSRFToken performs a GET / and returns the CSRF token and cookies.
func getCSRFToken(t *testing.T, app *testhelper.App) (token string, cookies []*http.Cookie) {
	t.Helper()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /: status = %d", rr.Code)
	}
	cookies = rr.Result().Cookies()
	for _, c := range cookies {
		if c.Name == "csrf_token" {
			return c.Value, cookies
		}
	}
	t.Fatal("no csrf_token cookie set on GET /")
	return "", nil
}

// postForm sends a POST form request with the given cookies attached.
func postForm(app *testhelper.App, path string, form url.Values, cookies []*http.Cookie) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	return rr
}
