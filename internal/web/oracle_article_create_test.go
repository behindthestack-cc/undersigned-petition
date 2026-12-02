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

// TestOracleArticleCreateImage pins today's exact behaviour of
// POST /admin/articles (multipart, with an "image" part), before any
// refactor (spec #214, ticket #215). Every expected value below is a literal
// observed by running the current code.
func TestOracleArticleCreateImage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	t.Run("with_image", func(t *testing.T) {
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		imgContent := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x03}
		t.Cleanup(func() { os.Remove(filepath.Join("uploads", sha256Hex(imgContent)+".jpg")) })

		body, contentType, _ := multipartFileUpload("image", "f.jpg", imgContent, url.Values{
			"csrf_token": {csrfToken},
			"title":      {"Oracle Create WithImage"},
			"body":       {"<p>Body</p>"},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/articles", body)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		var id int64
		var imagePath string
		app.DB.QueryRow(`SELECT id, COALESCE(image_path,'') FROM articles WHERE title = 'Oracle Create WithImage'`).Scan(&id, &imagePath) //nolint:errcheck
		if id == 0 {
			t.Fatal("article not created")
		}
		wantPath := "/uploads/" + sha256Hex(imgContent) + ".jpg"
		if imagePath != wantPath {
			t.Errorf("image_path = %q, want %q", imagePath, wantPath)
		}

		onDisk, err := os.ReadFile(filepath.Join("uploads", sha256Hex(imgContent)+".jpg"))
		if err != nil {
			t.Fatalf("reading uploaded file: %v", err)
		}
		if !bytes.Equal(onDisk, imgContent) {
			t.Error("file on disk does not match uploaded bytes")
		}
	})

	t.Run("wrong_type", func(t *testing.T) {
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		svgContent := []byte(`<?xml version="1.0"?><svg></svg>`)

		body, contentType, _ := multipartFileUpload("image", "f.svg", svgContent, url.Values{
			"csrf_token": {csrfToken},
			"title":      {"Oracle Create WrongType"},
			"body":       {"<p>Body</p>"},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/articles", body)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		var id int64
		var imagePath string
		app.DB.QueryRow(`SELECT id, COALESCE(image_path,'') FROM articles WHERE title = 'Oracle Create WrongType'`).Scan(&id, &imagePath) //nolint:errcheck
		if id == 0 {
			t.Fatal("article not created")
		}
		if imagePath != "" {
			t.Errorf("image_path = %q, want empty", imagePath)
		}
	})

	t.Run("over_10mb_valid_jpeg", func(t *testing.T) {
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		w.WriteField("csrf_token", csrfToken)
		w.WriteField("title", "Oracle Create Over10MB")
		w.WriteField("body", "<p>Body</p>")
		part, err := w.CreateFormFile("image", "big.jpg")
		if err != nil {
			t.Fatal(err)
		}
		content := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 12<<20)...)
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
		w.Close()
		t.Cleanup(func() { os.Remove(filepath.Join("uploads", sha256Hex(content)+".jpg")) })

		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/articles", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		// CHARACTERIZATION: flipped by T3 to 422 "file too large: maximum 10MB\n",
		// no Article row created, no file written.
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}

		var id int64
		var imagePath string
		app.DB.QueryRow(`SELECT id, COALESCE(image_path,'') FROM articles WHERE title = 'Oracle Create Over10MB'`).Scan(&id, &imagePath) //nolint:errcheck
		if id == 0 {
			t.Fatal("article not created")
		}
		wantPath := "/uploads/" + sha256Hex(content) + ".jpg"
		if imagePath != wantPath {
			t.Errorf("image_path = %q, want %q", imagePath, wantPath)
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
