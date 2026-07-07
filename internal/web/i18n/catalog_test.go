package i18n

import (
	"strings"
	"testing"
	"time"
)

func TestNewCatalog_realRegistryPasses(t *testing.T) {
	// The real, embedded catalog must satisfy its own coverage check —
	// this is the "app refuses to start" guarantee exercised as a test.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("NewCatalog panicked on the real registry: %v", r)
		}
	}()
	NewCatalog()
}

func TestCheckCoverage_missingKeyNamesLocaleAndKey(t *testing.T) {
	keysByLocale := map[string]map[string]bool{
		"en": {"nav.news": true, "nav.contact": true},
		"de": {"nav.news": true},
	}
	registry := []Locale{{Code: "en", Default: true}, {Code: "de"}}
	err := checkCoverageForRegistry(registry, keysByLocale)
	if err == nil {
		t.Fatal("expected a coverage error, got nil")
	}
	if !strings.Contains(err.Error(), `"de"`) || !strings.Contains(err.Error(), "nav.contact") {
		t.Errorf("error %q must name the missing locale and key", err.Error())
	}
}

func TestCheckCoverage_completeRegistryPasses(t *testing.T) {
	keysByLocale := map[string]map[string]bool{
		"en": {"nav.news": true},
		"de": {"nav.news": true},
	}
	registry := []Locale{{Code: "en", Default: true}, {Code: "de"}}
	if err := checkCoverageForRegistry(registry, keysByLocale); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestLoc_T_missingKeyPanics(t *testing.T) {
	loc := NewCatalog().NewLoc("en")
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected T to panic on an unknown key")
		}
		if _, ok := r.(MissingKeyError); !ok {
			t.Fatalf("expected panic value to be MissingKeyError, got %T: %v", r, r)
		}
	}()
	loc.T("nav.newz")
}

func TestLoc_T_oddKvsPanics(t *testing.T) {
	loc := NewCatalog().NewLoc("en")
	defer func() {
		if recover() == nil {
			t.Fatal("expected T to panic on an odd number of kv arguments")
		}
	}()
	loc.T("count.bare", "count")
}

func TestLoc_T_nonStringKeyPanics(t *testing.T) {
	loc := NewCatalog().NewLoc("en")
	defer func() {
		if recover() == nil {
			t.Fatal("expected T to panic on a non-string kv key")
		}
	}()
	loc.T("count.bare", 1, 2)
}

func TestLoc_T_pluralAndInterpolation(t *testing.T) {
	loc := NewCatalog().NewLoc("en")
	if got, want := loc.T("count.bare", "count", 1), "1 person has signed"; got != want {
		t.Errorf("count.bare(1) = %q, want %q", got, want)
	}
	if got, want := loc.T("count.bare", "count", 5), "5 people have signed"; got != want {
		t.Errorf("count.bare(5) = %q, want %q", got, want)
	}
	if got, want := loc.T("count.with_goal", "count", 5, "goal", 10), "5 of 10 signatures"; got != want {
		t.Errorf("count.with_goal = %q, want %q", got, want)
	}
	if got, want := loc.T("count.with_goal", "count", 1, "goal", 10), "1 of 10 signature"; got != want {
		t.Errorf("count.with_goal(1) = %q, want %q", got, want)
	}
}

func TestLoc_T_frenchPluralRule_zeroAndOneAreSingular(t *testing.T) {
	// French CLDR: one = n <= 1, other = n > 1
	loc := NewCatalog().NewLoc("fr")
	if got := loc.T("count.bare", "count", 0); !strings.Contains(got, "personne a signé") {
		t.Errorf("count.bare(0) = %q, want singular form 'personne a signé'", got)
	}
	if got := loc.T("count.bare", "count", 1); !strings.Contains(got, "personne a signé") {
		t.Errorf("count.bare(1) = %q, want singular form 'personne a signé'", got)
	}
	if got := loc.T("count.bare", "count", 2); !strings.Contains(got, "personnes ont signé") {
		t.Errorf("count.bare(2) = %q, want plural form 'personnes ont signé'", got)
	}
}

func TestLoc_Date_french(t *testing.T) {
	loc := NewCatalog().NewLoc("fr")
	got := loc.Date(time.Date(2026, time.July, 7, 0, 0, 0, 0, time.UTC))
	if want := "7 juillet 2026"; got != want {
		t.Errorf("Date() = %q, want %q", got, want)
	}
}

func TestLoc_Lang_french(t *testing.T) {
	loc := NewCatalog().NewLoc("fr")
	if got := loc.Lang(); got != "fr" {
		t.Errorf("Lang() = %q, want %q", got, "fr")
	}
}

func TestLoc_T_numericDisplayUsesDigitGrouping(t *testing.T) {
	loc := NewCatalog().NewLoc("en")
	// The displayed count is comma-grouped even though CLDR plural selection
	// (here: "other", since 12345 != 1) still uses the raw numeric value.
	if got, want := loc.T("count.bare", "count", 12345), "12,345 people have signed"; got != want {
		t.Errorf("count.bare(12345) = %q, want %q", got, want)
	}
	if got, want := loc.T("count.with_goal", "count", 12345, "goal", 50000), "12,345 of 50,000 signatures"; got != want {
		t.Errorf("count.with_goal large = %q, want %q", got, want)
	}
}

func TestLoc_Num(t *testing.T) {
	loc := NewCatalog().NewLoc("en")
	if got, want := loc.Num(12345), "12,345"; got != want {
		t.Errorf("Num(12345) = %q, want %q", got, want)
	}
	var goal int64 = 500
	if got, want := loc.Num(&goal), "500"; got != want {
		t.Errorf("Num(*int64) = %q, want %q", got, want)
	}
	var nilGoal *int64
	if got, want := loc.Num(nilGoal), "0"; got != want {
		t.Errorf("Num(nil *int64) = %q, want %q (must not panic)", got, want)
	}
}

func TestLoc_Date(t *testing.T) {
	loc := NewCatalog().NewLoc("en")
	got := loc.Date(time.Date(2026, time.July, 7, 0, 0, 0, 0, time.UTC))
	if want := "7 July 2026"; got != want {
		t.Errorf("Date() = %q, want %q", got, want)
	}
}

func TestLoc_HTML_rendersMarkupUnescaped(t *testing.T) {
	loc := NewCatalog().NewLoc("en")
	got := string(loc.HTML("privacy.collect_body"))
	if !strings.Contains(got, "<strong>name</strong>") {
		t.Errorf("HTML() = %q, want it to contain unescaped <strong>name</strong>", got)
	}
}

func TestLoc_Lang(t *testing.T) {
	loc := NewCatalog().NewLoc("en")
	if got := loc.Lang(); got != "en" {
		t.Errorf("Lang() = %q, want %q", got, "en")
	}
}
