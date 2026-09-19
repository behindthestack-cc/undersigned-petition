package web_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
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
		{name: "petition_publish", path: "/admin/petition/publish", extraForm: url.Values{"body": {"{}"}}},
		{name: "petition_goal", path: "/admin/petition/goal", extraForm: url.Values{"goal": {"100"}}},
		{name: "petition_open", path: "/admin/petition/open", extraForm: url.Values{"action": {"close"}}},
		{name: "article_save", path: fmt.Sprintf("/admin/articles/%d", articleID), extraForm: url.Values{"title": {"Seam"}, "body": {"body"}}},
		{name: "article_publish", path: fmt.Sprintf("/admin/articles/%d/publish", articleID)},
		{name: "article_discard", path: fmt.Sprintf("/admin/articles/%d/discard", articleID)},
		{name: "article_create", path: "/admin/articles", extraForm: url.Values{"title": {"test"}, "body": {"body"}}},
		{name: "article_image", path: "/admin/articles/1/image"},
		{name: "settings_reorder", path: "/admin/settings", extraForm: url.Values{"locale": {"de"}, "direction": {"up"}}},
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

// TestSeam_adminJSON_authAndCSRF asserts that every adminJSON-decorated POST route
// enforces auth (no session → 303) and CSRF via X-CSRF-Token header (bad/missing → 403).
func TestSeam_adminJSON_authAndCSRF(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	_, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Create an article for the {id}/autosave route
	articleID := seedDraftArticle(t, app, cookies)

	jsonRoutes := []struct {
		name string
		path string
	}{
		{name: "autosave_create", path: "/admin/articles/autosave"},
		{name: "autosave_edit", path: fmt.Sprintf("/admin/articles/%d/autosave", articleID)},
		{name: "petition_autosave", path: "/admin/petition/autosave"},
	}

	for _, rt := range jsonRoutes {
		t.Run(rt.name+"/no_session", func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", rt.path, nil)
			req.Header.Set("Content-Type", "application/json")
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusSeeOther {
				t.Errorf("no session: status = %d, want 303", rr.Code)
			}
		})

		t.Run(rt.name+"/bad_csrf_header", func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", rt.path, nil)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", "wrong-token")
			for _, c := range allCookies {
				req.AddCookie(c)
			}
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusForbidden {
				t.Errorf("bad CSRF header: status = %d, want 403", rr.Code)
			}
		})

		t.Run(rt.name+"/missing_csrf_header", func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", rt.path, nil)
			req.Header.Set("Content-Type", "application/json")
			for _, c := range allCookies {
				req.AddCookie(c)
			}
			app.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusForbidden {
				t.Errorf("missing CSRF header: status = %d, want 403", rr.Code)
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
		{name: "resend", path: "/en/confirm/resend"},
		{name: "withdraw", path: "/en/withdraw", extraForm: url.Values{"token": {"sometoken"}}},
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

// TestSeam_exclusions verifies CSRF enforcement on the two handlers deliberately
// excluded from the adminPost decorator pattern (ADR-0012). Both use the shared
// checkCSRF primitive.
//
// The two exclusions are:
//  1. POST /sign           — honeypot must run before CSRF (Uniform Sign Response, ADR-0007)
//  2. POST /admin/login    — the authentication step; cannot require an existing session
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
			rr := postForm(app, "/en/sign", form, cookies)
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
			rr := postForm(app, "/en/sign", form, cookies)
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

// multipartFileUpload creates a multipart/form-data body with a file in the
// given field name, plus optional form fields. Returns body, content-type, and
// the written file bytes.
func multipartFileUpload(fileField, fileName string, fileContent []byte, formFields url.Values) (*bytes.Buffer, string, []byte) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if fileField != "" {
		part, err := w.CreateFormFile(fileField, fileName)
		if err != nil {
			panic(err)
		}
		part.Write(fileContent)
	}
	for key, values := range formFields {
		for _, v := range values {
			w.WriteField(key, v)
		}
	}
	w.Close()
	return &buf, w.FormDataContentType(), fileContent
}

// TestSeam_uploadedFileServed asserts that after uploading an image via
// POST /admin/articles/{id}/image, GET /uploads/{file} returns 200 with the
// file bytes.
func TestSeam_uploadedFileServed(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	articleID := seedDraftArticle(t, app, cookies)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	imgContent := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46}

	body, contentType, _ := multipartFileUpload("image", "photo.jpg", imgContent, url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Seam Draft"},
		"body":       {"<p>seam</p>"},
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", articleID), body)
	req.Header.Set("Content-Type", contentType)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("image upload: status = %d, want 303", rr.Code)
	}

	hash := fmt.Sprintf("%x", sha256.Sum256(imgContent))
	uploadReq := httptest.NewRequest("GET", "/uploads/"+hash+".jpg", nil)
	uploadRR := httptest.NewRecorder()
	app.Handler.ServeHTTP(uploadRR, uploadReq)
	if uploadRR.Code != http.StatusOK {
		t.Fatalf("GET /uploads/%s.jpg: status = %d, want 200", hash, uploadRR.Code)
	}

	got, err := io.ReadAll(uploadRR.Body)
	if err != nil {
		t.Fatalf("reading uploaded file response: %v", err)
	}
	if !bytes.Equal(got, imgContent) {
		t.Errorf("uploaded file bytes mismatch: got %q, want %q", got, imgContent)
	}
}

// TestSeam_adminArticleSave_multipart asserts that a multipart/form-data Save
// (as sent by the edit form) succeeds: returns 200 with "Saved." and persists
// the edit. This is a regression test for #99, where the adminPost decorator
// only called ParseForm, missing the multipart csrf_token.
func TestSeam_adminArticleSave_multipart(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	articleID := seedDraftArticle(t, app, cookies)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	body, contentType, _ := multipartFileUpload("", "", nil, url.Values{
		"csrf_token": {csrfToken},
		"title":      {"Multipart Save"},
		"body":       {"<p>Saved via multipart</p>"},
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d", articleID), body)
	req.Header.Set("Content-Type", contentType)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("multipart save: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "Saved.") {
		t.Errorf("multipart save response missing 'Saved.'\ngot: %s", rr.Body.String())
	}

	var storedTitle = getArticleDocTitle(app.DB, articleID, "working")
	var storedBody = getArticleBodyHTML(app.DB, articleID, "working")
	if storedTitle != "Multipart Save" {
		t.Errorf("stored title = %q, want 'Multipart Save'", storedTitle)
	}
	if storedBody != "<p>Saved via multipart</p>" {
		t.Errorf("stored body = %q, want '<p>Saved via multipart</p>'", storedBody)
	}
}
