package i18n

import (
	"reflect"
	"testing"
)

func presenceCodes(p Presence) []string {
	locales := p.PresentLocales()
	if len(locales) == 0 {
		return nil
	}
	codes := make([]string, len(locales))
	for i, l := range locales {
		codes[i] = l.Code
	}
	return codes
}

func TestNewPresence(t *testing.T) {
	tests := []struct {
		name         string
		codes        []string
		chain        []string
		wantCodes    []string
		wantXDefault string
	}{
		{
			name:         "unregistered codes dropped",
			codes:        []string{"de", "es", "fr"},
			chain:        []string{"en", "de", "fr"},
			wantCodes:    []string{"de", "fr"},
			wantXDefault: "de",
		},
		{
			name:         "input order kept",
			codes:        []string{"fr", "en", "de"},
			chain:        []string{"en", "de", "fr"},
			wantCodes:    []string{"fr", "en", "de"},
			wantXDefault: "en",
		},
		{
			name:         "default locale present is x-default",
			codes:        []string{"de", "en"},
			chain:        []string{"en", "de", "fr"},
			wantCodes:    []string{"de", "en"},
			wantXDefault: "en",
		},
		{
			name:         "default locale missing walks the chain",
			codes:        []string{"de", "fr"},
			chain:        []string{"en", "de", "fr"},
			wantCodes:    []string{"de", "fr"},
			wantXDefault: "de",
		},
		{
			name:         "chain order beats input order",
			codes:        []string{"de", "fr"},
			chain:        []string{"fr", "de", "en"},
			wantCodes:    []string{"de", "fr"},
			wantXDefault: "fr",
		},
		{
			name:         "nothing present",
			codes:        nil,
			chain:        []string{"en", "de", "fr"},
			wantCodes:    nil,
			wantXDefault: "en",
		},
		{
			name:         "only unregistered codes behaves like nothing present",
			codes:        []string{"es", "pt"},
			chain:        []string{"fr", "de", "en"},
			wantCodes:    nil,
			wantXDefault: "en",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewPresence(tt.codes, tt.chain)
			if got := presenceCodes(p); !reflect.DeepEqual(got, tt.wantCodes) {
				t.Errorf("PresentLocales() codes = %v, want %v", got, tt.wantCodes)
			}
			if got := p.XDefault(); got != tt.wantXDefault {
				t.Errorf("XDefault() = %q, want %q", got, tt.wantXDefault)
			}
		})
	}
}

func TestSitePresence(t *testing.T) {
	p := SitePresence([]string{"fr", "de", "en"})

	wantCodes := []string{"en", "de", "fr"}
	if got := presenceCodes(p); !reflect.DeepEqual(got, wantCodes) {
		t.Errorf("SitePresence codes = %v, want %v", got, wantCodes)
	}
	if got := p.XDefault(); got != "en" {
		t.Errorf("SitePresence XDefault() = %q, want %q", got, "en")
	}
}
