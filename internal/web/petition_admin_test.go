package web_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"petition/internal/blocks"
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
	if !strings.Contains(body, "flow-editor") {
		t.Errorf("petition edit page should have flow editor\ngot: %s", body)
	}
}

func TestPetitionAdmin_autosaveCreatesNoVersion(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	var versionsBefore int
	app.DB.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsBefore) //nolint:errcheck

	doc := blocks.PetitionBodyToDocument("Updated petition text")
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 1}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/petition/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("autosave: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}

	var versionsAfter int
	app.DB.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsAfter) //nolint:errcheck
	if versionsAfter != versionsBefore {
		t.Errorf("petition_versions count changed after autosave: before=%d after=%d, want no change", versionsBefore, versionsAfter)
	}
}

func TestPetitionAdmin_publicPageShowsPublishedBody(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	newBody := "The new petition statement after publish"

	// Autosave the new body (no version created)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	doc := blocks.PetitionBodyToDocument(newBody)
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 1}
	bodyBytes, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/petition/autosave", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("autosave: status = %d", rr.Code)
	}

	// Before publish, public page should still show the initial body
	rr = adminGetPage(t, app, "/en/", nil)
	if !strings.Contains(rr.Body.String(), testhelper.InitialPetitionBody) {
		t.Errorf("public page should show old body before publish\ngot: %s", rr.Body.String())
	}

	// Publish (mints a version)
	app.Clock.Advance(time.Second)
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	publishForm := url.Values{
		"csrf_token": {csrfToken2},
		"body":       {string(docJSON)},
	}
	rr2 := postForm(app, "/admin/petition/publish", publishForm, allCookies2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("publish: status = %d\nbody: %s", rr2.Code, rr2.Body.String())
	}

	// Public page should now show the new body
	rr = adminGetPage(t, app, "/en/", nil)
	if !strings.Contains(rr.Body.String(), newBody) {
		t.Errorf("public page should show new body after publish\ngot: %s", rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), testhelper.InitialPetitionBody) {
		t.Errorf("public page should NOT show old body after publish\ngot: %s", rr.Body.String())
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

	// Advance clock before publishing so new version has a later created_at
	app.Clock.Advance(time.Second)

	// Autosave then publish
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	doc := blocks.PetitionBodyToDocument("New body after alice signed")
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 1}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/petition/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("autosave: status = %d", rr.Code)
	}

	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	publishForm := url.Values{
		"csrf_token": {csrfToken2},
		"body":       {string(docJSON)},
	}
	postForm(app, "/admin/petition/publish", publishForm, allCookies2)

	// Alice's sig still points to the original version
	var sigVersionIDAfterEdit int64
	app.DB.QueryRow( //nolint:errcheck
		`SELECT petition_version_id FROM signatures WHERE email = 'alice@example.com'`,
	).Scan(&sigVersionIDAfterEdit)

	if sigVersionIDAfterEdit != aliceSigVersionID {
		t.Errorf("alice's sig version_id changed after publish: before=%d after=%d", aliceSigVersionID, sigVersionIDAfterEdit)
	}
	if sigVersionIDAfterEdit != origVersionID {
		t.Errorf("alice's sig should point to original version %d, got %d", origVersionID, sigVersionIDAfterEdit)
	}
}

func TestPetitionAdmin_publishWritesAuditLog(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Autosave first
	doc := blocks.PetitionBodyToDocument("Audit test body")
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 1}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/petition/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("autosave: status = %d", rr.Code)
	}

	// Publish
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	publishForm := url.Values{
		"csrf_token": {csrfToken2},
		"body":       {string(docJSON)},
	}
	postForm(app, "/admin/petition/publish", publishForm, allCookies2)

	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_published'`).Scan(&count) //nolint:errcheck
	if count != 1 {
		t.Errorf("audit_log petition_published count = %d, want 1", count)
	}

	// Verify no autosave audit entries
	var autosaveCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_body_edited'`).Scan(&autosaveCount) //nolint:errcheck
	if autosaveCount != 0 {
		t.Errorf("audit_log should have NO petition_body_edited entries for autosave, got %d", autosaveCount)
	}
}

