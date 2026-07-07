package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

// TestAdminPublishButton_pendingWithConsent asserts that a pending+consent sig
// renders a faux-disabled Publish button (grayed, aria-disabled, no form, tooltip)
// in the list row and the detail pane.
func TestAdminPublishButton_pendingWithConsent(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Sign with consent but DON'T confirm → pending + consent
	csrfToken, signCookies := getCSRFToken(t, app)
	rr := postForm(app, "/en/sign", url.Values{
		"name":            {"Carol"},
		"email":           {"carol@example.com"},
		"publish_consent": {"on"},
		"csrf_token":      {csrfToken},
	}, signCookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("sign: status = %d", rr.Code)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step: %v", err)
	}

	var sigID int64
	if err := app.DB.QueryRow(`SELECT id FROM signatures WHERE email = 'carol@example.com'`).Scan(&sigID); err != nil {
		t.Fatalf("get sig id: %v", err)
	}

	// Check list page
	rrList := adminGetPage(t, app, "/admin/signatures", cookies)
	body := rrList.Body.String()

	publishAction := fmt.Sprintf(`action="/admin/signatures/%d/publish"`, sigID)
	if strings.Contains(body, publishAction) {
		t.Error("pending+consent sig must NOT have a Publish form in list row")
	}
	if !strings.Contains(body, `aria-disabled="true"`) {
		t.Error("pending+consent sig must have aria-disabled button in list row")
	}
	if !strings.Contains(body, "Not confirmed yet") {
		t.Error("pending+consent sig must show pending tooltip text in list row")
	}

	// Check detail page
	rrDetail := adminGetPage(t, app, fmt.Sprintf("/admin/signatures/%d", sigID), cookies)
	bodyDetail := rrDetail.Body.String()

	if strings.Contains(bodyDetail, publishAction) {
		t.Error("pending+consent sig must NOT have a Publish form in detail pane")
	}
	if !strings.Contains(bodyDetail, `aria-disabled="true"`) {
		t.Error("pending+consent sig must have aria-disabled button in detail pane")
	}
	if !strings.Contains(bodyDetail, "Not confirmed yet") {
		t.Error("pending+consent sig must show pending tooltip text in detail pane")
	}
}

// TestAdminPublishButton_noConsent asserts that a confirmed sig without consent
// renders a faux-disabled Publish button with the no-consent tooltip.
func TestAdminPublishButton_noConsent(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Sign WITHOUT consent, confirm
	csrfToken, signCookies := getCSRFToken(t, app)
	rr := postForm(app, "/en/sign", url.Values{
		"name":       {"Diana"},
		"email":      {"diana@example.com"},
		"csrf_token": {csrfToken},
	}, signCookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("sign: status = %d", rr.Code)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step: %v", err)
	}
	calls := app.Mailer.CallsTo("diana@example.com")
	if len(calls) == 0 {
		t.Fatal("no confirmation email sent")
	}
	if _, err := app.ConfirmationService.Confirm(calls[0].Token); err != nil {
		t.Fatalf("confirm: %v", err)
	}

	var sigID int64
	if err := app.DB.QueryRow(`SELECT id FROM signatures WHERE email = 'diana@example.com'`).Scan(&sigID); err != nil {
		t.Fatalf("get sig id: %v", err)
	}

	publishAction := fmt.Sprintf(`action="/admin/signatures/%d/publish"`, sigID)

	// List page
	rrList := adminGetPage(t, app, "/admin/signatures", cookies)
	body := rrList.Body.String()

	if strings.Contains(body, publishAction) {
		t.Error("no-consent sig must NOT have a Publish form in list row")
	}
	if !strings.Contains(body, `aria-disabled="true"`) {
		t.Error("no-consent sig must have aria-disabled button in list row")
	}
	if !strings.Contains(body, "No publish consent") {
		t.Error("no-consent sig must show no-consent tooltip text in list row")
	}
	if strings.Contains(body, "(No publish consent") {
		t.Error("old text note must be removed from list row")
	}

	// Detail page
	rrDetail := adminGetPage(t, app, fmt.Sprintf("/admin/signatures/%d", sigID), cookies)
	bodyDetail := rrDetail.Body.String()

	if strings.Contains(bodyDetail, publishAction) {
		t.Error("no-consent sig must NOT have a Publish form in detail pane")
	}
	if !strings.Contains(bodyDetail, `aria-disabled="true"`) {
		t.Error("no-consent sig must have aria-disabled button in detail pane")
	}
	if !strings.Contains(bodyDetail, "No publish consent") {
		t.Error("no-consent sig must show no-consent tooltip text in detail pane")
	}
	if strings.Contains(bodyDetail, "(No publish consent") {
		t.Error("old text note must be removed from detail pane")
	}
}

// TestAdminPublishButton_rejected asserts a rejected sig shows Un-reject only,
// no Publish button (disabled or otherwise).
func TestAdminPublishButton_rejected(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	sigID := seedConfirmedSig(t, app, "Eve", "eve@example.com")
	postAdminAction(t, app, sigID, "reject", cookies) //nolint:errcheck
	publishAction := fmt.Sprintf(`action="/admin/signatures/%d/publish"`, sigID)

	rrList := adminGetPage(t, app, "/admin/signatures", cookies)
	body := rrList.Body.String()

	if strings.Contains(body, publishAction) {
		t.Error("rejected sig must NOT have a Publish form in list")
	}
	if strings.Contains(body, `aria-disabled="true"`) {
		t.Error("rejected sig must NOT have faux-disabled Publish button in list")
	}
	if !strings.Contains(body, "Un-reject") {
		t.Error("rejected sig must have Un-reject button in list")
	}

	rrDetail := adminGetPage(t, app, fmt.Sprintf("/admin/signatures/%d", sigID), cookies)
	bodyDetail := rrDetail.Body.String()

	if strings.Contains(bodyDetail, publishAction) {
		t.Error("rejected sig must NOT have a Publish form in detail")
	}
	if strings.Contains(bodyDetail, `aria-disabled="true"`) {
		t.Error("rejected sig must NOT have faux-disabled Publish button in detail")
	}
	if !strings.Contains(bodyDetail, "Un-reject") {
		t.Error("rejected sig must have Un-reject button in detail")
	}
}

// TestAdminPublishButton_publishable asserts a confirmed+consent sig shows a
// live Publish form with a submit button.
func TestAdminPublishButton_publishable(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	sigID := seedConfirmedSig(t, app, "Frank", "frank@example.com")
	publishAction := fmt.Sprintf(`action="/admin/signatures/%d/publish"`, sigID)

	rrList := adminGetPage(t, app, "/admin/signatures", cookies)
	body := rrList.Body.String()

	if !strings.Contains(body, publishAction) {
		t.Error("publishable sig must have a Publish form in list row")
	}
	if strings.Contains(body, `aria-disabled="true"`) {
		t.Error("publishable sig must NOT have aria-disabled button in list row")
	}

	rrDetail := adminGetPage(t, app, fmt.Sprintf("/admin/signatures/%d", sigID), cookies)
	bodyDetail := rrDetail.Body.String()

	if !strings.Contains(bodyDetail, publishAction) {
		t.Error("publishable sig must have a Publish form in detail pane")
	}
	if strings.Contains(bodyDetail, `aria-disabled="true"`) {
		t.Error("publishable sig must NOT have aria-disabled button in detail pane")
	}
}
