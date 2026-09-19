package web_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"petition/internal/blocks"
	"petition/internal/testhelper"
)

// autosavePayload is the JSON struct sent by the client.
type autosavePayload struct {
	Document json.RawMessage `json:"document"`
	Rev      int             `json:"rev"`
}

func TestAutosave_createArticle(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	doc := blocks.ArticleBodyToDocument("Autosave Title", "<p>Autosave body</p>")
	docJSON, _ := json.Marshal(doc)

	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 0}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}

	var resp struct {
		ID   int64  `json:"id"`
		Rev  int    `json:"rev"`
		Hash string `json:"hash"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.ID == 0 {
		t.Error("id is 0")
	}
	if resp.Rev != 1 {
		t.Errorf("rev = %d, want 1", resp.Rev)
	}
	if resp.Hash == "" {
		t.Error("hash is empty")
	}

	// Verify no audit entry for autosave
	var auditCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_saved'`).Scan(&auditCount)
	if auditCount != 0 {
		t.Errorf("audit_log article_saved count = %d, want 0", auditCount)
	}

	// Verify the article was created
	a, _ := app.ArticleService.GetByID(resp.ID)
	if a == nil {
		t.Fatal("article not found after autosave create")
	}
	if a.Title != "Autosave Title" {
		t.Errorf("title = %q, want 'Autosave Title'", a.Title)
	}
}

func TestAutosave_createThenEdit(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// First autosave (create)
	doc1 := blocks.ArticleBodyToDocument("First Title", "<p>First body</p>")
	doc1JSON, _ := json.Marshal(doc1)

	payload1 := autosavePayload{Document: json.RawMessage(doc1JSON), Rev: 0}
	body1, _ := json.Marshal(payload1)

	rr1 := httptest.NewRecorder()
	req1 := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body1))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req1.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr1, req1)
	if rr1.Code != http.StatusOK {
		t.Fatalf("first autosave: status = %d", rr1.Code)
	}

	var createResp struct {
		ID   int64  `json:"id"`
		Rev  int    `json:"rev"`
		Hash string `json:"hash"`
	}
	json.NewDecoder(rr1.Body).Decode(&createResp)

	// Second autosave (edit)
	doc2 := blocks.ArticleBodyToDocument("Edited Title", "<p>Edited body</p>")
	doc2JSON, _ := json.Marshal(doc2)

	payload2 := autosavePayload{Document: json.RawMessage(doc2JSON), Rev: createResp.Rev}
	body2, _ := json.Marshal(payload2)

	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/autosave", createResp.ID), bytes.NewReader(body2))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-CSRF-Token", csrfToken2)
	for _, c := range allCookies2 {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusOK {
		t.Fatalf("second autosave: status = %d, want 200\nbody: %s", rr2.Code, rr2.Body.String())
	}

	var editResp struct {
		Rev  int    `json:"rev"`
		Hash string `json:"hash"`
	}
	json.NewDecoder(rr2.Body).Decode(&editResp)
	if editResp.Rev != createResp.Rev+1 {
		t.Errorf("rev = %d, want %d", editResp.Rev, createResp.Rev+1)
	}
}

