package blocks

import "testing"

func TestSummary(t *testing.T) {
	tests := []struct {
		name string
		doc  *Document
		want string
	}{
		{
			name: "nil document",
			doc:  nil,
			want: "",
		},
		{
			name: "empty document",
			doc:  &Document{Schema: 1},
			want: "",
		},
		{
			name: "rich text single paragraph",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello world.</p>"}},
			}},
			want: "Hello world.",
		},
		{
			name: "rich text multi paragraph",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{
					HTML: "<p>The council meets on Friday.</p><p>Bring a friend.</p>",
				}},
			}},
			want: "The council meets on Friday. Bring a friend.",
		},
		{
			name: "rich text list",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{
					HTML: "<p>Shopping:</p><ul><li>Water</li><li>Trees</li></ul>",
				}},
			}},
			want: "Shopping: Water Trees",
		},
		{
			name: "rich text line break",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{
					HTML: "<p>Bring a friend<br>and a sign.</p>",
				}},
			}},
			want: "Bring a friend and a sign.",
		},
		{
			name: "entity decoding",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Save &amp; share</p>"}},
			}},
			want: "Save & share",
		},
		{
			name: "heading",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeHeading, Heading: &HeadingFields{Text: "Why we act", Level: 2}},
			}},
			want: "Why we act",
		},
		{
			name: "quote with attribution",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeQuote, Quote: &QuoteFields{Text: "Every tree counts", Attribution: "A neighbour"}},
			}},
			want: "Every tree counts A neighbour",
		},
		{
			name: "quote with no attribution",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeQuote, Quote: &QuoteFields{Text: "Every tree counts"}},
			}},
			want: "Every tree counts",
		},
		{
			name: "image caption counts, alt/title/src excluded",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeImage, Image: &ImageFields{
					Src: "/uploads/ab/photo.jpg", Alt: "Volunteers planting", Title: "Planting day", Caption: "Planting day in March",
				}},
			}},
			want: "Planting day in March",
		},
		{
			name: "caption-only image",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeImage, Image: &ImageFields{Caption: "Planting day in March"}},
			}},
			want: "Planting day in March",
		},
		{
			name: "image with no caption is invisible",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeImage, Image: &ImageFields{Src: "/img.jpg", Alt: "alt", Title: "title"}},
			}},
			want: "",
		},
		{
			name: "title excluded",
			doc: &Document{Schema: 1, Title: strPtr("The Article Title"), Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Body text.</p>"}},
			}},
			want: "Body text.",
		},
		{
			name: "whitespace-only rich text",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "   \n\t  "}},
			}},
			want: "",
		},
		{
			name: "markup-only rich text",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p> </p>"}},
			}},
			want: "",
		},
		{
			name: "multi-block golden, never glued",
			doc: &Document{Schema: 1, Title: strPtr("Oracle Article"), Blocks: []Block{
				{ID: "heading", Type: BlockTypeHeading, Heading: &HeadingFields{Text: "Why we act", Level: 2}},
				{ID: "richtext", Type: BlockTypeRichText, RichText: &RichTextFields{
					HTML: "<p>The council meets on Friday.</p><p>Bring a friend<br>and a sign.</p><ul><li>Water</li><li>Trees</li></ul>",
				}},
				{ID: "quote", Type: BlockTypeQuote, Quote: &QuoteFields{Text: "Every tree counts", Attribution: "A neighbour"}},
				{ID: "image", Type: BlockTypeImage, Image: &ImageFields{
					Src: "/uploads/ab/oracle.jpg", Alt: "Volunteers planting", Title: "Planting day", Caption: "Planting day in March",
				}},
			}},
			want: "Why we act The council meets on Friday. Bring a friend and a sign. Water Trees Every tree counts A neighbour Planting day in March",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Summary(tc.doc)
			if got != tc.want {
				t.Errorf("Summary() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHasVisibleText(t *testing.T) {
	tests := []struct {
		name string
		doc  *Document
		want bool
	}{
		{name: "nil document", doc: nil, want: false},
		{name: "empty document", doc: &Document{Schema: 1}, want: false},
		{
			name: "whitespace-only document",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "   "}},
			}},
			want: false,
		},
		{
			name: "markup-only document",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p></p><p> </p>"}},
			}},
			want: false,
		},
		{
			name: "title only, no body text",
			doc: &Document{Schema: 1, Title: strPtr("A Title"), Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p> </p>"}},
			}},
			want: false,
		},
		{
			name: "caption-only image",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeImage, Image: &ImageFields{Caption: "Planting day in March"}},
			}},
			want: true,
		},
		{
			name: "image with alt/title but no caption",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeImage, Image: &ImageFields{Alt: "alt", Title: "title"}},
			}},
			want: false,
		},
		{
			name: "rich text with content",
			doc: &Document{Schema: 1, Blocks: []Block{
				{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello.</p>"}},
			}},
			want: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := HasVisibleText(tc.doc)
			if got != tc.want {
				t.Errorf("HasVisibleText() = %v, want %v", got, tc.want)
			}
		})
	}
}
