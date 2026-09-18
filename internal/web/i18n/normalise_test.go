package i18n

import (
	"reflect"
	"testing"
)

func TestNormaliseFallbackChain(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "empty degrades to registry order",
			raw:  "",
			want: []string{"en", "de", "fr"},
		},
		{
			name: "full explicit order preserved",
			raw:  "de,fr,en",
			want: []string{"de", "fr", "en"},
		},
		{
			name: "partial order appends rest in registry order",
			raw:  "fr",
			want: []string{"fr", "en", "de"},
		},
		{
			name: "unknown code dropped",
			raw:  "de,es,en",
			want: []string{"de", "en", "fr"},
		},
		{
			name: "duplicate deduped keeping first occurrence",
			raw:  "de,en,de,fr",
			want: []string{"de", "en", "fr"},
		},
		{
			name: "whitespace trimmed",
			raw:  "  de , fr , en ",
			want: []string{"de", "fr", "en"},
		},
		{
			name: "whitespace and empty segments",
			raw:  "de,,en, ,fr",
			want: []string{"de", "en", "fr"},
		},
		{
			name: "single entry puts that first",
			raw:  "de",
			want: []string{"de", "en", "fr"},
		},
		{
			name: "all registered codes in reverse",
			raw:  "fr,de,en",
			want: []string{"fr", "de", "en"},
		},
		{
			name: "unknown only degrades to registry",
			raw:  "es,pt",
			want: []string{"en", "de", "fr"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NormaliseFallbackChain(tt.raw)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("NormaliseFallbackChain(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestNormaliseFallbackChain_alwaysPermutation(t *testing.T) {
	inputs := []string{
		"",
		"de,fr,en",
		"fr",
		"de,es,en",
		"de,en,de,fr",
		"es,pt",
	}
	allCodes := registryCodes()

	for _, raw := range inputs {
		t.Run(raw, func(t *testing.T) {
			got := NormaliseFallbackChain(raw)
			if len(got) != len(allCodes) {
				t.Errorf("len = %d, want %d", len(got), len(allCodes))
			}
			seen := make(map[string]int, len(got))
			for i, code := range got {
				if j, ok := seen[code]; ok {
					t.Errorf("duplicate %q at positions %d and %d", code, j, i)
				}
				seen[code] = i
			}
			for _, code := range allCodes {
				if _, ok := seen[code]; !ok {
					t.Errorf("missing registered code %q", code)
				}
			}
		})
	}
}
