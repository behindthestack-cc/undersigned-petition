package web_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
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

func TestUpload_requiresAuthAndCSRF(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	pngContent := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}

	// No auth
	body, contentType, _ := multipartFileUpload("file", "img.png", pngContent, nil)
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/uploads", body)
	req.Header.Set("Content-Type", contentType)
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("no auth: status = %d, want 303", rr.Code)
	}

	// Auth but no CSRF
	_, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	body2, contentType2, _ := multipartFileUpload("file", "img.png", pngContent, nil)
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", "/admin/uploads", body2)
	req2.Header.Set("Content-Type", contentType2)
	for _, c := range allCookies {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusForbidden {
		t.Errorf("no CSRF: status = %d, want 403\nbody: %s", rr2.Code, rr2.Body.String())
	}

	// Auth + CSRF should succeed
	csrfToken3, allCookies3 := getCSRFTokenWithCookies(t, app, cookies)
	body3, contentType3, _ := multipartFileUpload("file", "img.png", pngContent, url.Values{
		"csrf_token": {csrfToken3},
	})
	rr3 := httptest.NewRecorder()
	req3 := httptest.NewRequest("POST", "/admin/uploads", body3)
	req3.Header.Set("Content-Type", contentType3)
	for _, c := range allCookies3 {
		req3.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusOK {
		t.Fatalf("valid upload: status = %d, want 200\nbody: %s", rr3.Code, rr3.Body.String())
	}
}

func TestUpload_contentAddressedIdempotent(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	pngContent := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	hash := sha256Hex(pngContent)
	wantPath := "/uploads/" + hash + ".png"

	// First upload with .svg filename — extension should come from sniffed type
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	body, contentType, _ := multipartFileUpload("file", "malicious.svg", pngContent, url.Values{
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
		t.Fatalf("first upload: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}

	var resp struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Path != wantPath {
		t.Errorf("path = %q, want %q", resp.Path, wantPath)
	}

	// Verify file served with X-Content-Type-Options: nosniff
	serveRR := httptest.NewRecorder()
	serveReq := httptest.NewRequest("GET", resp.Path, nil)
	app.Handler.ServeHTTP(serveRR, serveReq)
	if serveRR.Code != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200", resp.Path, serveRR.Code)
	}
	got, _ := io.ReadAll(serveRR.Body)
	if !bytes.Equal(got, pngContent) {
		t.Errorf("served content mismatch: got %x, want %x", got, pngContent)
	}
	if serveRR.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want %q", serveRR.Header().Get("X-Content-Type-Options"), "nosniff")
	}

	// Second upload same bytes — same path (idempotent)
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	body2, contentType2, _ := multipartFileUpload("file", "other.png", pngContent, url.Values{
		"csrf_token": {csrfToken2},
	})
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", "/admin/uploads", body2)
	req2.Header.Set("Content-Type", contentType2)
	for _, c := range allCookies2 {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("second upload: status = %d, want 200\nbody: %s", rr2.Code, rr2.Body.String())
	}
	var resp2 struct {
		Path string `json:"path"`
	}
	json.NewDecoder(rr2.Body).Decode(&resp2)
	if resp2.Path != wantPath {
		t.Errorf("second upload path = %q, want %q", resp2.Path, wantPath)
	}
}

func TestUpload_rejectsDisallowedContentType(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	svgContent := []byte(`<?xml version="1.0"?><svg></svg>`)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	body, contentType, _ := multipartFileUpload("file", "image.svg", svgContent, url.Values{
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
		t.Fatalf("SVG: status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "unsupported") && !strings.Contains(rr.Body.String(), "not allowed") {
		t.Errorf("response should explain rejection, got: %s", rr.Body.String())
	}
}

func TestUpload_rejectsFilesOver10MB(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("csrf_token", csrfToken)
	part, err := w.CreateFormFile("file", "test.jpg")
	if err != nil {
		t.Fatal(err)
	}
	// Write a valid JPEG header (first 2 bytes)
	part.Write([]byte{0xFF, 0xD8})
	// Write 10MB of padding (this will exceed 10MB total body)
	padding := make([]byte, 10<<20)
	part.Write(padding)
	w.Close()

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/uploads", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	// The 10MB boundary includes the multipart overhead, so the file bytes + header
	// should exceed 10MB. Expect 422 (Unprocessable Entity) or 413.
	if rr.Code != http.StatusUnprocessableEntity && rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload: status = %d, want 422 or 413\nbody: %s", rr.Code, rr.Body.String())
	}
}

func TestUpload_acceptsAllowedImageFormats(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	tests := []struct {
		name    string
		content []byte
		wantExt string
	}{
		{name: "jpeg", content: []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46}, wantExt: ".jpg"},
		{name: "png", content: []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, wantExt: ".png"},
		{name: "webp", content: []byte{0x52, 0x49, 0x46, 0x46, 0x00, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50, 0x56, 0x50}, wantExt: ".webp"},
		{name: "gif", content: []byte{0x47, 0x49, 0x46, 0x38, 0x39, 0x61}, wantExt: ".gif"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
			body, contentType, _ := multipartFileUpload("file", "image."+tc.name, tc.content, url.Values{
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
				t.Fatalf("upload %s: status = %d, want 200\nbody: %s", tc.name, rr.Code, rr.Body.String())
			}
			var resp struct {
				Path string `json:"path"`
			}
			if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			hash := sha256Hex(tc.content)
			wantPath := "/uploads/" + hash + tc.wantExt
			if resp.Path != wantPath {
				t.Errorf("path = %q, want %q", resp.Path, wantPath)
			}
		})
	}
}

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h)
}
