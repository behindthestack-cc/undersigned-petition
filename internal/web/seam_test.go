package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// TestSeam_adminPost_authAndCSRF asserts that every moderation POST route
// protected by adminPost enforces auth (no session → 303) and CSRF (bad
// token → 403).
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

// TestSeam_csrfPost_CSRF asserts that public POST routes protected by
// csrfPost enforce CSRF: bad or missing token → 403.
func TestSeam_csrfPost_CSRF(t *testing.T) {
	app := testhelper.NewApp(t)
	_, csrfCookies := getCSRFToken(t, app)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	routes := []struct {
		name      string
		path      string
		extraForm url.Values
	}{
		{name: "resend", path: "/confirm/resend"},
		{name: "withdraw", path: "/withdraw", extraForm: url.Values{"token": {"sometoken"}}},
	}

	for _, rt := range routes {
		t.Run(rt.name+"/bad_csrf", func(t *testing.T) {
			form := url.Values{"csrf_token": {"wrong-token"}}
			for k, vs := range rt.extraForm {
				form[k] = vs
			}
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", rt.path, strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			for _, c := range csrfCookies {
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
			for _, c := range csrfCookies {
				req.AddCookie(c)
			}
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusForbidden {
				t.Errorf("missing CSRF: status = %d, want 403\nbody: %s", rr.Code, rr.Body.String())
			}
		})
	}
}