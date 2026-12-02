package web_test

import (
	"net/http"
	"net/url"
	"testing"

	"petition/internal/testhelper"
)

// TestOracleValidation pins today's Article form validation: a Block
// Document JSON holding no Visible Text is accepted (create answers 303).
// It stays pinned through T2 and T3 (issue #211); fixed only by a later spec.
func TestOracleValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "no_blocks", body: `{"schema":1,"title":"No Blocks","blocks":[]}`},
		{name: "one_empty_rich_text_block", body: `{"schema":1,"title":"Empty Block","blocks":[{"id":"b1","type":"rich_text","html":"<p> </p>"}]}`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			app := testhelper.NewApp(t)
			testhelper.SeedTestAdmin(t, app.DB, app.Clock)
			cookies := adminLogin(t, app)
			csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

			rr := postForm(app, "/admin/articles", url.Values{
				"csrf_token": {csrfToken},
				"title":      {"Oracle Validation " + c.name},
				"body":       {c.body},
			}, allCookies)

			if rr.Code != http.StatusSeeOther {
				t.Errorf("create article with no Visible Text: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
			}
		})
	}
}
