package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// getWithHeader makes a GET request to path with an extra header set.
func getWithHeader(app *testhelper.App, path, headerKey, headerValue string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set(headerKey, headerValue)
	app.Handler.ServeHTTP(rr, req)
	return rr
}

// TestNamesListFragment_AJAXRequest asserts GET / with X-Alpine-Request returns only the
// names_list fragment — no full HTML shell, but contains the swap target id.
func TestNamesListFragment_AJAXRequest(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := getWithHeader(app, "/en/", "X-Alpine-Request", "true")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("fragment response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="names-list"`) {
		t.Errorf("fragment missing swap id 'names-list':\n%s", body)
	}
}

// TestNamesListFragment_fullPageRequest asserts GET / without X-Alpine-Request returns
// a complete HTML document that also contains the names-list element.
func TestNamesListFragment_fullPageRequest(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "<!DOCTYPE html>") && !strings.Contains(body, "<!doctype html>") {
		t.Errorf("full-page response missing <!DOCTYPE html>:\n%s", body)
	}
	if !strings.Contains(body, `id="names-list"`) {
		t.Errorf("full-page missing names-list element:\n%s", body)
	}
}

// TestNamesListFragment_paginationAJAX asserts GET /?names_page=1 with X-Alpine-Request
// returns only the names_list fragment.
func TestNamesListFragment_paginationAJAX(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := getWithHeader(app, "/en/?names_page=1", "X-Alpine-Request", "true")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("fragment response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="names-list"`) {
		t.Errorf("fragment missing 'names-list':\n%s", body)
	}
}

// TestCount_returnsFragment asserts GET /count returns the confirmed-count fragment
// with count text and no full HTML shell.
func TestCount_returnsFragment(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/en/count", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("count response must not contain <html>:\n%s", body)
	}
	if !strings.Contains(body, `id="confirmed-count"`) {
		t.Errorf("count response missing id='confirmed-count':\n%s", body)
	}
	if !strings.Contains(body, "people have signed") && !strings.Contains(body, "person has signed") {
		t.Errorf("count response missing count text:\n%s", body)
	}
}
