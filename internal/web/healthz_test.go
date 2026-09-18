package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

func TestHealthz_returns200WithOKBody(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if body != "ok" {
		t.Errorf("body = %q, want %q", body, "ok")
	}
}

func TestHealthz_noLocalePrefix(t *testing.T) {
	app := testhelper.NewApp(t)

	// /healthz must be accessible at the root without any locale prefix.
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}

	// Confirm locale-prefixed paths do NOT serve healthz.
	for _, path := range []string{"/en/healthz", "/de/healthz", "/fr/healthz"} {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", path, rr.Code)
		}
	}
}

func TestHealthz_notInSitemap(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /sitemap.xml: status = %d, want 200", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "/healthz") {
		t.Errorf("sitemap should not contain /healthz")
	}
}