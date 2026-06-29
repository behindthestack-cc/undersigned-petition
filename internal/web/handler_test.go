package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

func TestPublicPage_rendersBodyAndCount(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}

	body := rr.Body.String()

	if !strings.Contains(body, testhelper.InitialPetitionBody) {
		t.Errorf("page does not contain petition body %q\ngot: %s", testhelper.InitialPetitionBody, body)
	}

	const wantCount = "0 people have signed"
	if !strings.Contains(body, wantCount) {
		t.Errorf("page does not contain %q\ngot: %s", wantCount, body)
	}
}
