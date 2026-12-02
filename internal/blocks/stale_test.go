package blocks

import (
	"reflect"
	"testing"
)

// staleTestDoc builds a Heading + Rich Text + Quote document, mirroring the
// oracle fixtures in internal/store and internal/web (issue #211), letting a
// row override any one field.
func staleTestDoc(headingText, richHTML, quoteText, quoteAttribution string) *Document {
	return &Document{
		Schema: 1,
		Blocks: []Block{
			{ID: "stale-heading", Type: BlockTypeHeading, Heading: &HeadingFields{Text: headingText, Level: 2}},
			{ID: "stale-richtext", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: richHTML}},
			{ID: "stale-quote", Type: BlockTypeQuote, Quote: &QuoteFields{Text: quoteText, Attribution: quoteAttribution}},
		},
	}
}

// staleTestDocNoQuote is the f_block_deleted shape: the Quote Block is gone.
func staleTestDocNoQuote(headingText, richHTML string) *Document {
	return &Document{
		Schema: 1,
		Blocks: []Block{
			{ID: "stale-heading", Type: BlockTypeHeading, Heading: &HeadingFields{Text: headingText, Level: 2}},
			{ID: "stale-richtext", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: richHTML}},
		},
	}
}

// staleTestSidecar builds a translation record covering every Text Slot of
// src, hashed through Extract + SourceHash — the one path every production
// caller and test fixture now goes through (ADR-0040).
func staleTestSidecar(src *Document, provenance string) TranslationSidecar {
	sidecar := TranslationSidecar{}
	for _, slot := range Extract(src) {
		sidecar[slot.Path] = TranslationEntry{
			SourceHash: SourceHash(slot.Text, slot.Markup),
			Provenance: provenance,
		}
	}
	return sidecar
}

// staleTestTranslated returns a document holding sidecar; its own Block
// content is irrelevant to StaleSlots, which only inspects the record and
// the source.
func staleTestTranslated(sidecar TranslationSidecar) *Document {
	return &Document{
		Schema:      1,
		Blocks:      []Block{{ID: "translated-placeholder", Type: BlockTypeHeading, Heading: &HeadingFields{Text: "placeholder", Level: 2}}},
		Translation: sidecar,
	}
}

func TestStaleSlots(t *testing.T) {
	rows := []struct {
		name        string
		buildBefore func() *Document
		buildAfter  func() *Document
		wantStale   bool
	}{
		{
			name: "a_word_change",
			buildBefore: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "b1_tag_swap",
			buildBefore: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign <strong>now</strong></p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign <em>now</em></p>", "Every tree counts", "A neighbour")
			},
			wantStale: false,
		},
		{
			name: "b2_href_edit",
			buildBefore: func() *Document {
				return staleTestDoc("Why we act", `<p>Sign <a href="https://example.org/a">now</a></p>`, "Every tree counts", "A neighbour")
			},
			buildAfter: func() *Document {
				return staleTestDoc("Why we act", `<p>Sign <a href="https://example.org/b">now</a></p>`, "Every tree counts", "A neighbour")
			},
			wantStale: false,
		},
		{
			name: "b3_wrap_new_element",
			buildBefore: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign <strong>now</strong></p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "c_case_only",
			buildBefore: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *Document {
				return staleTestDoc("Why We Act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "d_punctuation_only",
			buildBefore: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign now!</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "e_accent_only",
			buildBefore: func() *Document {
				return staleTestDoc("Why we act", "<p>Wir kämpfen für Bäume</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *Document {
				return staleTestDoc("Why we act", "<p>Wir kämpfen för Bäume</p>", "Every tree counts", "A neighbour")
			},
			wantStale: true,
		},
		{
			name: "f_block_deleted",
			buildBefore: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *Document { return staleTestDocNoQuote("Why we act", "<p>Sign now</p>") },
			wantStale:  true,
		},
		{
			name: "g_slot_emptied",
			buildBefore: func() *Document {
				return staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
			},
			buildAfter: func() *Document { return staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "") },
			wantStale:  true,
		},
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			before := row.buildBefore()
			after := row.buildAfter()
			sidecar := staleTestSidecar(before, "machine")
			translated := staleTestTranslated(sidecar)

			stale := StaleSlots(translated, after)
			got := len(stale) > 0
			if got != row.wantStale {
				t.Errorf("StaleSlots non-empty = %v, want %v (stale: %v)", got, row.wantStale, stale)
			}
		})
	}
}

func TestStaleSlots_HumanProvenanceChecked(t *testing.T) {
	// "It checks every entry in translated's translation record, regardless
	// of Provenance" — a human-provenance entry is staled exactly like a
	// machine one.
	before := staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
	after := staleTestDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
	sidecar := staleTestSidecar(before, "human")
	translated := staleTestTranslated(sidecar)

	stale := StaleSlots(translated, after)
	want := SlotPath("<stale-richtext>.html")
	found := false
	for _, p := range stale {
		if p == want {
			found = true
		}
	}
	if !found {
		t.Errorf("StaleSlots = %v, want to contain %q (human Provenance is checked)", stale, want)
	}
}

func TestStaleSlots_NilRecord(t *testing.T) {
	source := staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
	translated := &Document{Schema: 1, Blocks: []Block{{ID: "x", Type: BlockTypeHeading, Heading: &HeadingFields{Text: "x", Level: 2}}}}
	// translated.Translation is nil.

	if got := StaleSlots(translated, source); got != nil {
		t.Errorf("StaleSlots with nil record = %v, want nil", got)
	}
}

func TestStaleSlots_EmptyRecord(t *testing.T) {
	source := staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
	translated := &Document{
		Schema:      1,
		Blocks:      []Block{{ID: "x", Type: BlockTypeHeading, Heading: &HeadingFields{Text: "x", Level: 2}}},
		Translation: TranslationSidecar{},
	}

	if got := StaleSlots(translated, source); got != nil {
		t.Errorf("StaleSlots with empty record = %v, want nil", got)
	}
}

func TestStaleSlots_Ordering(t *testing.T) {
	// Source reading order first (heading, then quote text, then quote
	// attribution), then paths absent from the source, sorted.
	source := staleTestDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")

	sidecar := TranslationSidecar{
		// Present in source, all stale, given in reverse-of-reading-order
		// so the test actually exercises the sort.
		"<stale-quote>.attribution": {SourceHash: "wrong", Provenance: "machine"},
		"<stale-quote>.text":        {SourceHash: "wrong", Provenance: "machine"},
		"<stale-heading>.text":      {SourceHash: "wrong", Provenance: "machine"},
		// Absent from source, given out of alphabetical order.
		"<gone-2>.text": {SourceHash: "wrong", Provenance: "machine"},
		"<gone-1>.text": {SourceHash: "wrong", Provenance: "machine"},
	}
	translated := staleTestTranslated(sidecar)

	want := []SlotPath{
		"<stale-heading>.text",
		"<stale-quote>.text",
		"<stale-quote>.attribution",
		"<gone-1>.text",
		"<gone-2>.text",
	}
	got := StaleSlots(translated, source)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("StaleSlots order = %v, want %v", got, want)
	}
}
