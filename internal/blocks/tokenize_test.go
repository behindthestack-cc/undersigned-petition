package blocks

import (
	"strings"
	"testing"
)

func TestTokenizeRichText(t *testing.T) {
	input := "<p>Hello <strong>world</strong></p>"
	tokenized, side := TokenizeSlot(input, true)

	if strings.Contains(tokenized, "<") {
		t.Errorf("tokenized text contains '<': %q", tokenized)
	}

	if len(side) != 2 {
		t.Fatalf("side table has %d entries, want 2", len(side))
	}

	entry1 := side[1]
	if entry1.Tag != "p" {
		t.Errorf("token 1 tag = %q, want 'p'", entry1.Tag)
	}
	entry2 := side[2]
	if entry2.Tag != "strong" {
		t.Errorf("token 2 tag = %q, want 'strong'", entry2.Tag)
	}

	reconstructed, err := DetokenizeSlot(tokenized, side, true)
	if err != nil {
		t.Fatalf("DetokenizeSlot: %v", err)
	}
	if reconstructed != input {
		t.Errorf("round-trip:\n  got:  %q\n  want: %q", reconstructed, input)
	}
}

func TestTokenizeVoidElement(t *testing.T) {
	input := "<p>hello<br>world</p>"
	tokenized, side := TokenizeSlot(input, true)

	if len(side) != 2 {
		t.Fatalf("side table has %d entries, want 2", len(side))
	}

	reconstructed, err := DetokenizeSlot(tokenized, side, true)
	if err != nil {
		t.Fatalf("DetokenizeSlot: %v", err)
	}
	if reconstructed != input {
		t.Errorf("round-trip:\n  got:  %q\n  want: %q", reconstructed, input)
	}
}

func TestTokenizeLink(t *testing.T) {
	input := `<p><a href="https://example.com">click</a></p>`
	tokenized, side := TokenizeSlot(input, true)

	if len(side) != 2 {
		t.Fatalf("side table has %d entries, want 2", len(side))
	}

	entry := side[2]
	if entry.Tag != "a" {
		t.Errorf("token 2 tag = %q, want 'a'", entry.Tag)
	}
	if entry.Href != "https://example.com" {
		t.Errorf("token 2 href = %q, want 'https://example.com'", entry.Href)
	}

	reconstructed, err := DetokenizeSlot(tokenized, side, true)
	if err != nil {
		t.Fatalf("DetokenizeSlot: %v", err)
	}
	if reconstructed != input {
		t.Errorf("round-trip:\n  got:  %q\n  want: %q", reconstructed, input)
	}
}

func TestTokenizeIdentityOnPlainText(t *testing.T) {
	cases := []struct {
		text   string
		markup bool
	}{
		{"Hello world", false},
		{"Section heading", false},
		{"Alt text for image", false},
		{"", false},
	}

	for _, tc := range cases {
		tokenized, side := TokenizeSlot(tc.text, tc.markup)
		if tokenized != tc.text {
			t.Errorf("identity: got %q, want %q", tokenized, tc.text)
		}
		if side != nil {
			t.Errorf("side table should be nil for non-markup, got %v", side)
		}
		reconstructed, err := DetokenizeSlot(tokenized, side, tc.markup)
		if err != nil {
			t.Errorf("DetokenizeSlot error: %v", err)
		}
		if reconstructed != tc.text {
			t.Errorf("detokenize identity: got %q, want %q", reconstructed, tc.text)
		}
	}
}

func TestTokenNumberingRestartsPerSlot(t *testing.T) {
	html1 := "<p>first</p>"
	html2 := "<strong>second</strong>"

	tok1, side1 := TokenizeSlot(html1, true)
	tok2, side2 := TokenizeSlot(html2, true)

	if !strings.Contains(tok1, "«1»") {
		t.Errorf("first slot should contain token 1, got: %q", tok1)
	}
	if !strings.Contains(tok2, "«1»") {
		t.Errorf("second slot should also contain token 1, got: %q", tok2)
	}

	if len(side1) != 1 || side1[1].Tag != "p" {
		t.Errorf("first slot side: got %v", side1)
	}
	if len(side2) != 1 || side2[1].Tag != "strong" {
		t.Errorf("second slot side: got %v", side2)
	}
}

