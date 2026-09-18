package blocks

import (
	"testing"
)

func TestCanonicalize_BasicRewrite(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"bold to strong", "<b>bold</b>", "<p><strong>bold</strong></p>"},
		{"italic to em", "<i>italic</i>", "<p><em>italic</em></p>"},
		{"strike to s", "<strike>struck</strike>", "<p><s>struck</s></p>"},
		{"del to s", "<del>deleted</del>", "<p><s>deleted</s></p>"},
		{"div unwrapped then p", "<div>text</div>", "<p>text</p>"},
		{"span unwrapped", "<span>text</span>", "<p>text</p>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_AllowlistKept(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"strong kept", "<strong>keep</strong>", "<p><strong>keep</strong></p>"},
		{"em kept", "<em>keep</em>", "<p><em>keep</em></p>"},
		{"s kept", "<s>keep</s>", "<p><s>keep</s></p>"},
		{"br kept", "line1<br>line2", "<p>line1<br>line2</p>"},
		{"p kept", "<p>para</p>", "<p>para</p>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_NonAllowlistUnwrapped(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"unknown element unwrapped", "<unknown>text</unknown>", "<p>text</p>"},
		{"section unwrapped", "<section>text</section>", "<p>text</p>"},
		{"article unwrapped", "<article>text</article>", "<p>text</p>"},
		{"nested unwrapped", "<div><span>text</span></div>", "<p>text</p>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_RemovalElements(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"script removed", "<script>alert(1)</script><p>ok</p>", "<p>ok</p>"},
		{"style removed", "<style>body{}</style><p>ok</p>", "<p>ok</p>"},
		{"iframe removed", "<iframe src=\"https://evil.com\"></iframe><p>ok</p>", "<p>ok</p>"},
		{"object removed", "<object data=\"evil\"></object><p>ok</p>", "<p>ok</p>"},
		{"embed removed", "<embed src=\"evil\"><p>ok</p>", "<p>ok</p>"},
		{"applet removed", "<applet>evil</applet><p>ok</p>", "<p>ok</p>"},
		{"template removed", "<template>evil</template><p>ok</p>", "<p>ok</p>"},
		{"comment removed", "<!-- comment --><p>ok</p>", "<p>ok</p>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_NestedScript(t *testing.T) {
	input := "<div><script>alert(1)</script></div>"
	got := CanonicalizeHTML(input)
	if got != "" {
		t.Errorf("CanonicalizeHTML nested script: got %q, want empty", got)
	}
}

func TestCanonicalize_HrefValidation(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"http allowed", `<a href="http://example.com">link</a>`, `<p><a href="http://example.com">link</a></p>`},
		{"https allowed", `<a href="https://example.com">link</a>`, `<p><a href="https://example.com">link</a></p>`},
		{"mailto allowed", `<a href="mailto:test@example.com">link</a>`, `<p><a href="mailto:test@example.com">link</a></p>`},
		{"relative allowed", `<a href="/page">link</a>`, `<p><a href="/page">link</a></p>`},
		{"relative query allowed", `<a href="?page=1">link</a>`, `<p><a href="?page=1">link</a></p>`},
		{"relative fragment allowed", `<a href="#section">link</a>`, `<p><a href="#section">link</a></p>`},
		{"javascript rejected", `<a href="javascript:alert(1)">link</a>`, `<p>link</p>`},
		{"javascript tab encoded", "<a href=\"java\tscript:alert(1)\">link</a>", "<p>link</p>"},
		{"javascript entity encoded", `<a href="javascript:alert(1)">link</a>`, `<p>link</p>`},
		{"tel rejected", `<a href="tel:+1234">call</a>`, `<p>call</p>`},
		{"protocol-relative rejected", `<a href="//evil.com">link</a>`, `<p>link</p>`},
		{"no href attribute unwrapped", `<a>text</a>`, `<p>text</p>`},
		{"JavaScript mixed case", `<a href="JAVASCRIPT:alert(1)">link</a>`, `<p>link</p>`},
		{"javascript newline", "<a href=\"jav\nascript:alert(1)\">link</a>", "<p>link</p>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_EventHandlersRemoved(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"onclick removed", `<p onclick="alert(1)">text</p>`, "<p>text</p>"},
		{"onmouseover removed", `<p onmouseover="alert(1)">text</p>`, "<p>text</p>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_Whitespace(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"nbsp to space", "hello\u00a0world", "<p>hello world</p>"},
		{"whitespace collapsed", "hello   world", "<p>hello world</p>"},
		{"newlines collapsed", "hello\n\n\nworld", "<p>hello world</p>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_EmptyInlinePruned(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"empty strong removed", "<strong></strong>", "<p></p>"},
		{"empty em removed", "<em></em>", "<p></p>"},
		{"empty a removed", `<a href="http://x"></a>`, ""},
		{"empty span removed (unwrapped)", "<span></span>", ""},
		{"empty paragraph kept", "<p></p>", "<p></p>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_Lists(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"unordered list", "<ul><li>a</li><li>b</li></ul>", "<ul><li>a</li><li>b</li></ul>"},
		{"ordered list", "<ol><li>1</li><li>2</li></ol>", "<ol><li>1</li><li>2</li></ol>"},
		{"nested lists", "<ul><li>a<ul><li>nested</li></ul></li></ul>", "<ul><li>a<ul><li>nested</li></ul></li></ul>"},
		{"p inside li unwrapped", "<ul><li><p>text</p></li></ul>", "<ul><li>text</li></ul>"},
		{"li outside list unwrapped", "<li>orphan</li>", "<p>orphan</p>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_RootInlineWrapping(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"plain text wrapped in p", "hello", "<p>hello</p>"},
		{"inline only wrapped", "<strong>bold</strong>", "<p><strong>bold</strong></p>"},
		{"text before block separated", "text<p>block</p>", "<p>text</p><p>block</p>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_MultipleBlocks(t *testing.T) {
	input := "<p>first</p><p>second</p>"
	want := "<p>first</p><p>second</p>"
	got := CanonicalizeHTML(input)
	if got != want {
		t.Errorf("CanonicalizeHTML(%q) = %q, want %q", input, got, want)
	}
}

func TestCanonicalize_WordPaste(t *testing.T) {
	input := `<p class="MsoNormal" style="margin:0in">Hello <b>World</b></p>`
	want := `<p>Hello <strong>World</strong></p>`
	got := CanonicalizeHTML(input)
	if got != want {
		t.Errorf("CanonicalizeHTML word paste:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestCanonicalize_NestedDivSoup(t *testing.T) {
	input := `<div><div><p>text</p></div></div>`
	want := `<p>text</p>`
	got := CanonicalizeHTML(input)
	if got != want {
		t.Errorf("CanonicalizeHTML nested div:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestCanonicalize_HtmlEntities(t *testing.T) {
	input := `<p>AT&amp;T</p>`
	want := `<p>AT&amp;T</p>`
	got := CanonicalizeHTML(input)
	if got != want {
		t.Errorf("CanonicalizeHTML entities:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestCanonicalize_RelAndTargetStripped(t *testing.T) {
	input := `<a href="http://x" rel="noreferrer" target="_blank">link</a>`
	want := `<p><a href="http://x">link</a></p>`
	got := CanonicalizeHTML(input)
	if got != want {
		t.Errorf("CanonicalizeHTML rel+target:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestCanonicalize_Fixpoint(t *testing.T) {
	inputs := []string{
		"<p>hello</p>",
		"<p><strong>bold</strong> and <em>italic</em></p>",
		"<ul><li>a</li><li>b</li></ul>",
		`<p><a href="https://example.com">link</a></p>`,
		"<p>hello<br>world</p>",
	}
	for _, input := range inputs {
		t.Run(input, func(t *testing.T) {
			first := CanonicalizeHTML(input)
			second := CanonicalizeHTML(first)
			if first != second {
				t.Errorf("canonicalization not fixpoint:\nfirst:  %q\nsecond: %q", first, second)
			}
		})
	}
}

func TestCanonicalize_DecomposedUnicode(t *testing.T) {
	input := "caf\u00e9"
	want := "<p>caf\u00e9</p>"
	got := CanonicalizeHTML(input)
	if got != want {
		t.Errorf("CanonicalizeHTML unicode:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestCanonicalize_Empty(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"empty string", "", ""},
		{"only whitespace", "   ", ""},
		{"only nbsp", "\u00a0", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeHTML(tc.input)
			if got != tc.want {
				t.Errorf("CanonicalizeHTML(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestCanonicalize_MixBlockAndInline(t *testing.T) {
	input := "leading text<p>block text</p>trailing text"
	want := "<p>leading text</p><p>block text</p><p>trailing text</p>"
	got := CanonicalizeHTML(input)
	if got != want {
		t.Errorf("CanonicalizeHTML mix:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestCanonicalize_ATagWithOnlyNestedInline(t *testing.T) {
	input := `<a href="http://x"><strong>bold link</strong></a>`
	want := `<p><a href="http://x"><strong>bold link</strong></a></p>`
	got := CanonicalizeHTML(input)
	if got != want {
		t.Errorf("CanonicalizeHTML a nested inline:\ngot:  %q\nwant: %q", got, want)
	}
}
