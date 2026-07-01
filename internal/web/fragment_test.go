package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// postFormWithHeader is like postForm but also sets a request header.
func postFormWithHeader(app *testhelper.App, path string, form url.Values, cookies []*http.Cookie, key, value string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(key, value)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	return rr
}

// TestSign_fullPage_returnsCompleteDocument asserts that a successful POST /sign
// without the alpine-ajax header returns a full HTML document.
func TestSign_fullPage_returnsCompleteDocument(t *testing.T) {
	app := testhelper.NewApp(t)
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Alice"},
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken},
	}

	rr := postForm(app, "/sign", form, cookies)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "<!DOCTYPE html>") && !strings.Contains(body, "<!doctype html>") {
		t.Errorf("full-page response missing <!DOCTYPE html>:\n%s", body)
	}
	if !strings.Contains(body, "check your email") {
		t.Errorf("full-page response missing 'check your email':\n%s", body)
	}
}

// TestSign_fragment_returnsOnlyFragment asserts that a successful POST /sign
// with the X-Alpine-Request header returns only the fragment — no HTML shell.
func TestSign_fragment_returnsOnlyFragment(t *testing.T) {
	app := testhelper.NewApp(t)
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Alice"},
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken},
	}

	rr := postFormWithHeader(app, "/sign", form, cookies, "X-Alpine-Request", "true")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("fragment response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="sign-area"`) {
		t.Errorf("fragment missing swap id 'sign-form-area':\n%s", body)
	}
	if !strings.Contains(body, "check your email") {
		t.Errorf("fragment missing success message:\n%s", body)
	}
}

// TestSign_fragment_validationError asserts that a POST /sign with X-Alpine-Request
// and an empty required field returns a fragment with the error and preserved input.
func TestSign_fragment_validationError(t *testing.T) {
	app := testhelper.NewApp(t)
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {""},              // required field left empty
		"email":      {"alice@example.com"},
		"country":    {"DE"},
		"csrf_token": {csrfToken},
	}

	rr := postFormWithHeader(app, "/sign", form, cookies, "X-Alpine-Request", "true")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("fragment response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="sign-area"`) {
		t.Errorf("fragment missing swap id 'sign-form-area':\n%s", body)
	}
	if !strings.Contains(body, "alice@example.com") {
		t.Errorf("fragment must preserve submitted email input:\n%s", body)
	}
	// Should not show success message on error
	if strings.Contains(body, "check your email") {
		t.Errorf("fragment must not show success message on validation error:\n%s", body)
	}
}

// TestSign_fullPage_validationError asserts that a POST /sign without X-Alpine-Request
// and an empty required field returns a full document with preserved input.
func TestSign_fullPage_validationError(t *testing.T) {
	app := testhelper.NewApp(t)
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {""},              // required field left empty
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken},
	}

	rr := postForm(app, "/sign", form, cookies)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "<!DOCTYPE html>") && !strings.Contains(body, "<!doctype html>") {
		t.Errorf("full-page response missing <!DOCTYPE html>:\n%s", body)
	}
	if !strings.Contains(body, "alice@example.com") {
		t.Errorf("full-page must preserve submitted email input:\n%s", body)
	}
}
