package blocks

import "testing"

func TestCheckPublish(t *testing.T) {
	tests := []struct {
		name          string
		doc           *Document
		titleRequired bool
		want          PublishRefusal
	}{
		{
			name:          "valid document, title required",
			titleRequired: true,
			doc: &Document{
				Schema: 1,
				Title:  strPtr("A title"),
				Blocks: []Block{
					{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello world.</p>"}},
					{ID: "b", Type: BlockTypeImage, Image: &ImageFields{Src: "/x.png", Alt: "A photo"}},
				},
			},
			want: "",
		},
		{
			name:          "valid document, no title required",
			titleRequired: false,
			doc: &Document{
				Schema: 1,
				Blocks: []Block{
					{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello world.</p>"}},
				},
			},
			want: "",
		},
		{
			name:          "schema newer than supported wins over every other failure",
			titleRequired: true,
			doc: &Document{
				Schema: CurrentSchema + 1,
				// no title, no visible text, bad image alt: schema still wins.
				Blocks: []Block{
					{ID: "a", Type: BlockTypeImage, Image: &ImageFields{Src: "/x.png"}},
				},
			},
			want: PublishRefusalSchema,
		},
		{
			name:          "no_title: title absent",
			titleRequired: true,
			doc: &Document{
				Schema: 1,
				Blocks: []Block{
					{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello.</p>"}},
				},
			},
			want: PublishRefusalNoTitle,
		},
		{
			name:          "no_title: title empty string",
			titleRequired: true,
			doc: &Document{
				Schema: 1,
				Title:  strPtr(""),
				Blocks: []Block{
					{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello.</p>"}},
				},
			},
			want: PublishRefusalNoTitle,
		},
		{
			name:          "no_title: whitespace-only title",
			titleRequired: true,
			doc: &Document{
				Schema: 1,
				Title:  strPtr("   \t\n  "),
				Blocks: []Block{
					{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello.</p>"}},
				},
			},
			want: PublishRefusalNoTitle,
		},
		{
			name:          "no_title not checked when title is not required",
			titleRequired: false,
			doc: &Document{
				Schema: 1,
				Blocks: []Block{
					{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello.</p>"}},
				},
			},
			want: "",
		},
		{
			name:          "no_visible_text: no blocks",
			titleRequired: true,
			doc: &Document{
				Schema: 1,
				Title:  strPtr("A title"),
			},
			want: PublishRefusalNoVisibleText,
		},
		{
			name:          "no_visible_text: markup-only Rich Text",
			titleRequired: true,
			doc: &Document{
				Schema: 1,
				Title:  strPtr("A title"),
				Blocks: []Block{
					{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p></p><p>   </p>"}},
				},
			},
			want: PublishRefusalNoVisibleText,
		},
		{
			name:          "image_alt: empty alt, not decorative",
			titleRequired: true,
			doc: &Document{
				Schema: 1,
				Title:  strPtr("A title"),
				Blocks: []Block{
					{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello.</p>"}},
					{ID: "b", Type: BlockTypeImage, Image: &ImageFields{Src: "/x.png", Alt: ""}},
				},
			},
			want: PublishRefusalImageAlt,
		},
		{
			name:          "image_alt: decorative image with empty alt passes",
			titleRequired: true,
			doc: &Document{
				Schema: 1,
				Title:  strPtr("A title"),
				Blocks: []Block{
					{ID: "a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello.</p>"}},
					{ID: "b", Type: BlockTypeImage, Image: &ImageFields{Src: "/x.png", Alt: "", Decorative: true}},
				},
			},
			want: "",
		},
		{
			name:          "check order: no_title beats no_visible_text and image_alt",
			titleRequired: true,
			doc: &Document{
				Schema: 1,
				Blocks: []Block{
					{ID: "a", Type: BlockTypeImage, Image: &ImageFields{Src: "/x.png"}},
				},
			},
			want: PublishRefusalNoTitle,
		},
		{
			name:          "check order: no_visible_text beats image_alt",
			titleRequired: true,
			doc: &Document{
				Schema: 1,
				Title:  strPtr("A title"),
				Blocks: []Block{
					{ID: "a", Type: BlockTypeImage, Image: &ImageFields{Src: "/x.png"}},
				},
			},
			want: PublishRefusalNoVisibleText,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckPublish(tc.doc, tc.titleRequired)
			if got != tc.want {
				t.Errorf("CheckPublish(titleRequired=%v) = %q, want %q", tc.titleRequired, got, tc.want)
			}
		})
	}
}
