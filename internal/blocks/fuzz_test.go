package blocks

import (
	"encoding/json"
	"testing"
)

func FuzzDocument(f *testing.F) {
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

		// P4: a document containing an unknown block type survives
		// decode->encode byte-identically for that block.
		for i, b := range doc.Blocks {
			if !isRegisteredType(b.Type) && b.Raw != nil {
				blockOut, err := json.Marshal(b)
				if err != nil {
					t.Fatalf("P4 marshal unknown block %d: %v", i, err)
				}
				if string(blockOut) != string(b.Raw) {
					t.Fatalf("P4: unknown block %d bytes differ:\nwant: %s\ngot:  %s", i, string(b.Raw), string(blockOut))
				}
			}
		}

		slots := Extract(&doc)

		reSlots := Extract(&doc)
		if len(slots) != len(reSlots) {
			t.Fatalf("Extract not idempotent: %d vs %d", len(slots), len(reSlots))
		}
		for i := range slots {
			if slots[i].Path != reSlots[i].Path || slots[i].Text != reSlots[i].Text || slots[i].Policy != reSlots[i].Policy || slots[i].Markup != reSlots[i].Markup {
				t.Fatalf("Extract not idempotent at slot %d", i)
			}
		}

		unplaced := Fill(&doc, slots)
		if len(unplaced) != 0 {
			t.Fatalf("P1: Fill returned unplaced paths: %v", unplaced)
		}

		finalSlots := Extract(&doc)
		if len(finalSlots) != len(slots) {
			t.Fatalf("P1: slot count changed after Fill: %d vs %d", len(finalSlots), len(slots))
		}
		for i := range finalSlots {
			if finalSlots[i].Text != slots[i].Text {
				t.Fatalf("P1: slot %d text changed: %q vs %q", i, finalSlots[i].Text, slots[i].Text)
			}
		}

		markers := make([]Slot, len(slots))
		for i, s := range slots {
			markers[i] = Slot{Path: s.Path, Text: string("MARKER_" + s.Path), Policy: s.Policy, Markup: s.Markup}
		}

		unplaced2 := Fill(&doc, markers)
		for _, p := range unplaced2 {
			lookedUp := false
			for _, s := range slots {
				if s.Path == p {
					lookedUp = true
					break
				}
			}
			if !lookedUp {
				t.Fatalf("P2: Fill unplaced path %q was not in original slot list", p)
			}
		}

		reExtract := Extract(&doc)
		if len(reExtract) != len(markers) {
			t.Fatalf("P2: slot count mismatch: %d vs %d", len(reExtract), len(markers))
		}
		for i, s := range reExtract {
			if s.Path != markers[i].Path {
				t.Fatalf("P2: slot %d path changed: %q vs %q", i, s.Path, markers[i].Path)
			}
			if s.Policy != markers[i].Policy {
				t.Fatalf("P2: slot %d policy changed", i)
			}
			if s.Markup != markers[i].Markup {
				t.Fatalf("P2: slot %d markup changed", i)
			}
			if s.Text != markers[i].Text {
				t.Fatalf("P2: slot %d text = %q, want %q", i, s.Text, markers[i].Text)
			}
		}

		// P3: canonicalization is a fixpoint.
		// Canonicalizing twice equals canonicalizing once,
		// and decode-encode-decode equals decode.
		for i := range doc.Blocks {
			if doc.Blocks[i].Type == BlockTypeRichText && doc.Blocks[i].RichText != nil {
				html := doc.Blocks[i].RichText.HTML
				once := CanonicalizeHTML(html)
				twice := CanonicalizeHTML(once)
				if once != twice {
					t.Fatalf("P3: canonicalization not fixpoint: once=%q twice=%q", once, twice)
				}
			}
		}

		// P3 continued: decode-encode-decode equals decode
		marshaled, err := json.Marshal(&doc)
		if err != nil {
			t.Fatalf("P3 marshal: %v", err)
		}
		var reDoc Document
		if err := json.Unmarshal(marshaled, &reDoc); err != nil {
			t.Fatalf("P3 unmarshal: %v", err)
		}
		reMarshaled, err := json.Marshal(&reDoc)
		if err != nil {
			t.Fatalf("P3 re-marshal: %v", err)
		}
		var reReDoc Document
		if err := json.Unmarshal(reMarshaled, &reReDoc); err != nil {
			t.Fatalf("P3 re-unmarshal: %v", err)
		}
		for i := range doc.Blocks {
			if doc.Blocks[i].Type == BlockTypeRichText && doc.Blocks[i].RichText != nil {
				firstHTML := doc.Blocks[i].RichText.HTML
				secondHTML := reReDoc.Blocks[i].RichText.HTML
				if firstHTML != secondHTML {
					t.Fatalf("P3: decode-encode-decode != decode: block %d: %q vs %q", i, firstHTML, secondHTML)
				}
			}
		}

		// P5: tokenize-detokenize round-trip is identity on canonical markup.
		// Run on reReDoc so HTML has been canonicalized by decode-encode-decode.
		for i := range reReDoc.Blocks {
			if reReDoc.Blocks[i].Type == BlockTypeRichText && reReDoc.Blocks[i].RichText != nil {
				html := reReDoc.Blocks[i].RichText.HTML
				tok, side := TokenizeSlot(html, true)
				detok, err := DetokenizeSlot(tok, side, true)
				if err != nil {
					t.Fatalf("P5: DetokenizeSlot failed: %v", err)
				}
				if detok != html {
					t.Fatalf("P5: tokenize-detokenize round-trip: got %q, want %q", detok, html)
				}
				// Source hash is deterministic for same input.
				h1 := SourceHash(html, true)
				h2 := SourceHash(html, true)
				if h1 != h2 {
					t.Fatalf("P5: SourceHash not deterministic: %q vs %q", h1, h2)
				}
			}
		}

		out, err := json.Marshal(&doc)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		_ = out
	})
}

