package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"petition/internal/testhelper"
)

func TestPetitionAdmin_requiresAuth(t *testing.T) {
	app := testhelper.NewApp(t)

	rr := adminGetPage(t, app, "/admin/petition", nil)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("GET /admin/petition without auth: status = %d, want 303", rr.Code)
	}
}

func TestPetitionAdmin_pageRendered(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/petition", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Edit Petition Body") {
		t.Errorf("petition edit page missing 'Edit Petition Body'\ngot: %s", body)
	}
	if !strings.Contains(body, testhelper.InitialPetitionBody) {
		t.Errorf("petition edit page should show current body\ngot: %s", body)
	}
}

func TestPetitionAdmin_editCreatesNewVersion(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	var versionsBefore int
	app.DB.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsBefore) //nolint:errcheck

	newBody := "Updated petition text version 2"
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"body":       {newBody},
	}
	rr := postForm(app, "/admin/petition", form, allCookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /admin/petition: status = %d\nbody: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "Saved") {
		t.Errorf("response should contain 'Saved'\ngot: %s", rr.Body.String())
	}

	var versionsAfter int
	app.DB.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsAfter) //nolint:errcheck
	if versionsAfter != versionsBefore+1 {
		t.Errorf("petition_versions count: before=%d after=%d, want +1", versionsBefore, versionsAfter)
	}
}

func TestPetitionAdmin_publicPageShowsNewBody(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	newBody := "The new petition statement after edit"
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"body":       {newBody},
	}
	postForm(app, "/admin/petition", form, allCookies)

	// Public page should now show the new body
	rr := adminGetPage(t, app, "/", nil)
	if !strings.Contains(rr.Body.String(), newBody) {
		t.Errorf("public page should show new body\ngot: %s", rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), testhelper.InitialPetitionBody) {
		t.Errorf("public page should NOT show old body after edit\ngot: %s", rr.Body.String())
	}
}

func TestPetitionAdmin_existingSigRetainsOldVersion(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Get current version ID before signing
	var origVersionID int64
	app.DB.QueryRow(`SELECT MAX(id) FROM petition_versions`).Scan(&origVersionID) //nolint:errcheck

	// Sign under the original version
	signPending(t, app, "Alice", "alice@example.com")

	var aliceSigVersionID int64
	app.DB.QueryRow( //nolint:errcheck
		`SELECT petition_version_id FROM signatures WHERE email = 'alice@example.com'`,
	).Scan(&aliceSigVersionID)

	// Advance clock before editing so new version has a later created_at
	app.Clock.Advance(time.Second)

	// Edit the petition body (creates new version)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"body":       {"New body after alice signed"},
	}
	postForm(app, "/admin/petition", form, allCookies)

	// Alice's sig still points to the original version
	var sigVersionIDAfterEdit int64
	app.DB.QueryRow( //nolint:errcheck
		`SELECT petition_version_id FROM signatures WHERE email = 'alice@example.com'`,
	).Scan(&sigVersionIDAfterEdit)

	if sigVersionIDAfterEdit != aliceSigVersionID {
		t.Errorf("alice's sig version_id changed after edit: before=%d after=%d", aliceSigVersionID, sigVersionIDAfterEdit)
	}
	if sigVersionIDAfterEdit != origVersionID {
		t.Errorf("alice's sig should point to original version %d, got %d", origVersionID, sigVersionIDAfterEdit)
	}
}

func TestPetitionAdmin_editWritesAuditLog(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"body":       {"Audit test body"},
	}
	postForm(app, "/admin/petition", form, allCookies)

	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_body_edited'`).Scan(&count) //nolint:errcheck
	if count != 1 {
		t.Errorf("audit_log petition_body_edited count = %d, want 1", count)
	}
}

func TestPetitionAdmin_priorVersionsImmutable(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	origBody := testhelper.InitialPetitionBody

	// Edit twice, advancing clock between each to ensure distinct created_at
	for _, b := range []string{"Version 2", "Version 3"} {
		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		form := url.Values{"csrf_token": {csrfToken}, "body": {b}}
		postForm(app, "/admin/petition", form, allCookies)
	}

	// Original body still in petition_versions table
	var origCount int
	app.DB.QueryRow( //nolint:errcheck
		`SELECT COUNT(*) FROM petition_versions WHERE body = ?`, origBody,
	).Scan(&origCount)
	if origCount != 1 {
		t.Errorf("original petition version should still exist, got count=%d", origCount)
	}

	// Total versions = 3 (original + 2 edits)
	var total int
	app.DB.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&total) //nolint:errcheck
	if total != 3 {
		t.Errorf("total petition_versions = %d, want 3", total)
	}
}
