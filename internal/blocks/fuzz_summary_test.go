package blocks

import (
	"encoding/json"
	"strings"
	"testing"
)

// FuzzSummary pins "never glues two slots": the whitespace-split words of
// Summary(d) equal the concatenation, in reading order, of the
// whitespace-split words of each visible slot's text.
func FuzzSummary(f *testing.F) {
	fuzzSeeds(f)

	f.Fuzz(func(t *testing.T, data []byte) {
		var doc Document
		if err := json.Unmarshal(data, &doc); err != nil {
			return
		}

		if doc.Schema == 0 {
			doc.Schema = 1
		}

		for _, b := range doc.Blocks {
			if b.ID == "" {
				return
			}
		}

		var want []string
		for _, s := range Extract(&doc) {
			if !s.Visible {
				continue
			}
			text := s.Text
			if s.Markup {
				text = markupSlotText(text)
			}
			want = append(want, strings.Fields(text)...)
		}

		got := strings.Fields(Summary(&doc))

		if len(got) != len(want) {
			t.Fatalf("Summary word count = %d, want %d\nSummary: %q\nwant words: %v\ngot words: %v", len(got), len(want), Summary(&doc), want, got)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("word %d = %q, want %q\nSummary: %q", i, got[i], want[i], Summary(&doc))
			}
		}
	})
}