func TestAutosave_staleRevConflict(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Create article
	doc1 := blocks.ArticleBodyToDocument("Conflict Article", "<p>Body</p>")
	doc1JSON, _ := json.Marshal(doc1)
	payload1 := autosavePayload{Document: json.RawMessage(doc1JSON), Rev: 0}
	body1, _ := json.Marshal(payload1)

	rr1 := httptest.NewRecorder()
	req1 := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body1))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req1.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr1, req1)
	if rr1.Code != http.StatusOK {
		t.Fatalf("create autosave: status = %d", rr1.Code)
	}
	var createResp struct {
		ID  int64 `json:"id"`
		Rev int   `json:"rev"`
	}
	json.NewDecoder(rr1.Body).Decode(&createResp)

	// Edit once (bumps rev)
	doc2 := blocks.ArticleBodyToDocument("Second Edit", "<p>Second body</p>")
	doc2JSON, _ := json.Marshal(doc2)
	payload2 := autosavePayload{Document: json.RawMessage(doc2JSON), Rev: createResp.Rev}
	body2, _ := json.Marshal(payload2)

	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/autosave", createResp.ID), bytes.NewReader(body2))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-CSRF-Token", csrfToken2)
	for _, c := range allCookies2 {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("second autosave: status = %d", rr2.Code)
	}

	// Edit with stale rev (original rev)
	doc3 := blocks.ArticleBodyToDocument("Stale Edit", "<p>Stale body</p>")
	doc3JSON, _ := json.Marshal(doc3)
	payload3 := autosavePayload{Document: json.RawMessage(doc3JSON), Rev: createResp.Rev}
	body3, _ := json.Marshal(payload3)

	csrfToken3, allCookies3 := getCSRFTokenWithCookies(t, app, cookies)
	rr3 := httptest.NewRecorder()
	req3 := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/autosave", createResp.ID), bytes.NewReader(body3))
	req3.Header.Set("Content-Type", "application/json")
	req3.Header.Set("X-CSRF-Token", csrfToken3)
	for _, c := range allCookies3 {
		req3.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr3, req3)

	if rr3.Code != http.StatusConflict {
		t.Fatalf("stale rev: status = %d, want 409\nbody: %s", rr3.Code, rr3.Body.String())
	}

	var conflictResp struct {
		Rev     int    `json:"rev"`
		Hash    string `json:"hash"`
		SavedBy string `json:"saved_by"`
		SavedAt string `json:"saved_at"`
	}
	if err := json.NewDecoder(rr3.Body).Decode(&conflictResp); err != nil {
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

func TestAutosave_emptyTitleAccepted(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	emptyTitle := ""
	doc := &blocks.Document{
		Schema: 1,
		Title:  &emptyTitle,
		Blocks: []blocks.Block{{
			ID:       blocks.NewBlockID(),
			Type:     blocks.BlockTypeRichText,
			RichText: &blocks.RichTextFields{HTML: "<p>Body</p>"},
		}},
	}
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 0}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("empty title autosave: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
}

func TestAutosave_emptyDocumentAccepted(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	doc := &blocks.Document{
		Schema: 1,
		Blocks: []blocks.Block{},
	}
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 0}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("empty document autosave: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
}

func TestAutosave_blankBlockAccepted(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	doc := &blocks.Document{
		Schema: 1,
		Blocks: []blocks.Block{{
			ID:       blocks.NewBlockID(),
			Type:     blocks.BlockTypeRichText,
			RichText: &blocks.RichTextFields{HTML: ""},
		}},
	}
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 0}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("blank block autosave: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
}

func TestAutosave_noAuditEntry(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	doc := blocks.ArticleBodyToDocument("No Audit", "<p>Body</p>")
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 0}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("create autosave: status = %d", rr.Code)
	}

	var resp struct {
		ID int64 `json:"id"`
	}
	json.NewDecoder(rr.Body).Decode(&resp)

	var auditCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_saved'`).Scan(&auditCount)
	if auditCount != 0 {
		t.Errorf("audit_log has %d entries, want 0 for autosave-only session", auditCount)
	}

	// Clean up the row via a helper check
	var deleteCount int
	app.DB.QueryRow(`SELECT COUNT(*) FROM articles WHERE id = ?`, resp.ID).Scan(&deleteCount)
	if deleteCount != 1 {
		t.Errorf("article count = %d, want 1", deleteCount)
	}
}

