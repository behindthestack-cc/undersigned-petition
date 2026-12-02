package web_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"petition/internal/blocks"
	"petition/internal/testhelper"
)

// oracleCDCSRFValueRe matches the one per-request random value found in these
// pages' bodies: the hidden csrf_token form field on the sign form. No other
// random value (e.g. session/csrf cookies) appears in the body — only in
// headers, which these oracles do not hash.
var oracleCDCSRFValueRe = regexp.MustCompile(`csrf_token" value="[^"]*"`)

// oracleCDBodyHash returns the SHA-256 (hex) of body after replacing the
// csrf_token form value with a fixed placeholder, so the hash is stable
// across requests. See issue #225.
func oracleCDBodyHash(body string) string {
	normalized := oracleCDCSRFValueRe.ReplaceAllString(body, `csrf_token" value="FIXED"`)
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

// TestOracleContentDocumentPublicPages pins today's public-page behaviour —
// status, Location, and a content hash of the whole body — for every public
// route, in every registered Locale, against a fixture with one stale
// translation per entity and the Default Fallback Chain. See issue #225/#224.
// No later ticket in spec #224 may change these literals; they are read from
// unchanged code, not computed by calling it.
func TestOracleContentDocumentPublicPages(t *testing.T) {
	app := testhelper.NewApp(t)

	// Article: en source, de Published Copy whose translation record is
	// stale (setupStaleArticle changes the en source after building the de
	// sidecar's hash, exactly as TestOracleStaleNotice's fixtures do).
	sourceDoc := blocks.ArticleBodyToDocument("English Title", "<p>English body text</p>")
	slug := setupStaleArticle(t, app, "", sourceDoc, "de", "German Title", "<p>German body text</p>")

	// Petition: the seeded latest Version, de Published Copy stale against
	// a changed en Published Copy.
	petBefore := oracleStaleWebDoc("Petition heading", "<p>Petition rich text</p>", "Petition quote", "Petition attribution")
	petAfter := oracleStaleWebDoc("Petition heading", "<p>Petition rich text CHANGED</p>", "Petition quote", "Petition attribution")
	petSidecar := oracleStaleWebSidecar(petBefore)
	petDe := oracleStaleWebTranslated(petBefore, petSidecar)
	setupOracleStaleWebPetition(t, app, petAfter, petDe)

	// Default Fallback Chain: no settings row written, so normalisedChain()
	// falls back to the full locale registry order (en, de, fr).

	rows := []struct {
		name         string
		path         string
		wantStatus   int
		wantLocation string
		wantHash     string
	}{
		{"root", "/", http.StatusFound, "/en/", "b25a3089e5216e4d4e89169be45d4a102b54f878ea160063158905db1906fbe5"},
		{"root_en", "/en/", http.StatusOK, "", "3ff131e4927a966fcacf64341a0ac92562ab0bc8814a0f7e0e9bd445240aadeb"},
		{"root_de", "/de/", http.StatusOK, "", "facdf46f2122dbb7922cf4d93d45cbcaaa616cd73897763d0f738d7668a15ce3"},
		{"root_fr", "/fr/", http.StatusOK, "", "c4a05a1c7dd85f68cb4a99c218b4e829d122cf739f5f27c07ee16f849a5a851d"},
		// /news without a locale prefix 404s rather than redirecting, unlike
		// "/" (ADR-0022: only "/" 302s on a missing prefix; every other
		// unprefixed public path is 404). Not a defect — documented intent.
		{"news", "/news", http.StatusNotFound, "", "b16e15764b8bc06c5c3f9f19bc8b99fa48e7894aa5a6ccdad65da49bbf564793"},
		{"news_en", "/en/news", http.StatusOK, "", "d76700f39faa1351f155f709170fc3f0d46bb393feedb6ecabe92f8aea22aaea"},
		{"news_de", "/de/news", http.StatusOK, "", "00f3f18c442dfb71e55f345668c728ee841a3108531a5fd40aaefe50a0d82257"},
		{"news_fr", "/fr/news", http.StatusOK, "", "e1fb4c3d7ed55e15677abb381475eeee2544f5c4faaeb41de45cb211408627ba"},
		{"news_slug", "/news/SLUG", http.StatusNotFound, "", "b16e15764b8bc06c5c3f9f19bc8b99fa48e7894aa5a6ccdad65da49bbf564793"},
		{"news_slug_en", "/en/news/SLUG", http.StatusOK, "", "993c8c3da1a1177e660c6828d4b6de38d8c158912b3c57870795fee029c495be"},
		{"news_slug_de", "/de/news/SLUG", http.StatusOK, "", "d574a67fa0f604b8460749f9f19448ee78855a5402fefeaef540ef0cc5a2fa8c"},
		{"news_slug_fr", "/fr/news/SLUG", http.StatusOK, "", "961b3f26cfb5c16c7d338ebb544f38e68be13c6145b7ef2313f56587f2b25043"},
	}

	for _, row := range rows {
		row := row
		t.Run(row.name, func(t *testing.T) {
			path := strings.Replace(row.path, "SLUG", slug, 1)
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, path, nil)
			app.Handler.ServeHTTP(rr, req)

			if rr.Code != row.wantStatus {
				t.Errorf("GET %s: status = %d, want %d\nbody: %s", path, rr.Code, row.wantStatus, rr.Body.String())
			}
			if got := rr.Header().Get("Location"); got != row.wantLocation {
				t.Errorf("GET %s: Location = %q, want %q", path, got, row.wantLocation)
			}
			if got := oracleCDBodyHash(rr.Body.String()); got != row.wantHash {
				t.Errorf("GET %s: body hash = %s, want %s\nbody: %s", path, got, row.wantHash, rr.Body.String())
			}
		})
	}

	t.Run("fragments", func(t *testing.T) {
		get := func(path string) string {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, path, nil)
			app.Handler.ServeHTTP(rr, req)
			return rr.Body.String()
		}

		t.Run("petition_de", func(t *testing.T) {
			body := get("/de/")
			if !strings.Contains(body, "DE: Petition heading") {
				t.Error("missing German body text on /de/")
			}
			if !strings.Contains(body, oracleStaleNoticeText) {
				t.Error("missing stale notice on /de/")
			}
		})

		t.Run("petition_fr", func(t *testing.T) {
			body := get("/fr/")
			// The Fallback Chain's choice: fr has no document, so the walk
			// (fr, then chain minus fr = en, de) resolves to en, the source
			// Locale — not de, even though de also exists.
			if !strings.Contains(body, "Petition rich text CHANGED") {
				t.Error("fallback body should be the English (source) text")
			}
			// Observed: the fallback notice is shown (requested != resolved
			// Locale); the resolved Locale is the source, which is never
			// stale, so the stale notice is absent.
			if !strings.Contains(body, "pas encore disponible dans votre langue") {
				t.Error("missing fallback notice on /fr/")
			}
			if strings.Contains(body, oracleStaleNoticeText) {
				t.Error("stale notice should be absent when resolved Locale is the source")
			}
		})

		t.Run("article_de", func(t *testing.T) {
			body := get("/de/news/" + slug)
			if !strings.Contains(body, "German Title") {
				t.Error("missing German title on /de/news/{slug}")
			}
			if !strings.Contains(body, oracleStaleNoticeText) {
				t.Error("missing stale notice on /de/news/{slug}")
			}
			// Observed hreflang set: de (requested/resolved) and en (source,
			// which has a Published Copy); no fr, since no fr document
			// exists for this Article.
			if !strings.Contains(body, `hreflang="de" href="/de/news/`+slug+`"`) {
				t.Error("missing de hreflang link")
			}
			if !strings.Contains(body, `hreflang="en" href="/en/news/`+slug+`"`) {
				t.Error("missing en hreflang link")
			}
			if strings.Contains(body, `hreflang="fr"`) {
				t.Error("unexpected fr hreflang link")
			}
		})

		t.Run("article_fr", func(t *testing.T) {
			body := get("/fr/news/" + slug)
			// Fallen-back title: fr has no document, so resolution falls
			// back to en, the source Locale.
			if !strings.Contains(body, "English Title") {
				t.Error("fallen-back title should be the English (source) title")
			}
			// Observed: the fallback notice is shown; the stale notice is
			// absent (resolved Locale is the source).
			if !strings.Contains(body, "pas encore disponible dans votre langue") {
				t.Error("missing fallback notice on /fr/news/{slug}")
			}
			if strings.Contains(body, oracleStaleNoticeText) {
				t.Error("stale notice should be absent when resolved Locale is the source")
			}
		})

		t.Run("news_list_de", func(t *testing.T) {
			body := get("/de/news")
			if !strings.Contains(body, "German Title") {
				t.Error("missing German title on /de/news")
			}
			if !strings.Contains(body, "German body text") {
				t.Error("missing German excerpt on /de/news")
			}
		})
	})
}
