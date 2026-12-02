package web_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"petition/internal/testhelper"
)

// TestOracleUploadRoute pins today's exact behaviour of POST /admin/uploads,
// before any refactor (spec #214, ticket #215). Every expected value below is
// a literal observed by running the current code. See docs/adr/0041 and
// issue #215 for the rules governing this file.
func TestOracleUploadRoute(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	t.Run("unauthenticated", func(t *testing.T) {
		body, contentType, _ := multipartFileUpload("file", "f.jpg", []byte{1}, nil)
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/uploads", body)
		req.Header.Set("Content-Type", contentType)
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusSeeOther {
			t.Errorf("status = %d, want 303", rr.Code)
		}
		if got := rr.Header().Get("Location"); got != "/admin/login" {
			t.Errorf("Location = %q, want %q", got, "/admin/login")
		}
	})

	t.Run("bad_csrf", func(t *testing.T) {
		_, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		body, contentType, _ := multipartFileUpload("file", "f.jpg", []byte{1}, url.Values{
			"csrf_token": {"wrong-token"},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/uploads", body)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusForbidden {
			t.Errorf("status = %d, want 403", rr.Code)
		}
		if got := rr.Body.String(); got != "invalid CSRF token\n" {
			t.Errorf("body = %q, want %q", got, "invalid CSRF token\n")
		}
	})

	t.Run("urlencoded_body", func(t *testing.T) {
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		form := url.Values{"csrf_token": {csrfToken}}
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/uploads", bytes.NewBufferString(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", rr.Code)
		}
		if got := rr.Body.String(); got != "bad request\n" {
			t.Errorf("body = %q, want %q", got, "bad request\n")
		}
	})

	t.Run("no_file_field", func(t *testing.T) {
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		body, contentType, _ := multipartFileUpload("", "", nil, url.Values{
			"csrf_token": {csrfToken},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/uploads", body)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("status = %d, want 422", rr.Code)
		}
		if got := rr.Body.String(); got != "file field is required\n" {
			t.Errorf("body = %q, want %q", got, "file field is required\n")
		}
	})

	t.Run("empty_file", func(t *testing.T) {
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		body, contentType, _ := multipartFileUpload("file", "f.jpg", []byte{}, url.Values{
			"csrf_token": {csrfToken},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/uploads", body)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("status = %d, want 422", rr.Code)
		}
		if got := rr.Body.String(); got != "file is empty\n" {
			t.Errorf("body = %q, want %q", got, "file is empty\n")
		}
	})

	t.Run("svg", func(t *testing.T) {
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		svgContent := []byte(`<?xml version="1.0"?><svg></svg>`)
		body, contentType, _ := multipartFileUpload("file", "f.svg", svgContent, url.Values{
			"csrf_token": {csrfToken},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/uploads", body)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("status = %d, want 422", rr.Code)
		}
		want := "unsupported file type: only JPEG, PNG, WebP, and GIF are allowed (text/xml; charset=utf-8 detected)\n"
		if got := rr.Body.String(); got != want {
			t.Errorf("body = %q, want %q", got, want)
		}
	})

	t.Run("octet_stream", func(t *testing.T) {
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		// FF D8 alone (no FF E0 JFIF marker) sniffs as application/octet-stream.
		content := append([]byte{0xFF, 0xD8}, make([]byte, 100)...)
		body, contentType, _ := multipartFileUpload("file", "f.jpg", content, url.Values{
			"csrf_token": {csrfToken},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/uploads", body)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("status = %d, want 422", rr.Code)
		}
		want := "unsupported file type: only JPEG, PNG, WebP, and GIF are allowed (application/octet-stream detected)\n"
		if got := rr.Body.String(); got != want {
			t.Errorf("body = %q, want %q", got, want)
		}
	})

	imageTypes := []struct {
		name    string
		content []byte
		wantExt string
	}{
		{name: "jpeg", content: []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46}, wantExt: ".jpg"},
		{name: "png", content: []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, wantExt: ".png"},
		{name: "webp", content: []byte{0x52, 0x49, 0x46, 0x46, 0x00, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50, 0x56, 0x50}, wantExt: ".webp"},
		{name: "gif", content: []byte{0x47, 0x49, 0x46, 0x38, 0x39, 0x61}, wantExt: ".gif"},
	}
	for _, tc := range imageTypes {
		t.Run(tc.name, func(t *testing.T) {
			csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
			body, contentType, _ := multipartFileUpload("file", "f."+tc.name, tc.content, url.Values{
				"csrf_token": {csrfToken},
			})
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/admin/uploads", body)
			req.Header.Set("Content-Type", contentType)
			for _, c := range allCookies {
				req.AddCookie(c)
			}
			app.Handler.ServeHTTP(rr, req)
			t.Cleanup(func() { os.Remove(filepath.Join("uploads", sha256Hex(tc.content)+tc.wantExt)) })

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
			}
			if got := rr.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want %q", got, "application/json")
			}
			wantBody := `{"path":"/uploads/` + sha256Hex(tc.content) + tc.wantExt + `"}` + "\n"
			if got := rr.Body.String(); got != wantBody {
				t.Errorf("body = %q, want %q", got, wantBody)
			}

			onDisk, err := os.ReadFile(filepath.Join("uploads", sha256Hex(tc.content)+tc.wantExt))
			if err != nil {
				t.Fatalf("reading uploaded file: %v", err)
			}
			if !bytes.Equal(onDisk, tc.content) {
				t.Errorf("file on disk = %x, want %x", onDisk, tc.content)
			}
		})
	}

	t.Run("same_bytes_twice", func(t *testing.T) {
		content := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x01}
		wantPath := "/uploads/" + sha256Hex(content) + ".jpg"
		t.Cleanup(func() { os.Remove(filepath.Join("uploads", sha256Hex(content)+".jpg")) })

		for i := 0; i < 2; i++ {
			csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
			body, contentType, _ := multipartFileUpload("file", "f.jpg", content, url.Values{
				"csrf_token": {csrfToken},
			})
			rr := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/admin/uploads", body)
			req.Header.Set("Content-Type", contentType)
			for _, c := range allCookies {
				req.AddCookie(c)
			}
			app.Handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("upload %d: status = %d, want 200\nbody: %s", i, rr.Code, rr.Body.String())
			}
			wantBody := `{"path":"` + wantPath + `"}` + "\n"
			if got := rr.Body.String(); got != wantBody {
				t.Errorf("upload %d: body = %q, want %q", i, got, wantBody)
			}
		}
	})

	t.Run("over_10mb_valid_jpeg", func(t *testing.T) {
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

		header := []byte{0xFF, 0xD8, 0xFF, 0xE0}
		padding := make([]byte, 12<<20)
		content := append(append([]byte{}, header...), padding...)

		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		w.WriteField("csrf_token", csrfToken)
		part, err := w.CreateFormFile("file", "big.jpg")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
		w.Close()

		t.Cleanup(func() { os.Remove(filepath.Join("uploads", sha256Hex(content)+".jpg")) })

		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/uploads", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		// CHARACTERIZATION: flipped by T3 to 422 "file too large: maximum 10MB\n"
		// with no file written.
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
		}
		wantBody := `{"path":"/uploads/` + sha256Hex(content) + `.jpg"}` + "\n"
		if got := rr.Body.String(); got != wantBody {
			t.Errorf("body = %q, want %q", got, wantBody)
		}

		onDisk, err := os.ReadFile(filepath.Join("uploads", sha256Hex(content)+".jpg"))
		if err != nil {
			t.Fatalf("reading uploaded file: %v", err)
		}
		if !bytes.Equal(onDisk, content) {
			t.Error("file on disk does not match uploaded bytes")
		}
	})
}
