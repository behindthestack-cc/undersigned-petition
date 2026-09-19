package web_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"petition/internal/blocks"
	"petition/internal/testhelper"
)

// setupPetitionWithTranslations creates a petition version via autosave+publish and adds
// content_documents for the given locale-to-body map. Returns the version ID.
func setupPetitionWithTranslations(t *testing.T, app *testhelper.App, chain string, docs map[string]string) int64 {
	t.Helper()

	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)
	csrfToken, allCookies := getCSRFTokenWithCookies(t, app, cookies)

	// Autosave the English body then publish to create a version
	doc := blocks.PetitionBodyToDocument(docs["en"])
	docJSON, _ := json.Marshal(doc)

	// Autosave
	var autosaveRes struct {
		Rev int `json:"rev"`
	}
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
		t.Fatalf("autosave petition: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	json.NewDecoder(rr.Body).Decode(&autosaveRes)

	// Publish to create a version
	app.Clock.Advance(0)
	csrfToken2, allCookies2 := getCSRFTokenWithCookies(t, app, cookies)
	publishForm := url.Values{
		"csrf_token": {csrfToken2},
		"body":       {string(docJSON)},
	}
	rr2 := postForm(app, "/admin/petition/publish", publishForm, allCookies2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("publish petition: status = %d, want 200\nbody: %s", rr2.Code, rr2.Body.String())
	}

	var versionID int64
	app.DB.QueryRow(`SELECT id FROM petition_versions ORDER BY id DESC LIMIT 1`).Scan(&versionID) //nolint:errcheck
	if versionID == 0 {
		t.Fatal("petition version not created")
	}

	// Insert additional locale documents directly for locales other than 'en'
	for loc, body := range docs {
		if loc == "en" {
			continue
		}
		doc := blocks.PetitionBodyToDocument(body)
		docJSON, _ := json.Marshal(doc)
		app.DB.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES (?, ?, 'published', ?, ?, 1, ?)`,
			"petition_version", versionID, loc, string(docJSON), app.Clock.Now()) //nolint:errcheck
	}

	// Set fallback chain if specified
	if chain != "" {
		app.DB.Exec(`INSERT INTO settings (key, value) VALUES ('fallback_chain', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, chain) //nolint:errcheck
	}

	return versionID
}

func TestPetitionLocale_GermanFallsBackToEnglish(t *testing.T) {
	app := testhelper.NewApp(t)

	// Petition with only English body, no German or French
	_ = setupPetitionWithTranslations(t, app, "", map[string]string{
		"en": "We call for climate action now.",
	})

	// Request with German locale — no de doc, chain=[en,de,fr], falls back to en
	rr := adminGetPage(t, app, "/de/", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "We call for climate action now.") {
		t.Errorf("German locale should fall back to English body, got: %s", body)
	}
	if !strings.Contains(body, "nicht in Ihrer Sprache verfügbar") {
		t.Errorf("German locale falls back — should show fallback notice, got: %s", body)
	}
	if !strings.Contains(body, "English") {
		t.Errorf("fallback notice should include endonym 'English', got: %s", body)
	}
}

func TestPetitionLocale_CustomChainOutranksDefault(t *testing.T) {
	app := testhelper.NewApp(t)

	// Petition with en and fr bodies, no de
	_ = setupPetitionWithTranslations(t, app, "fr,en,de", map[string]string{
		"en": "English petition text.",
		"fr": "Texte de la pétition en français.",
	})

	// Request German locale, chain=fr,en,de — no de doc, falls back to fr (first in chain)
	rr := adminGetPage(t, app, "/de/", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /de/: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Texte de la pétition en français.") {
		t.Errorf("German locale with chain fr,en,de should fall back to French, got: %s", body)
	}
	if !strings.Contains(body, "Diese Seite ist noch nicht in Ihrer Sprache verfügbar") {
		t.Errorf("German locale falls back — should show German fallback notice, got: %s", body)
	}
	if !strings.Contains(body, "Français") {
		t.Errorf("fallback notice should include endonym 'Français', got: %s", body)
	}
}

func TestPetitionLocale_SigningFromFallenBackPageStampsSameVersion(t *testing.T) {
	app := testhelper.NewApp(t)

	// Create petition version for locale test
	_ = setupPetitionWithTranslations(t, app, "", map[string]string{
		"en": "Sign this petition now.",
	})

	// Get the current version ID
	var versionID int64
	app.DB.QueryRow(`SELECT id FROM petition_versions ORDER BY id DESC LIMIT 1`).Scan(&versionID) //nolint:errcheck

	// Get CSRF token (locale-independent cookie)
	csrfToken, allCookies := getCSRFToken(t, app)

	// Submit a signature from the German (fallen-back) page
	form := url.Values{
		"csrf_token": {csrfToken},
		"name":       {"Max Mustermann"},
		"email":      {"max@example.com"},
		"country":    {"Germany"},
	}
	rr := postForm(app, "/de/sign", form, allCookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /de/sign: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "Vielen Dank!") {
		t.Errorf("German signature should show German thank-you, got: %s", rr.Body.String())
	}

	// Assert the signature stamped the same version ID (locale-independent)
	var sigVersionID int64
	app.DB.QueryRow(`SELECT petition_version_id FROM signatures WHERE email = 'max@example.com'`).Scan(&sigVersionID) //nolint:errcheck
	if sigVersionID != versionID {
		t.Errorf("signature petition_version_id = %d, want %d", sigVersionID, versionID)
	}
}

func TestPetitionLocale_AdminReadsSourceLocale(t *testing.T) {
	app := testhelper.NewApp(t)

	_ = setupPetitionWithTranslations(t, app, "", map[string]string{
		"en": "Admin sees this English body.",
	})

	// Admin page should ignore the fallback chain and show source locale body
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	rr := adminGetPage(t, app, "/admin/petition", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /admin/petition: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Admin sees this English body.") {
		t.Errorf("admin page should show English body (source locale), got: %s", body)
	}
}

func TestPetitionLocale_EnglishReaderGetsEnglishDirectlyNoNotice(t *testing.T) {
	app := testhelper.NewApp(t)

	_ = setupPetitionWithTranslations(t, app, "", map[string]string{
		"en": "English petition body.",
	})

	// English reader — no fallback, no notice
	rr := adminGetPage(t, app, "/en/", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /en/: status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "English petition body.") {
		t.Errorf("English locale should show English body directly, got: %s", body)
	}
	if strings.Contains(body, "nicht in Ihrer Sprache verfügbar") {
		t.Errorf("English locale should NOT show fallback notice, got: %s", body)
	}
	if strings.Contains(body, "pas encore disponible dans votre langue") {
		t.Errorf("English locale should NOT show French fallback notice, got: %s", body)
	}
}
