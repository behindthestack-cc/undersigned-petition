package web_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"petition/internal/blocks"
	"petition/internal/testhelper"
)

// heroWorkingCopyDoc returns the JSON for a Working Copy with three Blocks:
// a Heading, a Rich Text Block and an Image Block, plus the set of their ids.
func heroWorkingCopyDoc(title string) (docJSON string, blockIDs map[string]bool) {
	headingID := blocks.NewBlockID()
	richTextID := blocks.NewBlockID()
	imageID := blocks.NewBlockID()
	doc := &blocks.Document{
		Schema: 1,
		Title:  &title,
		Blocks: []blocks.Block{
			{ID: headingID, Type: blocks.BlockTypeHeading, Heading: &blocks.HeadingFields{Text: "A Heading", Level: 2}},
			{ID: richTextID, Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: "<p>Rich text</p>"}},
			{ID: imageID, Type: blocks.BlockTypeImage, Image: &blocks.ImageFields{Src: "https://example.org/x.jpg", Alt: "alt text"}},
		},
	}
	b, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return string(b), map[string]bool{headingID: true, richTextID: true, imageID: true}
}

// workingCopyBlocks reads the current working-copy document for an article
// and returns its decoded Blocks.
func workingCopyBlocks(t *testing.T, app *testhelper.App, id int64) []blocks.Block {
	t.Helper()
	var docJSON string
	if err := app.DB.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'article' AND entity_id = ? AND stage = 'working' AND locale = 'en'`, id).Scan(&docJSON); err != nil {
		t.Fatalf("read working copy: %v", err)
	}
	var doc blocks.Document
	if err := doc.UnmarshalJSON([]byte(docJSON)); err != nil {
		t.Fatalf("decode working copy: %v", err)
	}
	return doc.Blocks
}

// renderedBodyField renders a document's HTML exactly as the edit page's
// hidden "body" field does (store.Article.Body / blocks.RenderHTML).
func renderedBodyField(docJSON string) string {
	var doc blocks.Document
	if err := doc.UnmarshalJSON([]byte(docJSON)); err != nil {
		panic(err)
	}
	return string(blocks.RenderHTML(&doc))
}

// TestOracleHeroImage pins today's exact behaviour of
// POST /admin/articles/{id}/image, before any refactor (spec #214, ticket
// #215). Every expected value below is a literal observed by running the
// current code.
func TestOracleHeroImage(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	newArticleWithThreeBlocks := func(t *testing.T, title string) (id int64, blockIDs map[string]bool) {
		t.Helper()
		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		postForm(app, "/admin/articles", url.Values{
			"csrf_token": {csrfToken},
			"title":      {title},
			"body":       {"<p>seed</p>"},
		}, allCookies)
		if err := app.DB.QueryRow(`SELECT id FROM articles WHERE title = ?`, title).Scan(&id); err != nil {
			t.Fatalf("seed article: %v", err)
		}

		docJSON, ids := heroWorkingCopyDoc(title)
		csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
		rr := postForm(app, fmt.Sprintf("/admin/articles/%d", id), url.Values{
			"csrf_token": {csrfToken2},
			"title":      {title},
			"body":       {docJSON},
		}, allCookies2)
		if rr.Code != http.StatusOK {
			t.Fatalf("seed three-block working copy: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
		}
		return id, ids
	}

	currentBodyField := func(t *testing.T, id int64) string {
		t.Helper()
		var docJSON string
		if err := app.DB.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'article' AND entity_id = ? AND stage = 'working' AND locale = 'en'`, id).Scan(&docJSON); err != nil {
			t.Fatalf("read working copy: %v", err)
		}
		return renderedBodyField(docJSON)
	}

	t.Run("success", func(t *testing.T) {
		id, originalIDs := newArticleWithThreeBlocks(t, "Hero Success")
		body := currentBodyField(t, id)

		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		imgContent := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x02}
		t.Cleanup(func() { os.Remove(filepath.Join("uploads", sha256Hex(imgContent)+".jpg")) })

		reqBody, contentType, _ := multipartFileUpload("image", "f.jpg", imgContent, url.Values{
			"csrf_token": {csrfToken},
			"title":      {"Hero Success"},
			"body":       {body},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), reqBody)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
		}
		wantLocation := fmt.Sprintf("/admin/articles/%d/edit", id)
		if got := rr.Header().Get("Location"); got != wantLocation {
			t.Errorf("Location = %q, want %q", got, wantLocation)
		}

		var imagePath string
		app.DB.QueryRow(`SELECT COALESCE(image_path,'') FROM articles WHERE id = ?`, id).Scan(&imagePath) //nolint:errcheck
		wantPath := "/uploads/" + sha256Hex(imgContent) + ".jpg"
		if imagePath != wantPath {
			t.Errorf("image_path = %q, want %q", imagePath, wantPath)
		}

		onDisk, err := os.ReadFile(filepath.Join("uploads", sha256Hex(imgContent)+".jpg"))
		if err != nil {
			t.Fatalf("reading uploaded file: %v", err)
		}
		if !bytes.Equal(onDisk, imgContent) {
			t.Error("file on disk does not match uploaded bytes")
		}

		// working_copy_rewritten:
		// SUPERSEDED-BY-C3: the later "Publish is one act" spec (ADR-0038)
		// removes this re-save. Not flipped by any Uploads ticket.
		gotBlocks := workingCopyBlocks(t, app, id)
		if len(gotBlocks) != 1 {
			t.Fatalf("working copy blocks = %d, want 1: %+v", len(gotBlocks), gotBlocks)
		}
		if gotBlocks[0].Type != blocks.BlockTypeRichText {
			t.Errorf("working copy block type = %q, want %q", gotBlocks[0].Type, blocks.BlockTypeRichText)
		}
		if originalIDs[gotBlocks[0].ID] {
			t.Errorf("working copy block id = %q, want a new id (not one of the original three)", gotBlocks[0].ID)
		}
	})

	t.Run("over_10mb", func(t *testing.T) {
		id, _ := newArticleWithThreeBlocks(t, "Hero Over10MB")

		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		w.WriteField("csrf_token", csrfToken)
		w.WriteField("title", "Hero Over10MB")
		w.WriteField("body", "<p>Body</p>")
		part, err := w.CreateFormFile("image", "big.jpg")
		if err != nil {
			t.Fatal(err)
		}
		content := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 12<<20)...)
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
		w.Close()
		t.Cleanup(func() { os.Remove(filepath.Join("uploads", sha256Hex(content)+".jpg")) })

		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
		}
		if got := rr.Body.String(); got != "file too large: maximum 10MB\n" {
			t.Errorf("body = %q, want %q", got, "file too large: maximum 10MB\n")
		}
		if _, err := os.Stat(filepath.Join("uploads", sha256Hex(content)+".jpg")); !os.IsNotExist(err) {
			t.Error("file should not have been written")
		}
	})

	t.Run("wrong_type", func(t *testing.T) {
		id, originalIDs := newArticleWithThreeBlocks(t, "Hero WrongType")
		body := currentBodyField(t, id)

		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		svgContent := []byte(`<?xml version="1.0"?><svg></svg>`)
		reqBody, contentType, _ := multipartFileUpload("image", "f.svg", svgContent, url.Values{
			"csrf_token": {csrfToken},
			"title":      {"Hero WrongType"},
			"body":       {body},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), reqBody)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
		}
		if got := rr.Body.String(); got != "unsupported file type\n" {
			t.Errorf("body = %q, want %q", got, "unsupported file type\n")
		}

		// working_copy_rewritten_on_refusal:
		// SUPERSEDED-BY-C3: the later "Publish is one act" spec (ADR-0038)
		// removes this re-save. Not flipped by any Uploads ticket.
		gotBlocks := workingCopyBlocks(t, app, id)
		if len(gotBlocks) != 1 {
			t.Fatalf("working copy blocks = %d, want 1: %+v", len(gotBlocks), gotBlocks)
		}
		if gotBlocks[0].Type != blocks.BlockTypeRichText {
			t.Errorf("working copy block type = %q, want %q", gotBlocks[0].Type, blocks.BlockTypeRichText)
		}
		if originalIDs[gotBlocks[0].ID] {
			t.Errorf("working copy block id = %q, want a new id (not one of the original three)", gotBlocks[0].ID)
		}
	})

	t.Run("empty_file", func(t *testing.T) {
		id, _ := newArticleWithThreeBlocks(t, "Hero Empty")
		body := currentBodyField(t, id)

		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		reqBody, contentType, _ := multipartFileUpload("image", "f.jpg", []byte{}, url.Values{
			"csrf_token": {csrfToken},
			"title":      {"Hero Empty"},
			"body":       {body},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), reqBody)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422\nbody: %s", rr.Code, rr.Body.String())
		}
		if got := rr.Body.String(); got != "file is empty\n" {
			t.Errorf("body = %q, want %q", got, "file is empty\n")
		}
	})

	t.Run("missing_file", func(t *testing.T) {
		id, _ := newArticleWithThreeBlocks(t, "Hero Missing")
		body := currentBodyField(t, id)

		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		reqBody, contentType, _ := multipartFileUpload("", "", nil, url.Values{
			"csrf_token": {csrfToken},
			"title":      {"Hero Missing"},
			"body":       {body},
		})
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), reqBody)
		req.Header.Set("Content-Type", contentType)
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		// Today's behaviour: 500. ADR-0018 says 422; pinned as observed.
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500\nbody: %s", rr.Code, rr.Body.String())
		}
		if got := rr.Body.String(); got != "internal server error\n" {
			t.Errorf("body = %q, want %q", got, "internal server error\n")
		}
	})

	t.Run("urlencoded_body", func(t *testing.T) {
		id, _ := newArticleWithThreeBlocks(t, "Hero Urlencoded")
		body := currentBodyField(t, id)

		csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
		form := url.Values{
			"csrf_token": {csrfToken},
			"title":      {"Hero Urlencoded"},
			"body":       {body},
		}
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", fmt.Sprintf("/admin/articles/%d/image", id), bytes.NewBufferString(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range allCookies {
			req.AddCookie(c)
		}
		app.Handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500\nbody: %s", rr.Code, rr.Body.String())
		}
		if got := rr.Body.String(); got != "internal server error\n" {
			t.Errorf("body = %q, want %q", got, "internal server error\n")
		}
	})
}
