package web_test

import (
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

// oracleCDBadgeDirty and oracleCDPublishChanges/oracleCDUpToDate are the
// literal markers rendered by admin_articles.html, admin_article_edit.html
// and admin_petition.html (all three key off the same i18n strings and the
// same "badge badge-dirty" CSS class). See issue #225.
const (
	oracleCDBadgeDirty     = "badge-dirty"
	oracleCDPublishChanges = "Publish changes"
	oracleCDUpToDate       = "Up to date"
)

// oracleCDPublishedArticle creates and publishes an Article via the real
// admin form endpoints, returning its id. The Article starts Published and
// up to date.
func oracleCDPublishedArticle(t *testing.T, app *testhelper.App, cookies []*http.Cookie, title string) int64 {
	t.Helper()
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	postForm(app, "/admin/articles", url.Values{
		"csrf_token": {csrfToken}, "title": {title}, "body": {"<p>Original body</p>"},
	}, allCookies)

	var id int64
	if err := app.DB.QueryRow(`SELECT id FROM articles WHERE title = ?`, title).Scan(&id); err != nil || id == 0 {
		t.Fatalf("article %q not created: %v", title, err)
	}

	csrfToken, allCookies = getCSRFTokenWithCookies(t, app, cookies)
	rr := postForm(app, "/admin/articles/"+itoa(id)+"/publish", url.Values{
		"csrf_token": {csrfToken}, "title": {title}, "body": {"<p>Original body</p>"},
	}, allCookies)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("publish article: status = %d, want 303\nbody: %s", rr.Code, rr.Body.String())
	}
	return id
}

// oracleCDMutateArticleWorkingDoc decodes the Article's en Working Copy,
// applies mutate to the parsed JSON object, and writes it back directly —
// bypassing every handler and service, exactly as the issue's "change only
// the Working Copy directly" instructs.
func oracleCDMutateArticleWorkingDoc(t *testing.T, app *testhelper.App, id int64, mutate func(doc map[string]any)) {
	t.Helper()
	var docJSON string
	if err := app.DB.QueryRow(`SELECT document FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage='working' AND locale='en'`, id).Scan(&docJSON); err != nil {
		t.Fatalf("read article working doc: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		t.Fatalf("unmarshal article working doc: %v", err)
	}
	mutate(doc)
	newJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal mutated article working doc: %v", err)
	}
	if _, err := app.DB.Exec(`UPDATE content_documents SET document=? WHERE entity_type='article' AND entity_id=? AND stage='working' AND locale='en'`, string(newJSON), id); err != nil {
		t.Fatalf("write mutated article working doc: %v", err)
	}
}

