package blocks

import (
	"encoding/json"
	"maps"
	"testing"
	"unicode"
)

// FuzzStaleSlots checks ADR-0040's staleness properties against the shared
// FuzzDocument corpus (per the ADR-0031 note: new fuzz properties may live
// on their own targets, seeded from the same corpus). It does not edit
// FuzzDocument or its file, so T2 can run against that target unchanged.
func FuzzStaleSlots(f *testing.F) {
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

		slots := Extract(&doc)
		if len(slots) == 0 {
			return
		}

		sidecar := TranslationSidecar{}
		for _, s := range slots {
			sidecar[s.Path] = TranslationEntry{SourceHash: SourceHash(s.Text, s.Markup), Provenance: "machine"}
		}
		translated := &Document{Schema: 1, Translation: sidecar}

		// P1: a translation record built from d against d itself is never stale.
		if stale := StaleSlots(translated, &doc); len(stale) != 0 {
			t.Fatalf("P1: record built from d against d is stale: %v", stale)
		}

		// P2: swapping strong<->em, or changing an href, in a source markup
		// slot never introduces staleness for that slot. Both edits are made
		// structurally through the tokenizer's side table, so the hashed
		// token stream is untouched by construction (ADR-0035) — this
		// exercises detokenize/retokenize end to end.
		for _, s := range slots {
			if !s.Markup {
				continue
			}
			tokenized, side := TokenizeSlot(s.Text, s.Markup)
			for num, entry := range side {
				changed := false
				newEntry := entry
				switch entry.Tag {
				case "strong":
					newEntry.Tag = "em"
					changed = true
				case "em":
					newEntry.Tag = "strong"
					changed = true
				}
				if entry.Href != "" {
					newEntry.Href = entry.Href + "-changed"
					changed = true
				}
				if !changed {
					continue
				}
				newSide := maps.Clone(side)
				newSide[num] = newEntry
				newText, err := DetokenizeSlot(tokenized, newSide, true)
				if err != nil {
					continue
				}
				checkStaleness(t, "P2", &doc, translated, s.Path, newText, false)
			}
		}

		// P3: changing a letter of a word in a slot's text yields that
		// slot's path. The letter is found in the slot's tokenized form,
		// which (unlike the raw markup) carries no tag names or hrefs, so
		// any letter found there is genuine text content.
		for _, s := range slots {
			tokenized, side := TokenizeSlot(s.Text, s.Markup)
			mutated, ok := mutateFirstLetter(tokenized)
			if !ok {
				continue
			}
			newText, err := DetokenizeSlot(mutated, side, s.Markup)
			if err != nil {
				continue
			}
			checkStaleness(t, "P3", &doc, translated, s.Path, newText, true)
		}
	})
}

// checkStaleness builds a clone of source with path's text replaced by
// newText, then asserts whether path appears in StaleSlots(translated, ...)
// matches wantStale.
func checkStaleness(t *testing.T, label string, source, translated *Document, path SlotPath, newText string, wantStale bool) {
	t.Helper()
	clone := cloneDocumentForFuzz(source)
	if clone == nil {
		return
	}
	if unplaced := Fill(clone, []Slot{{Path: path, Text: newText}}); len(unplaced) != 0 {
		return
	}

	stale := StaleSlots(translated, clone)
	got := false
	for _, p := range stale {
		if p == path {
			got = true
			break
		}
	}
	if got != wantStale {
		t.Fatalf("%s: path %q stale = %v, want %v (stale: %v)", label, path, got, wantStale, stale)
	}
}

func cloneDocumentForFuzz(d *Document) *Document {
	data, err := json.Marshal(d)
	if err != nil {
		return nil
	}
	var out Document
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	return &out
}

// mutateFirstLetter flips the first letter rune found in s to a different
// letter, returning the mutated string and true. Returns s, false if s holds
// no letter.
func mutateFirstLetter(s string) (string, bool) {
	runes := []rune(s)
	for i, r := range runes {
		if unicode.IsLetter(r) {
			if r == 'a' {
				runes[i] = 'b'
			} else {
				runes[i] = 'a'
			}
			return string(runes), true
		}
	}
	return s, false
}
