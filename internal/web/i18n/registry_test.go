package i18n

import "testing"

func TestResolveAcceptLanguage(t *testing.T) {
	tests := []struct {
		name   string
		accept string
		want   string
	}{
		{name: "de", accept: "de", want: "de"},
		{name: "fr", accept: "fr", want: "fr"},
		{name: "empty falls back to default", accept: "", want: "en"},
		{name: "unrecognized falls back to default", accept: "ja", want: "en"},
		{name: "quality values", accept: "fr;q=0.9, de;q=0.8", want: "fr"},
		{name: "higher quality wins", accept: "fr;q=0.5, de;q=0.9", want: "de"},
		{name: "regional variant", accept: "de-DE", want: "de"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveAcceptLanguage(tt.accept)
			if got != tt.want {
				t.Errorf("ResolveAcceptLanguage(%q) = %q, want %q", tt.accept, got, tt.want)
			}
		})
	}
}
