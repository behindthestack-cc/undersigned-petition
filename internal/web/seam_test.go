package web_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// TestSeam_adminPost_authAndCSRF asserts that every adminPost-decorated POST route
// enforces auth (no session → 303) and CSRF (bad token → 403).
func TestSeam_adminPost_authAndCSRF(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	_, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	sigID := seedConfirmedSig(t, app, "Test Seam", "seam@example.com")

	routes := []struct {
		name      string
		path      string
		extraForm url.Values
	}{
		{name: "publish", path: fmt.Sprintf("/admin/signatures/%d/publish", sigID)},
		{name: "unpublish", path: fmt.Sprintf("/admin/signatures/%d/unpublish", sigID)},
		{name: "reject", path: fmt.Sprintf("/admin/signatures/%d/reject", sigID)},
		{name: "unreject", path: fmt.Sprintf("/admin/signatures/%d/unreject", sigID)},
		{name: "bulk", path: "/admin/signatures/bulk", extraForm: url.Values{"action": {"publish"}}},
	}

	for _, rt := range routes {
		t.Run(rt.name+"/no_session", func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", rt.path, nil)
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusSeeOther {
				t.Errorf("no session: status = %d, want 303", rr.Code)
			}
		})

		t.Run(rt.name+"/bad_csrf", func(t *testing.T) {
			form := url.Values{"csrf_token": {"wrong-token"}}
			for k, vs := range rt.extraForm {
				form[k] = vs
			}
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", rt.path, strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			for _, c := range allCookies {
				req.AddCookie(c)
			}
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusForbidden {
				t.Errorf("bad CSRF: status = %d, want 403\nbody: %s", rr.Code, rr.Body.String())
			}
		})

		t.Run(rt.name+"/missing_csrf", func(t *testing.T) {
			form := rt.extraForm
			if form == nil {
				form = url.Values{}
			}
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", rt.path, strings.NewReader(form.Encode()))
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
}

// TestSeam_exclusions verifies CSRF enforcement on the three handlers deliberately
// excluded from the adminPost decorator pattern (ADR-0012). Two use the shared
// checkCSRF primitive; the third uses an equivalent inline check because it
// calls ParseMultipartForm instead of ParseForm.
//
// The three exclusions are:
//   1. POST /sign           — honeypot must run before CSRF (Uniform Sign Response, ADR-0007)
//   2. POST /admin/login    — the authentication step; cannot require an existing session
//   3. POST /admin/articles/{id}/image — uses ParseMultipartForm, not ParseForm
func TestSeam_exclusions(t *testing.T) {
	t.Run("sign", func(t *testing.T) {
		app := testhelper.NewApp(t)

		t.Run("bad_csrf", func(t *testing.T) {
			_, cookies := getCSRFToken(t, app)
			form := url.Values{
				"name":       {"Alice"},
				"email":      {"alice@example.com"},
				"csrf_token": {"wrong-token"},
			}
			rr := postForm(app, "/sign", form, cookies)
			if rr.Code != http.StatusForbidden {
				t.Errorf("bad CSRF: status = %d, want 403", rr.Code)
			}
		})

		t.Run("missing_csrf", func(t *testing.T) {
			_, cookies := getCSRFToken(t, app)
			form := url.Values{
				"name":  {"Alice"},
				"email": {"alice@example.com"},
			}
			rr := postForm(app, "/sign", form, cookies)
			if rr.Code != http.StatusForbidden {
				t.Errorf("missing CSRF: status = %d, want 403", rr.Code)
			}
		})
	})

	t.Run("adminLogin", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)

		t.Run("bad_csrf", func(t *testing.T) {
			_, cookies := getCSRFToken(t, app)
			form := url.Values{
				"email":      {testhelper.TestAdminEmail},
				"password":   {testhelper.TestAdminPassword},
				"csrf_token": {"wrong-token"},
			}
			rr := postForm(app, "/admin/login", form, cookies)
			if rr.Code != http.StatusForbidden {
				t.Errorf("bad CSRF: status = %d, want 403", rr.Code)
			}
		})

		t.Run("missing_csrf", func(t *testing.T) {
			_, cookies := getCSRFToken(t, app)
			form := url.Values{
				"email":    {testhelper.TestAdminEmail},
				"password": {testhelper.TestAdminPassword},
			}
			rr := postForm(app, "/admin/login", form, cookies)
			if rr.Code != http.StatusForbidden {
				t.Errorf("missing CSRF: status = %d, want 403", rr.Code)
			}
		})
	})

	t.Run("adminArticleImage", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)

		t.Run("no_session", func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/admin/articles/1/image", nil)
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusSeeOther {
				t.Errorf("no session: status = %d, want 303", rr.Code)
			}
		})

		t.Run("bad_csrf", func(t *testing.T) {
			_, allCookies := getCSRFTokenWithCookies(t, app, cookies)
			body, contentType := multipartForm("csrf_token", "wrong-token")
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/admin/articles/1/image", body)
			req.Header.Set("Content-Type", contentType)
			for _, c := range allCookies {
				req.AddCookie(c)
			}
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusForbidden {
				t.Errorf("bad CSRF: status = %d, want 403\nbody: %s", rr.Code, rr.Body.String())
			}
		})

		t.Run("missing_csrf", func(t *testing.T) {
			_, allCookies := getCSRFTokenWithCookies(t, app, cookies)
			body, contentType := multipartForm("", "")
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/admin/articles/1/image", body)
			req.Header.Set("Content-Type", contentType)
			for _, c := range allCookies {
				req.AddCookie(c)
			}
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusForbidden {
				t.Errorf("missing CSRF: status = %d, want 403", rr.Code)
			}
		})
	})
}

// multipartForm creates a multipart/form-data body with a form field and
// returns the body reader and content-type header.
func multipartForm(field, value string) (*bytes.Buffer, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if field != "" {
		w.WriteField(field, value)
	}
	w.Close()
	return &buf, w.FormDataContentType()
}