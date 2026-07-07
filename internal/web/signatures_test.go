package web_test

import (
	"context"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// signTestIP maps an email to a stable, unique-per-email client IP so bulk
// sign-ups in tests aren't throttled by the per-IP rate limiter.
func signTestIP(email string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(email))
	v := h.Sum32()
	return fmt.Sprintf("198.18.%d.%d", (v>>8)&0xff, (v&0xff)|1)
}

// signAndConfirm signs with the given name+email and confirms the email, returning the sig ID.
func signAndConfirm(t *testing.T, app *testhelper.App, name, email string) {
	t.Helper()
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":            {name},
		"email":           {email},
		"publish_consent": {"on"},
		"csrf_token":      {csrfToken},
	}
	rr := postForm(app, "/en/sign", form, cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("sign: status = %d", rr.Code)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step: %v", err)
	}
	calls := app.Mailer.CallsTo(email)
	if len(calls) == 0 {
		t.Fatalf("no email sent to %s", email)
	}
	if _, err := app.ConfirmationService.Confirm(calls[0].Token); err != nil {
		t.Fatalf("confirm %s: %v", email, err)
	}
}

// signPending signs but does NOT confirm.
func signPending(t *testing.T, app *testhelper.App, name, email string) {
	t.Helper()
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {name},
		"email":      {email},
		"csrf_token": {csrfToken},
	}
	rr := postFormWithIP(app, "/en/sign", form, cookies, signTestIP(email))
	if rr.Code != http.StatusOK {
		t.Fatalf("sign: status = %d", rr.Code)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step: %v", err)
	}
}

func adminGetPage(t *testing.T, app *testhelper.App, path string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	return rr
}

func TestSignatures_requiresAuth(t *testing.T) {
	app := testhelper.NewApp(t)

	for _, path := range []string{"/admin/signatures", "/admin/signatures/1"} {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusSeeOther {
			t.Errorf("GET %s: status = %d, want 303 (redirect to login)", path, rr.Code)
		}
	}
}

func TestSignatures_listPage_emptyState(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/signatures", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Signatures") {
		t.Error("page missing 'Signatures' heading")
	}
	if !strings.Contains(body, "No signatures found") {
		t.Errorf("empty state should say 'No signatures found'\ngot: %s", body)
	}
}

func TestSignatures_statsHeader(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	signAndConfirm(t, app, "Alice", "alice@example.com")
	signPending(t, app, "Bob", "bob@example.com")

	rr := adminGetPage(t, app, "/admin/signatures", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Confirmed: 1") {
		t.Errorf("stats missing 'Confirmed: 1'\ngot: %s", body)
	}
	if !strings.Contains(body, "Pending: 1") {
		t.Errorf("stats missing 'Pending: 1'\ngot: %s", body)
	}
}

func TestSignatures_listShowsRows(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	signAndConfirm(t, app, "Alice Smith", "alice@example.com")
	signPending(t, app, "Bob Jones", "bob@example.com")

	rr := adminGetPage(t, app, "/admin/signatures", cookies)
	body := rr.Body.String()
	if !strings.Contains(body, "alice@example.com") {
		t.Errorf("list should contain alice's email\ngot: %s", body)
	}
	if !strings.Contains(body, "bob@example.com") {
		t.Errorf("list should contain bob's email\ngot: %s", body)
	}
}

func TestSignatures_filterByStatus_confirmed(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	signAndConfirm(t, app, "Alice", "alice@example.com")
	signPending(t, app, "Bob", "bob@example.com")

	rr := adminGetPage(t, app, "/admin/signatures?status=confirmed", cookies)
	body := rr.Body.String()
	if !strings.Contains(body, "alice@example.com") {
		t.Errorf("confirmed filter: alice should appear\ngot: %s", body)
	}
	if strings.Contains(body, "bob@example.com") {
		t.Errorf("confirmed filter: bob should not appear\ngot: %s", body)
	}
}

func TestSignatures_filterByStatus_pending(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	signAndConfirm(t, app, "Alice", "alice@example.com")
	signPending(t, app, "Bob", "bob@example.com")

	rr := adminGetPage(t, app, "/admin/signatures?status=pending", cookies)
	body := rr.Body.String()
	if strings.Contains(body, "alice@example.com") {
		t.Errorf("pending filter: alice should not appear\ngot: %s", body)
	}
	if !strings.Contains(body, "bob@example.com") {
		t.Errorf("pending filter: bob should appear\ngot: %s", body)
	}
}

func TestSignatures_filterByVerificationMethod(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	signPending(t, app, "Alice", "alice@example.com")

	// verification_method = 'email' should include alice
	rrEmail := adminGetPage(t, app, "/admin/signatures?verification_method=email", cookies)
	if !strings.Contains(rrEmail.Body.String(), "alice@example.com") {
		t.Errorf("email verification filter: alice should appear\ngot: %s", rrEmail.Body.String())
	}

	// verification_method = 'bypassed' should not include alice
	rrBypassed := adminGetPage(t, app, "/admin/signatures?verification_method=bypassed", cookies)
	if strings.Contains(rrBypassed.Body.String(), "alice@example.com") {
		t.Errorf("bypassed verification filter: alice should not appear\ngot: %s", rrBypassed.Body.String())
	}
}

