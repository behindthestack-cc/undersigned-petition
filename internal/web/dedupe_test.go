package web_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// signWithEmail submits the sign form and returns the response body.
func signWithEmail(t *testing.T, app *testhelper.App, email string) string {
	t.Helper()
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Test User"},
		"email":      {email},
		"csrf_token": {csrfToken},
	}
	rr := postForm(app, "/sign", form, cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("sign %s: status = %d, body: %s", email, rr.Code, rr.Body.String())
	}
	return rr.Body.String()
}

func TestSign_uniformResponseAllCases(t *testing.T) {
	app := testhelper.NewApp(t)
	const email = "uniform@example.com"

	// Case 1: Fresh sign
	body1 := signWithEmail(t, app, email)

	// Confirm the signature so it's now confirmed
	app.Worker.Step(context.Background()) //nolint:errcheck
	calls := app.Mailer.CallsTo(email)
	if len(calls) == 0 {
		t.Fatal("no confirmation email sent")
	}
	app.ConfirmationService.Confirm(calls[0].Token) //nolint:errcheck,gosimple

	// Case 2: Confirmed re-submit
	body2 := signWithEmail(t, app, email)

	// Case 3: Manually put another email into rejected state and re-submit
	const rejEmail = "rejected@example.com"
	signWithEmail(t, app, rejEmail)
	app.DB.Exec(`UPDATE signatures SET rejected_at = datetime('now') WHERE email = ?`, rejEmail) //nolint:errcheck
	body3 := signWithEmail(t, app, rejEmail)

	// Case 4: Pending re-submit
	const pendEmail = "pending@example.com"
	body4initial := signWithEmail(t, app, pendEmail)
	body4dup := signWithEmail(t, app, pendEmail)
	_ = body4initial

	// All responses should contain the same "check your email" text
	wantText := "check your email"
	for i, body := range []string{body1, body2, body3, body4dup} {
		if !strings.Contains(body, wantText) {
			t.Errorf("case %d: body missing %q\ngot: %s", i+1, wantText, body)
		}
	}

	// None of the responses should differ in status (all 200)
	// The status is already asserted in signWithEmail.
}

func TestSign_dedupeResponses_areIdentical(t *testing.T) {
	app := testhelper.NewApp(t)
	const email = "ident@example.com"

	// Sign fresh
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{"name": {"A"}, "email": {email}, "csrf_token": {csrfToken}}
	rr1 := postForm(app, "/sign", form, cookies)

	// Confirm then re-submit
	app.Worker.Step(context.Background()) //nolint:errcheck
	token := app.Mailer.CallsTo(email)[0].Token
	app.ConfirmationService.Confirm(token) //nolint:errcheck,gosimple

	csrfToken2, cookies2 := getCSRFToken(t, app)
	form2 := url.Values{"name": {"A"}, "email": {email}, "csrf_token": {csrfToken2}}
	rr2 := postForm(app, "/sign", form2, cookies2)

	if rr1.Code != rr2.Code {
		t.Errorf("status differs: fresh=%d dup=%d", rr1.Code, rr2.Code)
	}
	if rr1.Body.String() != rr2.Body.String() {
		t.Errorf("response body differs:\nfresh: %s\ndup:   %s", rr1.Body.String(), rr2.Body.String())
	}
}

func TestSign_confirmedCount_notOracleOnResubmit(t *testing.T) {
	app := testhelper.NewApp(t)
	const email = "counttest@example.com"

	// Sign and confirm
	signWithEmail(t, app, email)
	app.Worker.Step(context.Background())                                  //nolint:errcheck
	token := app.Mailer.CallsTo(email)[0].Token
	app.ConfirmationService.Confirm(token)                                 //nolint:errcheck,gosimple

	var countBefore int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countBefore) //nolint:errcheck

	// Re-submit (confirmed)
	signWithEmail(t, app, email)

	var countAfter int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfter) //nolint:errcheck

	if countAfter != countBefore {
		t.Errorf("confirmed_count changed on resubmit: %d → %d (enumeration oracle!)", countBefore, countAfter)
	}
}