func TestPetitionAdmin_autosaveNoAuditEntry(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	doc := blocks.PetitionBodyToDocument("No audit")
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 1}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/petition/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("autosave: status = %d", rr.Code)
	}

	var auditTotal int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action LIKE 'petition_%' OR action = 'article_saved' OR action = 'article_published'`).Scan(&auditTotal)
	if auditTotal != 0 {
		t.Errorf("audit_log has %d petition/article entries, want 0 for autosave-only session", auditTotal)
	}
}

func TestPetitionAdmin_goalSetShowsOnAdminAndPublicPage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{
		"csrf_token": {csrfToken},
		"goal":       {"500"},
	}
	rr := postForm(app, "/admin/petition/goal", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/petition/goal: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	rr = adminGetPage(t, app, "/admin/petition", cookies)
	if !strings.Contains(rr.Body.String(), "500") {
		t.Errorf("admin petition page should show goal 500\ngot: %s", rr.Body.String())
	}

	rr = adminGetPage(t, app, "/en/", nil)
	if !strings.Contains(rr.Body.String(), "of 500") {
		t.Errorf("public page should show 'of 500'\ngot: %s", rr.Body.String())
	}
}

func TestPetitionAdmin_goalClearRemovesGoal(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/petition/goal", url.Values{"csrf_token": {csrfToken}, "goal": {"200"}}, allCookies)

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/petition/goal", url.Values{"csrf_token": {csrfToken}, "goal": {""}}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/petition/goal (clear): status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	rr = adminGetPage(t, app, "/admin/petition", cookies)
	if !strings.Contains(rr.Body.String(), "No goal set") {
		t.Errorf("admin petition page should show 'No goal set' after clearing\ngot: %s", rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "of 200") {
		t.Errorf("admin petition page should not show old goal 200\ngot: %s", rr.Body.String())
	}
}

func TestPetitionAdmin_closedPageShowsClosedSection(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	form := url.Values{"csrf_token": {csrfToken}, "action": {"close"}}
	rr := postForm(app, "/admin/petition/open", form, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/petition/open (close): status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}

	rr = adminGetPage(t, app, "/en/", nil)
	if !strings.Contains(rr.Body.String(), "This petition is now closed") {
		t.Errorf("public page should show closed-petition section\ngot: %s", rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), `action="/en/sign"`) {
		t.Errorf("public page should NOT show sign form when closed\ngot: %s", rr.Body.String())
	}
}

func TestPetitionAdmin_closedBlocksSign(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/petition/open", url.Values{"csrf_token": {csrfToken}, "action": {"close"}}, allCookies)

	csrfToken2, publicCookies := getCSRFTokenWithCookies(t, app, nil)
	signForm := url.Values{
		"csrf_token": {csrfToken2},
		"name":       {"Bob"},
		"email":      {"bob@example.com"},
	}
	rr := postForm(app, "/en/sign", signForm, publicCookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /sign when closed: status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "This petition is now closed") {
		t.Errorf("POST /sign when closed should render closed section\ngot: %s", rr.Body.String())
	}

	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM signatures WHERE email = 'bob@example.com'`).Scan(&count) //nolint:errcheck
	if count != 0 {
		t.Errorf("signature should not be created when petition is closed, got count=%d", count)
	}
}

func TestPetitionAdmin_reopenRestoresSignForm(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/petition/open", url.Values{"csrf_token": {csrfToken}, "action": {"close"}}, allCookies)

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/petition/open", url.Values{"csrf_token": {csrfToken}, "action": {"open"}}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/petition/open (open): status = %d, want 303", rr.Code)
	}

	rr = adminGetPage(t, app, "/en/", nil)
	if strings.Contains(rr.Body.String(), "This petition is now closed") {
		t.Errorf("public page should NOT show closed section after reopening\ngot: %s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `action="/en/sign"`) {
		t.Errorf("public page should show sign form after reopening\ngot: %s", rr.Body.String())
	}
}

func TestPetitionAdmin_openCloseWritesAuditLog(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/petition/open", url.Values{"csrf_token": {csrfToken}, "action": {"close"}}, allCookies)

	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_closed'`).Scan(&count) //nolint:errcheck
	if count != 1 {
		t.Errorf("audit_log petition_closed count = %d, want 1", count)
	}
}