func TestDetokenizeUnknownToken(t *testing.T) {
	_, err := DetokenizeSlot("«99»text»99»", SideTable{1: {Tag: "p"}}, true)
	if err == nil {
		t.Fatal("expected error for unknown token number, got nil")
	}
}

func TestDetokenizeUnbalancedPair(t *testing.T) {
	// Opening without closing
	_, err := DetokenizeSlot("«1»text", SideTable{1: {Tag: "p"}}, true)
	if err == nil {
		t.Fatal("expected error for missing close token, got nil")
	}
	// Closing without opening
	_, err = DetokenizeSlot("»1»", SideTable{1: {Tag: "p"}}, true)
	if err == nil {
		t.Fatal("expected error for close without open, got nil")
	}
	// Mismatched numbers
	_, err = DetokenizeSlot("«1»text»2»", SideTable{1: {Tag: "p"}, 2: {Tag: "strong"}}, true)
	if err == nil {
		t.Fatal("expected error for mismatched numbers, got nil")
	}
}

func TestTokenizeMalformedToken(t *testing.T) {
	// Non-numeric token
	_, err := DetokenizeSlot("«abc»", SideTable{}, true)
	if err == nil {
		t.Fatal("expected error for malformed token, got nil")
	}
}

func TestSourceHashBrossVsStrong(t *testing.T) {
	htmlB := "<p>hello <b>world</b></p>"
	htmlStrong := "<p>hello <strong>world</strong></p>"

	canonB := CanonicalizeHTML(htmlB)
	canonStrong := CanonicalizeHTML(htmlStrong)

	if canonB != canonStrong {
		t.Fatalf("canonical forms differ: %q vs %q", canonB, canonStrong)
	}

	hashB := SourceHash(canonB, true)
	hashStrong := SourceHash(canonStrong, true)
	if hashB != hashStrong {
		t.Errorf("hash differs for <b> vs <strong>: %q vs %q", hashB, hashStrong)
	}
}

func TestSourceHashHrefEdit(t *testing.T) {
	html1 := `<p><a href="https://example.com">text</a></p>`
	html2 := `<p><a href="https://other.com">text</a></p>`

	canon1 := CanonicalizeHTML(html1)
	canon2 := CanonicalizeHTML(html2)

	tok1, _ := TokenizeSlot(canon1, true)
	tok2, _ := TokenizeSlot(canon2, true)

	if tok1 != tok2 {
		t.Errorf("tokenized text differs for href edit:\n  %q\n  %q", tok1, tok2)
	}

	hash1 := SourceHash(canon1, true)
	hash2 := SourceHash(canon2, true)
	if hash1 != hash2 {
		t.Errorf("hash differs for href edit: %q vs %q", hash1, hash2)
	}
}

func TestSourceHashProseEdit(t *testing.T) {
	html1 := "<p>hello world</p>"
	html2 := "<p>hello there</p>"

	hash1 := SourceHash(html1, true)
	hash2 := SourceHash(html2, true)
	if hash1 == hash2 {
		t.Errorf("hash should differ after prose edit: same hash %q", hash1)
	}
}

func TestSourceHashPlainText(t *testing.T) {
	hash := SourceHash("hello", false)
	if hash == "" {
		t.Error("SourceHash returned empty string")
	}
	// Same plain text should produce same hash
	hash2 := SourceHash("hello", false)
	if hash != hash2 {
		t.Errorf("plain text SourceHash not deterministic: %q vs %q", hash, hash2)
	}
}

func TestTokenizeBlockLevel(t *testing.T) {
	input := "<ul><li>item</li></ul>"
	tokenized, side := TokenizeSlot(input, true)

	if strings.Contains(tokenized, "<") {
		t.Errorf("tokenized contains '<': %q", tokenized)
	}

	reconstructed, err := DetokenizeSlot(tokenized, side, true)
	if err != nil {
		t.Fatalf("DetokenizeSlot: %v", err)
	}
	if reconstructed != input {
		t.Errorf("round-trip:\n  got:  %q\n  want: %q", reconstructed, input)
	}
}