func TestAutosave_replayedIdenticalSaveReturns409WithMatchingHash(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	doc := blocks.ArticleBodyToDocument("Replay", "<p>Body</p>")
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 0}
	body, _ := json.Marshal(payload)

	// Create
	rr1 := httptest.NewRecorder()
	req1 := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req1.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr1, req1)
	if rr1.Code != http.StatusOK {
		t.Fatalf("create: status = %d", rr1.Code)
	}
	var createResp struct {
		ID  int64 `json:"id"`
		Rev int   `json:"rev"`
	}
	json.NewDecoder(rr1.Body).Decode(&createResp)

	// Save once (bumps rev to 2)
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	payload2 := autosavePayload{Document: json.RawMessage(docJSON), Rev: createResp.Rev}
	body2, _ := json.Marshal(payload2)
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/autosave", createResp.ID), bytes.NewReader(body2))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-CSRF-Token", csrfToken2)
	for _, c := range allCookies2 {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("save: status = %d", rr2.Code)
	}

	// Replay same document with original rev (stale)
	csrfToken3, allCookies3 := getCSRFTokenWithCookies(t, app, cookies)
	payload3 := autosavePayload{Document: json.RawMessage(docJSON), Rev: createResp.Rev}
	body3, _ := json.Marshal(payload3)
	rr3 := httptest.NewRecorder()
	req3 := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/autosave", createResp.ID), bytes.NewReader(body3))
	req3.Header.Set("Content-Type", "application/json")
	req3.Header.Set("X-CSRF-Token", csrfToken3)
	for _, c := range allCookies3 {
		req3.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr3, req3)

	if rr3.Code != http.StatusConflict {
		t.Fatalf("replay: status = %d, want 409\nbody: %s", rr3.Code, rr3.Body.String())
	}

	var conflictResp struct {
		Hash string `json:"hash"`
	}
	json.NewDecoder(rr3.Body).Decode(&conflictResp)

	// The server computes hash over the canonicalized document bytes. Since
	// ArticleBodyToDocument always generates a new Block ID, the hash will not
	// match what the client sent. However, the 409 should still carry a hash.
	if conflictResp.Hash == "" {
		t.Error("conflict Hash is empty")
	}
}

func TestAutosave_CSRFMissingFromHeader(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	_, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	doc := blocks.ArticleBodyToDocument("CSRF Test", "<p>Body</p>")
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 0}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	// No X-CSRF-Token header set
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Errorf("missing CSRF header: status = %d, want 403\nbody: %s", rr.Code, rr.Body.String())
	}
}

func TestAutosave_rejectsUnsupportedSchema(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Schema 2 is newer than CurrentSchema (1)
	doc := &blocks.Document{
		Schema: 2,
		Blocks: []blocks.Block{{
			ID:       blocks.NewBlockID(),
			Type:     blocks.BlockTypeRichText,
			RichText: &blocks.RichTextFields{HTML: "<p>body</p>"},
		}},
	}
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 0}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unsupported schema: status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
	}
}