func fuzzSeeds(f *testing.F) {
	f.Add([]byte(`{"schema":1,"blocks":[]}`))
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<p>hello</p>"}]}`))
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"heading","text":"Title","level":2}]}`))
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"image","src":"/img.jpg","alt":"alt","title":"","caption":"","decorative":false}]}`))
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"quote","text":"Quote","attribution":"Author"}]}`))

	f.Add([]byte(`{"schema":1,"title":"","blocks":[]}`))
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<p>Petition body text.</p>"}]}`))

	sidecar := TranslationSidecar{"$.title": {SourceHash: "abc", Provenance: "machine"}}
	doc2 := &Document{Title: strPtr("Title"), Translation: sidecar}
	data2, _ := json.Marshal(doc2)
	f.Add(data2)

	doc3 := &Document{
		Title: strPtr("Title"),
		Translation: TranslationSidecar{
			"$.title": {SourceHash: SourceHash("Title", false), Provenance: "machine"},
		},
	}
	data3, _ := json.Marshal(doc3)
	f.Add(data3)

	f.Add([]byte(`{"schema":1,"unknown_key":"some_value","blocks":[]}`))
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"unknown_type","foo":"bar","nested":{"x":1}}]}`))

	// XSS payload seeds: tab-, entity-, and newline-obfuscated javascript: URLs
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<a href=\"java\tscript:alert(1)\">x</a>"}]}`))
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<a href=\"javascript:alert(1)\">x</a>"}]}`))
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<a href=\"jav\nascript:alert(1)\">x</a>"}]}`))

	// Nested-open <script> construction
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<div><script>alert(1)</script></div>"}]}`))

	// Event handlers with unusual quoting
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<p onclick=&quot;alert(1)&quot;>text</p>"}]}`))

	// Word-processor paste (inline rewrites + style attrs)
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<p class=\"MsoNormal\" style=\"margin:0in\">Hello <b>World</b></p>"}]}`))

	// Nested <div> soup
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<div><div><p>text</p></div></div>"}]}`))

	// Mis-nested tags
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<p><strong>bold<em>italic</strong></em></p>"}]}`))

	// Non-breaking space runs
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"hello\u00a0\u00a0world"}]}`))

	// Decomposed vs composed Unicode
	f.Add([]byte("{\"schema\":1,\"blocks\":[{\"id\":\"a\",\"type\":\"rich_text\",\"html\":\"<p>caf\\u0065\\u0301</p>\"}]}"))

	// Empty inline elements
	f.Add([]byte(`{"schema":1,"blocks":[{"id":"a","type":"rich_text","html":"<strong></strong>"}]}`))
}
