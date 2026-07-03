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

// TestSeam_adminPost_authAndCSRF asserts that every admin POST route
// protected by adminPost enforces auth (no session → 303) and CSRF (bad
// token → 403).
func TestSeam_adminPost_authAndCSRF(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	_, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	sigID := seedConfirmedSig(t, app, "Test Seam", "seam@example.com")

	articleID := seedDraftArticle(t, app, cookies)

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
		{name: "bypass_enable", path: "/admin/bypass/enable"},
		{name: "bypass_disable", path: "/admin/bypass/disable"},
		{name: "purge", path: "/admin/purge", extraForm: url.Values{"confirm_phrase": {"wrong"}}},
		{name: "petition_submit", path: "/admin/petition", extraForm: url.Values{"body": {"test"}}},
		{name: "petition_goal", path: "/admin/petition/goal", extraForm: url.Values{"goal": {"100"}}},
		{name: "petition_open", path: "/admin/petition/open", extraForm: url.Values{"action": {"close"}}},
		{name: "article_create", path: "/admin/articles", extraForm: url.Values{"title": {"Seam"}, "body": {"body"}}},
		{name: "article_save", path: fmt.Sprintf("/admin/articles/%d", articleID), extraForm: url.Values{"title": {"Seam"}, "body": {"body"}}},
		{name: "article_publish", path: fmt.Sprintf("/admin/articles/%d/publish", articleID)},
	}

	for _, rt := range routes {
		t.Run(rt.name+"/no_session", func(t *testing.T) {
			rr := httptest.NewRecorder()
			body := rt.extraForm.Encode()
			req := httptest.NewRequest("POST", rt.path, strings.NewReader(body))
			if body != "" {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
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
			body := rt.extraForm.Encode()
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", rt.path, strings.NewReader(body))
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

// seedDraftArticle creates a draft article and returns its ID.
func seedDraftArticle(t *testing.T, app *testhelper.App, cookies []*http.Cookie) int64 {
	t.Helper()
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Seam Draft"},
		"body":       {"<p>seam</p>"},
	}
	rr := postForm(app, "/admin/articles", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("seed draft article: status = %d, want 303", rr.Code)
	}
	var id int64
	app.DB.QueryRow(`SELECT id FROM articles WHERE title = 'Seam Draft'`).Scan(&id) //nolint:errcheck
	if id == 0 {
		t.Fatal("seed draft article: article not created")
	}
	return id
}

// TestSeam_adminArticleImage_multipartCSRF asserts that the article image
// upload enforces auth (no session → 303) and CSRF (bad token → 403) even
// though it uses ParseMultipartForm rather than ParseForm.
func TestSeam_adminArticleImage_multipartCSRF(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	_, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	articleID := seedDraftArticle(t, app, cookies)

	t.Run("no_session", func(t *testing.T) {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", articleID), nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusSeeOther {
			t.Errorf("no session: status = %d, want 303", rr.Code)
		}
	})

	t.Run("bad_csrf", func(t *testing.T) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		w.WriteField("csrf_token", "wrong-token") //nolint:errcheck
		w.Close()

		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", articleID), &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Errorf("bad CSRF: status = %d, want 403\nbody: %s", rr.Code, rr.Body.String())
		}
	})

	t.Run("missing_csrf", func(t *testing.T) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		// no csrf_token field — only a dummy field to produce a valid multipart body
		w.WriteField("dummy", "value") //nolint:errcheck
		w.Close()

		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", articleID), &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Errorf("missing CSRF: status = %d, want 403\nbody: %s", rr.Code, rr.Body.String())
		}
	})
}

// TestSeam_csrfPost_CSRF asserts that public POST routes protected by
// csrfPost enforce CSRF: bad or missing token → 403.
func TestSeam_csrfPost_CSRF(t *testing.T) {
	app := testhelper.NewApp(t)
	_, csrfCookies := getCSRFToken(t, app)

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