func TestTokenizeNestedElements(t *testing.T) {
	input := "<p>text <strong>bold <em>italic</em></strong> end</p>"
	tokenized, side := TokenizeSlot(input, true)

	if len(side) != 3 {
		t.Fatalf("side table has %d entries, want 3", len(side))
	}

	reconstructed, err := DetokenizeSlot(tokenized, side, true)
	if err != nil {
		t.Fatalf("DetokenizeSlot: %v", err)
	}
	if reconstructed != input {
		t.Errorf("round-trip:\n  got:  %q\n  want: %q", reconstructed, input)
	}
}

func TestTokenizeEmptyContent(t *testing.T) {
	input := ""
	tokenized, side := TokenizeSlot(input, true)
	if tokenized != "" {
		t.Errorf("tokenized empty = %q, want empty", tokenized)
	}
	if side == nil {
		t.Error("side table should be non-nil for markup")
	}
	reconstructed, err := DetokenizeSlot(tokenized, side, true)
	if err != nil {
		t.Fatalf("DetokenizeSlot: %v", err)
	}
	if reconstructed != input {
		t.Errorf("round-trip: %q vs %q", reconstructed, input)
	}
}

func TestTokenizeGuillemetInText(t *testing.T) {
	input := "<p>text with \u00ab quotes \u00bb</p>"
	tokenized, side := TokenizeSlot(input, true)

	if strings.Contains(tokenized, "<") {
		t.Errorf("tokenized contains '<': %q", tokenized)
	}

	reconstructed, err := DetokenizeSlot(tokenized, side, true)
	if err != nil {
		t.Fatalf("DetokenizeSlot: %v", err)
	}
	if reconstructed != input {
		t.Errorf("round-trip:\n  got:  %q\n  want: %q", reconstructed, input)
	}
}

func TestTokenizeMultipleBlocks(t *testing.T) {
	tests := []struct {
		name string
		html string
	}{
		{"rich text only", "<p>hello</p>"},
		{"s tag", "<p><s>strike</s></p>"},
		{"em tag", "<p><em>emph</em></p>"},
		{"ol tag", "<ol><li>one</li><li>two</li></ol>"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tokenized, side := TokenizeSlot(tc.html, true)
			reconstructed, err := DetokenizeSlot(tokenized, side, true)
			if err != nil {
				t.Fatalf("DetokenizeSlot: %v", err)
			}
			if reconstructed != tc.html {
				t.Errorf("round-trip:\n  got:  %q\n  want: %q", reconstructed, tc.html)
			}
		})
	}
}

func TestSourceHashNonDeterministicError(t *testing.T) {
	// Same content, same hash
	h1 := SourceHash("<p>hello</p>", true)
	h2 := SourceHash("<p>hello</p>", true)
	if h1 != h2 {
		t.Errorf("SourceHash not deterministic: %q vs %q", h1, h2)
	}
}

func TestTokenizeNoAngleBracketsSurvive(t *testing.T) {
	inputs := []string{
		"<p>hello <strong>world</strong></p>",
		"<ul><li>a</li><li>b</li></ul>",
		"<p><a href=\"https://x.com\">link</a></p>",
		"<p><s>strike</s> <em>emphasis</em> text</p>",
	}
	for _, input := range inputs {
		tokenized, side := TokenizeSlot(input, true)
		if strings.Contains(tokenized, "<") {
			t.Errorf("'<' survived in tokenized output for input %q: %q", input, tokenized)
		}
		reconstructed, err := DetokenizeSlot(tokenized, side, true)
		if err != nil {
			t.Errorf("DetokenizeSlot error for %q: %v", input, err)
		}
		if reconstructed != input {
			t.Errorf("round-trip for %q: got %q", input, reconstructed)
		}
	}
}