func TestPetitionAdmin_priorVersionsImmutable(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	origBody := testhelper.InitialPetitionBody

	var currentRev = 1
	// Edit and publish twice, advancing clock between each to ensure distinct created_at
	for _, b := range []string{"Version 2", "Version 3"} {
		app.Clock.Advance(time.Second)
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

		doc := blocks.PetitionBodyToDocument(b)
		docJSON, _ := json.Marshal(doc)
		payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: currentRev}
		body, _ := json.Marshal(payload)

		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/admin/petition/autosave", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrfToken)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("autosave for %q: status = %d", b, rr.Code)
		}

		var autosaveResp struct {
			Rev int `json:"rev"`
		}
		json.NewDecoder(rr.Body).Decode(&autosaveResp)
		currentRev = autosaveResp.Rev

		csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
		publishForm := url.Values{
			"csrf_token": {csrfToken2},
			"body":       {string(docJSON)},
		}
		postForm(app, "/admin/petition/publish", publishForm, allCookies2)
		// After publish, the new version's working copy starts at rev 1
		currentRev = 1
	}

	// Original body still exists in content_documents for the first version
	var origCount int
	app.DB.QueryRow( //nolint:errcheck
		`SELECT COUNT(*) FROM content_documents cd
		 JOIN petition_versions pv ON pv.id = cd.entity_id
		 WHERE cd.entity_type = 'petition_version'
		 AND cd.document LIKE ?`,
		`%`+origBody+`%`,
	).Scan(&origCount)
	if origCount < 1 {
		t.Errorf("original petition body should still exist in content_documents, got count=%d", origCount)
	}

	// Total versions = 3 (original + 2 publishes)
	var total int
	app.DB.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&total) //nolint:errcheck
	if total != 3 {
		t.Errorf("total petition_versions = %d, want 3", total)
	}
}

func TestPetitionAdmin_autosaveStaleRevReturnsConflict(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// First autosave (with rev 1)
	doc1 := blocks.PetitionBodyToDocument("First version")
	doc1JSON, _ := json.Marshal(doc1)
	payload1 := autosavePayload{Document: json.RawMessage(doc1JSON), Rev: 1}
	body1, _ := json.Marshal(payload1)

	rr1 := httptest.NewRecorder()
	req1 := httptest.NewRequest("POST", "/admin/petition/autosave", bytes.NewReader(body1))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req1.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr1, req1)
	if rr1.Code != http.StatusOK {
		t.Fatalf("first autosave: status = %d", rr1.Code)
	}

	var resp1 struct {
		Rev  int    `json:"rev"`
		Hash string `json:"hash"`
	}
	json.NewDecoder(rr1.Body).Decode(&resp1)

	// Second autosave with stale rev 1 (currently at resp1.Rev which is > 1)
	doc2 := blocks.PetitionBodyToDocument("Stale version")
	doc2JSON, _ := json.Marshal(doc2)
	payload2 := autosavePayload{Document: json.RawMessage(doc2JSON), Rev: 1}
	body2, _ := json.Marshal(payload2)

	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", "/admin/petition/autosave", bytes.NewReader(body2))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-CSRF-Token", csrfToken2)
	for _, c := range allCookies2 {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusConflict {
		t.Fatalf("stale rev: status = %d, want 409\nbody: %s", rr2.Code, rr2.Body.String())
	}

	var conflictResp struct {
		Rev     int    `json:"rev"`
		Hash    string `json:"hash"`
		SavedBy string `json:"saved_by"`
		SavedAt string `json:"saved_at"`
	}
	if err := json.NewDecoder(rr2.Body).Decode(&conflictResp); err != nil {
		t.Fatalf("decode conflict response: %v", err)
	}
	if conflictResp.Rev == 0 {
		t.Error("conflict Rev is 0")
	}
	if conflictResp.SavedBy == "" {
		t.Error("conflict SavedBy is empty")
	}
	if conflictResp.SavedAt == "" {
		t.Error("conflict SavedAt is empty")
	}
}

func TestPetitionAdmin_publishRejectsEmptyBody(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	form := url.Values{
		"csrf_token": {csrfToken},
		"body":       {""},
	}
	rr := postForm(app, "/admin/petition/publish", form, allCookies)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("publish with empty body: status = %d, want 422", rr.Code)
	}
}

func TestPetitionAdmin_publishShowsNewVersion(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	var versionsBefore int
	app.DB.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsBefore) //nolint:errcheck

	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	doc := blocks.PetitionBodyToDocument("Publish test body")
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 1}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/petition/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("autosave: status = %d", rr.Code)
	}

	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	app.Clock.Advance(time.Second)
	publishForm := url.Values{
		"csrf_token": {csrfToken2},
		"body":       {string(docJSON)},
	}

	// Write docJSON as the body value
	publishForm.Set("body", string(docJSON))

	rr2 := postForm(app, "/admin/petition/publish", publishForm, allCookies2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("publish: status = %d\nbody: %s", rr2.Code, rr2.Body.String())
	}

	var versionsAfter int
	app.DB.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsAfter) //nolint:errcheck
	if versionsAfter != versionsBefore+1 {
		t.Errorf("petition_versions count: before=%d after=%d, want +1", versionsBefore, versionsAfter)
	}
}