// oracleCDPublishedPetitionVersion autosaves then publishes the seeded
// Petition Body via the real admin endpoints, minting a Version. The
// Petition starts Published (at that Version) and up to date. Returns the
// minted Version's id.
func oracleCDPublishedPetitionVersion(t *testing.T, app *testhelper.App, cookies []*http.Cookie, bodyText string) int64 {
	t.Helper()
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
	doc := blocks.PetitionBodyToDocument(bodyText)
	docJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	payload := autosavePayload{Document: json.RawMessage(docJSON), Rev: 1}
	body, _ := json.Marshal(payload)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/petition/autosave", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfToken)
	for _, c := range allCookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("petition autosave: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}

	app.Clock.Advance(time.Second)
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	rr2 := postForm(app, "/admin/petition/publish", url.Values{
		"csrf_token": {csrfToken2}, "body": {string(docJSON)},
	}, allCookies2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("petition publish: status = %d, want 200\nbody: %s", rr2.Code, rr2.Body.String())
	}

	var versionID int64
	if err := app.DB.QueryRow(`SELECT id FROM petition_versions ORDER BY id DESC LIMIT 1`).Scan(&versionID); err != nil {
		t.Fatal(err)
	}
	return versionID
}

// oracleCDMutatePetitionWorkingDoc is oracleCDMutateArticleWorkingDoc's
// Petition Version counterpart.
func oracleCDMutatePetitionWorkingDoc(t *testing.T, app *testhelper.App, versionID int64, mutate func(doc map[string]any)) {
	t.Helper()
	var docJSON string
	if err := app.DB.QueryRow(`SELECT document FROM content_documents WHERE entity_type='petition_version' AND entity_id=? AND stage='working' AND locale='en'`, versionID).Scan(&docJSON); err != nil {
		t.Fatalf("read petition working doc: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		t.Fatalf("unmarshal petition working doc: %v", err)
	}
	mutate(doc)
	newJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal mutated petition working doc: %v", err)
	}
	if _, err := app.DB.Exec(`UPDATE content_documents SET document=? WHERE entity_type='petition_version' AND entity_id=? AND stage='working' AND locale='en'`, string(newJSON), versionID); err != nil {
		t.Fatalf("write mutated petition working doc: %v", err)
	}
}

func oracleCDFirstBlockIDMutator(newID string) func(doc map[string]any) {
	return func(doc map[string]any) {
		blocksArr := doc["blocks"].([]any)
		b0 := blocksArr[0].(map[string]any)
		b0["id"] = newID
	}
}

func oracleCDAddTranslationRecordMutator() func(doc map[string]any) {
	return func(doc map[string]any) {
		doc["translation"] = map[string]any{
			"$.title": map[string]any{"source_hash": "deadbeef", "provenance": "machine"},
		}
	}
}

func oracleCDSetTitleMutator(title string) func(doc map[string]any) {
	return func(doc map[string]any) {
		doc["title"] = title
	}
}

// TestOracleContentDocumentUnpublishedChanges pins today's two, deliberately
// separate, Unpublished changes rules (ADR-0042) against a Block-id-only
// change, a translation-record-only change, a hero-image-path change
// (Article only) and a title change — read from unchanged code, before any
// refactor. See issue #225/#224.
func TestOracleContentDocumentUnpublishedChanges(t *testing.T) {
	t.Run("block_id_only", func(t *testing.T) {
		t.Run("article", func(t *testing.T) {
			app := testhelper.NewApp(t)
			testhelper.SeedTestAdmin(t, app.DB, app.Clock)
			cookies := adminLogin(t, app)
			id := oracleCDPublishedArticle(t, app, cookies, "Block Id Only Article")
			oracleCDMutateArticleWorkingDoc(t, app, id, oracleCDFirstBlockIDMutator("changed-block-id-00000000"))

			listBody := adminGetPage(t, app, "/admin/articles", cookies).Body.String()
			if strings.Contains(listBody, oracleCDBadgeDirty) {
				t.Error("Article list should NOT show the dirty badge for a Block-id-only change")
			}
			editBody := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies).Body.String()
			if strings.Contains(editBody, oracleCDBadgeDirty) {
				t.Error("Article edit page should NOT show the dirty badge for a Block-id-only change")
			}
			if !strings.Contains(editBody, oracleCDUpToDate) {
				t.Error("Article publish button should read 'Up to date' for a Block-id-only change")
			}
		})

		t.Run("petition", func(t *testing.T) {
			app := testhelper.NewApp(t)
			testhelper.SeedTestAdmin(t, app.DB, app.Clock)
			cookies := adminLogin(t, app)
			versionID := oracleCDPublishedPetitionVersion(t, app, cookies, "Block id only petition body")
			oracleCDMutatePetitionWorkingDoc(t, app, versionID, oracleCDFirstBlockIDMutator("changed-petition-block-id-0000"))

			body := adminGetPage(t, app, "/admin/petition", cookies).Body.String()
			if !strings.Contains(body, oracleCDBadgeDirty) {
				t.Error("Petition page should show the dirty badge for a Block-id-only change")
			}
			if !strings.Contains(body, oracleCDPublishChanges) {
				t.Error("Petition save button should read 'Publish changes' for a Block-id-only change")
			}
		})
	})

	t.Run("translation_record_only", func(t *testing.T) {
		t.Run("article", func(t *testing.T) {
			app := testhelper.NewApp(t)
			testhelper.SeedTestAdmin(t, app.DB, app.Clock)
			cookies := adminLogin(t, app)
			id := oracleCDPublishedArticle(t, app, cookies, "Translation Record Only Article")
			oracleCDMutateArticleWorkingDoc(t, app, id, oracleCDAddTranslationRecordMutator())

			listBody := adminGetPage(t, app, "/admin/articles", cookies).Body.String()
			if strings.Contains(listBody, oracleCDBadgeDirty) {
				t.Error("Article list should NOT show the dirty badge for a translation-record-only change")
			}
			editBody := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies).Body.String()
			if strings.Contains(editBody, oracleCDBadgeDirty) {
				t.Error("Article edit page should NOT show the dirty badge for a translation-record-only change")
			}
			if !strings.Contains(editBody, oracleCDUpToDate) {
				t.Error("Article publish button should read 'Up to date' for a translation-record-only change")
			}
		})

		t.Run("petition", func(t *testing.T) {
			app := testhelper.NewApp(t)
			testhelper.SeedTestAdmin(t, app.DB, app.Clock)
			cookies := adminLogin(t, app)
			versionID := oracleCDPublishedPetitionVersion(t, app, cookies, "Translation record only petition body")
			oracleCDMutatePetitionWorkingDoc(t, app, versionID, oracleCDAddTranslationRecordMutator())

			body := adminGetPage(t, app, "/admin/petition", cookies).Body.String()
			if !strings.Contains(body, oracleCDBadgeDirty) {
				t.Error("Petition page should show the dirty badge for a translation-record-only change")
			}
			if !strings.Contains(body, oracleCDPublishChanges) {
				t.Error("Petition save button should read 'Publish changes' for a translation-record-only change")
			}
		})
	})

	t.Run("hero_image_only", func(t *testing.T) {
		app := testhelper.NewApp(t)
		testhelper.SeedTestAdmin(t, app.DB, app.Clock)
		cookies := adminLogin(t, app)
		id := oracleCDPublishedArticle(t, app, cookies, "Hero Image Only Article")
		if _, err := app.DB.Exec(`UPDATE articles SET image_path = 'uploads/new-hero.png' WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}

		listBody := adminGetPage(t, app, "/admin/articles", cookies).Body.String()
		if !strings.Contains(listBody, oracleCDBadgeDirty) {
			t.Error("Article list should show the dirty badge for a hero-image-path-only change")
		}
		editBody := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies).Body.String()
		if !strings.Contains(editBody, oracleCDBadgeDirty) {
			t.Error("Article edit page should show the dirty badge for a hero-image-path-only change")
		}
		if !strings.Contains(editBody, oracleCDPublishChanges) {
			t.Error("Article publish button should read 'Publish changes' for a hero-image-path-only change")
		}
	})

	t.Run("title_only", func(t *testing.T) {
		t.Run("article", func(t *testing.T) {
			app := testhelper.NewApp(t)
			testhelper.SeedTestAdmin(t, app.DB, app.Clock)
			cookies := adminLogin(t, app)
			id := oracleCDPublishedArticle(t, app, cookies, "Title Only Article")

			csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)
			postForm(app, "/admin/articles/"+itoa(id), url.Values{
				"csrf_token": {csrfToken}, "title": {"Changed Title"}, "body": {"<p>Original body</p>"},
			}, allCookies)

			listBody := adminGetPage(t, app, "/admin/articles", cookies).Body.String()
			if !strings.Contains(listBody, oracleCDBadgeDirty) {
				t.Error("Article list should show the dirty badge for a title-only change")
			}
			editBody := adminGetPage(t, app, "/admin/articles/"+itoa(id)+"/edit", cookies).Body.String()
			if !strings.Contains(editBody, oracleCDBadgeDirty) {
				t.Error("Article edit page should show the dirty badge for a title-only change")
			}
			if !strings.Contains(editBody, oracleCDPublishChanges) {
				t.Error("Article publish button should read 'Publish changes' for a title-only change")
			}
		})

		t.Run("petition", func(t *testing.T) {
			app := testhelper.NewApp(t)
			testhelper.SeedTestAdmin(t, app.DB, app.Clock)
			cookies := adminLogin(t, app)
			versionID := oracleCDPublishedPetitionVersion(t, app, cookies, "Title only petition body")
			oracleCDMutatePetitionWorkingDoc(t, app, versionID, oracleCDSetTitleMutator("Changed Petition Title"))

			body := adminGetPage(t, app, "/admin/petition", cookies).Body.String()
			if !strings.Contains(body, oracleCDBadgeDirty) {
				t.Error("Petition page should show the dirty badge for a title-only change")
			}
			if !strings.Contains(body, oracleCDPublishChanges) {
				t.Error("Petition save button should read 'Publish changes' for a title-only change")
			}
		})
	})
}
