package web

import (
	"errors"
	"html/template"
	"strings"
	"testing"

	"petition/internal/blocks"
	"petition/internal/service"
	"petition/internal/web/i18n"
)

func TestPublishOutcomeCode(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"nil maps to no code", nil, ""},
		{"conflict", service.ErrPublishConflict, publishCodeConflict},
		{"refusal: no_title", service.PublishRefusalError{Reason: blocks.PublishRefusalNoTitle}, "no_title"},
		{"refusal: no_visible_text", service.PublishRefusalError{Reason: blocks.PublishRefusalNoVisibleText}, "no_visible_text"},
		{"refusal: image_alt", service.PublishRefusalError{Reason: blocks.PublishRefusalImageAlt}, "image_alt"},
		{"refusal: schema", service.PublishRefusalError{Reason: blocks.PublishRefusalSchema}, "schema"},
		{"another error is not mapped", errors.New("boom"), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := publishOutcomeCode(tc.err); got != tc.want {
				t.Errorf("publishOutcomeCode(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

func TestPublishOutcomeCode_ConflictWrapped(t *testing.T) {
	wrapped := errors.Join(errors.New("outer"), service.ErrPublishConflict)
	if got := publishOutcomeCode(wrapped); got != publishCodeConflict {
		t.Errorf("publishOutcomeCode(wrapped conflict) = %q, want %q", got, publishCodeConflict)
	}
}

func TestPublishOutcomeBanner(t *testing.T) {
	catalog := i18n.NewCatalog()

	codes := []string{"no_title", "no_visible_text", "image_alt", "schema", publishCodeConflict}
	langs := []string{"en", "de", "fr"}

	for _, code := range codes {
		for _, lang := range langs {
			t.Run(code+"/"+lang, func(t *testing.T) {
				loc := catalog.NewLoc(lang)
				text := publishBanner(loc, code)
				if text == "" {
					t.Errorf("publishBanner(%q, %q) = \"\", want non-empty text", lang, code)
				}
			})
		}
	}

	t.Run("unknown code renders no text", func(t *testing.T) {
		loc := catalog.NewLoc("en")
		if text := publishBanner(loc, "not-a-real-code"); text != "" {
			t.Errorf("publishBanner(unknown) = %q, want \"\"", text)
		}
	})

	t.Run("empty code renders no text", func(t *testing.T) {
		loc := catalog.NewLoc("en")
		if text := publishBanner(loc, ""); text != "" {
			t.Errorf("publishBanner(\"\") = %q, want \"\"", text)
		}
	})
}

// TestPublishOutcomeBannerTemplate checks the base.html "publish_banner" partial:
// it renders a role="alert" paragraph when given text, and nothing when
// given "" — so an unknown "?publish=" code (which publishBanner maps to no
// text) shows no banner.
func TestPublishOutcomeBannerTemplate(t *testing.T) {
	funcMap := template.FuncMap{
		"dict":       dict,
		"allLocales": func() []i18n.Locale { return i18n.Registry },
		"otherLocales": func(current string) []i18n.Locale {
			var others []i18n.Locale
			for _, l := range i18n.Registry {
				if l.Code != current {
					others = append(others, l)
				}
			}
			return others
		},
		"ogLocale":            i18n.OGLocale,
		"languageSwitchLinks": allLanguageSwitchLinks,
		"defaultLocaleCode":   func() string { return i18n.DefaultLocale().Code },
	}
	tmpl := template.Must(template.New("").Funcs(funcMap).ParseFS(templateFS, "templates/base.html"))

	t.Run("with text", func(t *testing.T) {
		var buf strings.Builder
		if err := tmpl.ExecuteTemplate(&buf, "publish_banner", "This changed since you loaded it."); err != nil {
			t.Fatalf("ExecuteTemplate: %v", err)
		}
		got := buf.String()
		if got == "" {
			t.Fatal("rendered nothing, want a banner")
		}
		if !strings.Contains(got, `role="alert"`) || !strings.Contains(got, "This changed since you loaded it.") {
			t.Errorf("rendered banner = %q, want role=alert and the text", got)
		}
	})

	t.Run("empty text renders nothing", func(t *testing.T) {
		var buf strings.Builder
		if err := tmpl.ExecuteTemplate(&buf, "publish_banner", ""); err != nil {
			t.Fatalf("ExecuteTemplate: %v", err)
		}
		if got := buf.String(); got != "" {
			t.Errorf("rendered %q, want empty", got)
		}
	})
}