func TestSignatures_search(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	signPending(t, app, "Alice Smith", "alice@example.com")
	signPending(t, app, "Bob Jones", "bob@example.com")

	// Search by email fragment
	rr := adminGetPage(t, app, "/admin/signatures?q=alice", cookies)
	body := rr.Body.String()
	if !strings.Contains(body, "alice@example.com") {
		t.Errorf("search 'alice': alice should appear\ngot: %s", body)
	}
	if strings.Contains(body, "bob@example.com") {
		t.Errorf("search 'alice': bob should not appear\ngot: %s", body)
	}
}

func TestSignatures_publishQueue(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Alice: confirmed + consented (publish queue candidate)
	signAndConfirm(t, app, "Alice", "alice@example.com")
	// Bob: pending only
	signPending(t, app, "Bob", "bob@example.com")

	rr := adminGetPage(t, app, "/admin/signatures?publish_queue=1", cookies)
	body := rr.Body.String()
	if !strings.Contains(body, "alice@example.com") {
		t.Errorf("publish queue: alice should appear\ngot: %s", body)
	}
	if strings.Contains(body, "bob@example.com") {
		t.Errorf("publish queue: bob should not appear\ngot: %s", body)
	}
}

func TestSignatures_detail(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	signAndConfirm(t, app, "Alice Smith", "alice@example.com")

	// Get signature ID
	var sigID int64
	if err := app.DB.QueryRow(`SELECT id FROM signatures WHERE email = 'alice@example.com'`).Scan(&sigID); err != nil {
		t.Fatalf("get sig id: %v", err)
	}

	rr := adminGetPage(t, app, fmt.Sprintf("/admin/signatures/%d", sigID), cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("detail: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Alice Smith") {
		t.Errorf("detail page missing name 'Alice Smith'\ngot: %s", body)
	}
	if !strings.Contains(body, "alice@example.com") {
		t.Errorf("detail page missing email\ngot: %s", body)
	}
	if !strings.Contains(body, "confirmed") {
		t.Errorf("detail page missing status 'confirmed'\ngot: %s", body)
	}
	if !strings.Contains(body, "Petition Version") {
		t.Errorf("detail page missing 'Petition Version'\ngot: %s", body)
	}
	if !strings.Contains(body, "Audit History") {
		t.Errorf("detail page missing 'Audit History'\ngot: %s", body)
	}
}

func TestSignatures_detailNotFound(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/signatures/9999", cookies)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rr.Code)
	}
}

func TestSignatures_detailInvalidID(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/signatures/notanumber", cookies)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rr.Code)
	}
}

func TestSignatures_pagination(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Create 25 signatures (more than one page of 20)
	for i := 0; i < 25; i++ {
		email := fmt.Sprintf("user%02d@example.com", i)
		signPending(t, app, fmt.Sprintf("User %d", i), email)
	}

	// Page 1
	rr1 := adminGetPage(t, app, "/admin/signatures?page=1", cookies)
	body1 := rr1.Body.String()
	if !strings.Contains(body1, "page 1 of 2") {
		t.Errorf("page 1: expected 'page 1 of 2'\ngot: %s", body1)
	}

	// Page 2
	rr2 := adminGetPage(t, app, "/admin/signatures?page=2", cookies)
	body2 := rr2.Body.String()
	if !strings.Contains(body2, "page 2 of 2") {
		t.Errorf("page 2: expected 'page 2 of 2'\ngot: %s", body2)
	}

	// Different emails on each page
	if strings.Contains(body1, "user00@example.com") == strings.Contains(body2, "user00@example.com") {
		t.Error("same email appeared on both pages — pagination not working")
	}
}

func TestSignatures_withdrawnExcludedFromList(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Sign, confirm, then withdraw
	signAndConfirm(t, app, "Alice", "alice@example.com")
	withdrawalToken := app.Mailer.CallsTo("alice@example.com")[0].WithdrawalToken
	if _, err := app.WithdrawalService.Withdraw(withdrawalToken); err != nil {
		t.Fatalf("withdraw: %v", err)
	}

	rr := adminGetPage(t, app, "/admin/signatures", cookies)
	body := rr.Body.String()
	if strings.Contains(body, "alice@example.com") {
		t.Errorf("withdrawn signature should not appear in list\ngot: %s", body)
	}
	// Withdrawn count in stats
	if !strings.Contains(body, "Withdrawn: 1") {
		t.Errorf("stats should show Withdrawn: 1\ngot: %s", body)
	}
}
