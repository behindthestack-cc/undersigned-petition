package i18n

import "testing"

func TestResolveAcceptLanguage_de(t *testing.T) {
	got := ResolveAcceptLanguage("de")
	if got != "de" {
		t.Errorf("ResolveAcceptLanguage(%q) = %q, want %q", "de", got, "de")
	}
}

func TestResolveAcceptLanguage_fr(t *testing.T) {
	got := ResolveAcceptLanguage("fr")
	if got != "fr" {
		t.Errorf("ResolveAcceptLanguage(%q) = %q, want %q", "fr", got, "fr")
	}
}

func TestResolveAcceptLanguage_emptyFallsBackToDefault(t *testing.T) {
	got := ResolveAcceptLanguage("")
	if got != "en" {
		t.Errorf("ResolveAcceptLanguage(%q) = %q, want %q", "", got, "en")
	}
}

func TestResolveAcceptLanguage_unrecognizedFallsBackToDefault(t *testing.T) {
	got := ResolveAcceptLanguage("ja")
	if got != "en" {
		t.Errorf("ResolveAcceptLanguage(%q) = %q, want %q", "ja", got, "en")
	}
}

func TestResolveAcceptLanguage_qualityValues(t *testing.T) {
	got := ResolveAcceptLanguage("fr;q=0.9, de;q=0.8")
	if got != "fr" {
		t.Errorf("ResolveAcceptLanguage(%q) = %q, want %q", "fr;q=0.9, de;q=0.8", got, "fr")
	}
}

func TestResolveAcceptLanguage_higherQualityWins(t *testing.T) {
	got := ResolveAcceptLanguage("fr;q=0.5, de;q=0.9")
	if got != "de" {
		t.Errorf("ResolveAcceptLanguage(%q) = %q, want %q", "fr;q=0.5, de;q=0.9", got, "de")
	}
}

func TestResolveAcceptLanguage_regionalVariant(t *testing.T) {
	got := ResolveAcceptLanguage("de-DE")
	if got != "de" {
		t.Errorf("ResolveAcceptLanguage(%q) = %q, want %q", "de-DE", got, "de")
	}
}