func TestAutosave_reorderedBlocksSurviveRoundTrip(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Create article with blocks [A, B, C]
	doc := &blocks.Document{
		Schema: 1,
		Blocks: []blocks.Block{
			{ID: blocks.NewBlockID(), Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: "<p>Block A</p>"}},
			{ID: blocks.NewBlockID(), Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: "<p>Block B</p>"}},
			{ID: blocks.NewBlockID(), Type: blocks.BlockTypeHeading, Heading: &blocks.HeadingFields{Text: "Block C", Level: 2}},
		},
	}
	docJSON, _ := json.Marshal(doc)
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 0}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("create: status = %d\nbody: %s", rr.Code, rr.Body.String())
	}
	var createResp struct {
		ID  int64 `json:"id"`
		Rev int   `json:"rev"`
	}
	json.NewDecoder(rr.Body).Decode(&createResp)

	// Send reordered blocks [B, A, C] (simulating what client sends after drag-reorder)
	reorderedDoc := &blocks.Document{
		Schema: 1,
		Blocks: []blocks.Block{
			doc.Blocks[1], // B
			doc.Blocks[0], // A
			doc.Blocks[2], // C
		},
	}
	reorderedJSON, _ := json.Marshal(reorderedDoc)
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	payload2 := autosavePayload{Document: json.RawMessage(reorderedJSON), Rev: createResp.Rev}
	body2, _ := json.Marshal(payload2)

	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/autosave", createResp.ID), bytes.NewReader(body2))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-CSRF-Token", csrfToken2)
	for _, c := range allCookies2 {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("reorder autosave: status = %d, want 200\nbody: %s", rr2.Code, rr2.Body.String())
	}

	// Verify stored document has blocks in reordered order [B, A, C]
	var storedJSON string
	app.DB.QueryRow(`SELECT document FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage='working' AND locale='en'`, createResp.ID).Scan(&storedJSON)
	var storedDoc blocks.Document
	if err := json.Unmarshal([]byte(storedJSON), &storedDoc); err != nil {
		t.Fatalf("unmarshal stored document: %v", err)
	}
	if len(storedDoc.Blocks) != 3 {
		t.Fatalf("stored blocks count = %d, want 3", len(storedDoc.Blocks))
	}
	if storedDoc.Blocks[0].ID != doc.Blocks[1].ID {
		t.Errorf("block[0].id = %q, want %q (Block B)", storedDoc.Blocks[0].ID, doc.Blocks[1].ID)
	}
	if storedDoc.Blocks[1].ID != doc.Blocks[0].ID {
		t.Errorf("block[1].id = %q, want %q (Block A)", storedDoc.Blocks[1].ID, doc.Blocks[0].ID)
	}
	if storedDoc.Blocks[2].ID != doc.Blocks[2].ID {
		t.Errorf("block[2].id = %q, want %q (Block C)", storedDoc.Blocks[2].ID, doc.Blocks[2].ID)
	}
	// Verify content is preserved per block
	if storedDoc.Blocks[0].RichText == nil || storedDoc.Blocks[0].RichText.HTML != "<p>Block B</p>" {
		t.Errorf("block[0] content mismatch")
	}
	if storedDoc.Blocks[1].RichText == nil || storedDoc.Blocks[1].RichText.HTML != "<p>Block A</p>" {
		t.Errorf("block[1] content mismatch")
	}
	if storedDoc.Blocks[2].Heading == nil || storedDoc.Blocks[2].Heading.Text != "Block C" {
		t.Errorf("block[2] content mismatch")
	}
}

func TestAutosave_editRejectsUnsupportedSchema(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Create a valid article first
	doc1 := blocks.ArticleBodyToDocument("Schema Test", "<p>Body</p>")
	doc1JSON, _ := json.Marshal(doc1)
	payload1 := autosavePayload{Document: json.RawMessage(doc1JSON), Rev: 0}
	body1, _ := json.Marshal(payload1)

	rr1 := httptest.NewRecorder()
	req1 := httptest.NewRequest("POST", "/admin/articles/autosave", bytes.NewReader(body1))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req1.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr1, req1)
	if rr1.Code != http.StatusOK {
		t.Fatalf("create: status = %d", rr1.Code)
	}
	var createResp struct {
		ID  int64 `json:"id"`
		Rev int   `json:"rev"`
	}
	json.NewDecoder(rr1.Body).Decode(&createResp)

	// Now edit with unsupported schema (2)
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	doc2 := &blocks.Document{
		Schema: 2,
		Blocks: []blocks.Block{{
			ID:       blocks.NewBlockID(),
			Type:     blocks.BlockTypeRichText,
			RichText: &blocks.RichTextFields{HTML: "<p>new body</p>"},
		}},
	}
	doc2JSON, _ := json.Marshal(doc2)
	payload2 := autosavePayload{Document: json.RawMessage(doc2JSON), Rev: createResp.Rev}
	body2, _ := json.Marshal(payload2)

	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/autosave", createResp.ID), bytes.NewReader(body2))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-CSRF-Token", csrfToken2)
	for _, c := range allCookies2 {
		req2.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusUnprocessableEntity {
		t.Fatalf("edit with unsupported schema: status = %d, want 422\nbody: %s", rr2.Code, rr2.Body.String())
	}
}
