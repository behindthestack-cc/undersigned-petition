package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

func TestAncillaryPages_privacyOG(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/privacy", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /privacy: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"og:title", "og:description", "og:type"} {
		if !strings.Contains(body, want) {
			t.Errorf("privacy page missing %q", want)
		}
	}
}

func TestAncillaryPages_confirmOG(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/confirm?token=notarealtoken", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /confirm: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"og:title", "og:description", "og:type"} {
		if !strings.Contains(body, want) {
			t.Errorf("confirm page missing %q", want)
		}
	}
}

func TestAncillaryPages_withdrawOG(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/withdraw?token=sometoken", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /withdraw: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"og:title", "og:description", "og:type"} {
		if !strings.Contains(body, want) {
			t.Errorf("withdraw page missing %q", want)
		}
	}
}

func TestAncillaryPages_publicNewsOG(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/news", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("GET /news: status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"og:title", "og:description", "og:type"} {
		if !strings.Contains(body, want) {
			t.Errorf("public news page missing %q", want)
		}
	}
}
