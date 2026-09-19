package blocks

import (
	"html/template"
	"strings"
	"testing"
)

func TestRenderHTML_nilDocument(t *testing.T) {
	if got := RenderHTML(nil); got != template.HTML("") {
		t.Errorf("RenderHTML(nil) = %q, want empty", got)
	}
}

func TestRenderHTML_singleRichText(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "b1", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Hello world</p>"}},
		},
	}
	got := string(RenderHTML(doc))
	if !strings.Contains(got, "<p>Hello world</p>") {
		t.Errorf("expected rich text HTML, got: %s", got)
	}
}

func TestRenderHTML_heading(t *testing.T) {
	tests := []struct {
		name  string
		level int
		text  string
		want  string
	}{
		{"level 2", 2, "Section Title", "<h2>Section Title</h2>"},
		{"level 3", 3, "Sub Section", "<h3>Sub Section</h3>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc := &Document{
				Blocks: []Block{
					{ID: "b1", Type: BlockTypeHeading, Heading: &HeadingFields{Text: tc.text, Level: tc.level}},
				},
			}
			got := strings.TrimSpace(string(RenderHTML(doc)))
			if got != tc.want {
				t.Errorf("RenderHTML = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRenderHTML_quote(t *testing.T) {
	t.Run("with attribution", func(t *testing.T) {
		doc := &Document{
			Blocks: []Block{
				{ID: "b1", Type: BlockTypeQuote, Quote: &QuoteFields{Text: "The quote", Attribution: "Author"}},
			},
		}
		got := string(RenderHTML(doc))
		if !strings.Contains(got, "<blockquote>") {
			t.Errorf("expected blockquote, got: %s", got)
		}
		if !strings.Contains(got, "<cite>Author</cite>") {
			t.Errorf("expected cite with attribution, got: %s", got)
		}
		if !strings.Contains(got, "The quote") {
			t.Errorf("expected quote text, got: %s", got)
		}
	})

	t.Run("without attribution", func(t *testing.T) {
		doc := &Document{
			Blocks: []Block{
				{ID: "b1", Type: BlockTypeQuote, Quote: &QuoteFields{Text: "Just the quote", Attribution: ""}},
			},
		}
		got := string(RenderHTML(doc))
		if !strings.Contains(got, "<blockquote>") {
			t.Errorf("expected blockquote, got: %s", got)
		}
		if strings.Contains(got, "<cite>") {
			t.Errorf("unexpected cite tag without attribution, got: %s", got)
		}
	})
}

func TestRenderHTML_image(t *testing.T) {
	t.Run("decorative", func(t *testing.T) {
		doc := &Document{
			Blocks: []Block{
				{ID: "b1", Type: BlockTypeImage, Image: &ImageFields{Src: "/img.jpg", Alt: "", Decorative: true}},
			},
		}
		got := string(RenderHTML(doc))
		if !strings.Contains(got, "alt=\"\"") {
			t.Errorf("decorative image should have alt=\"\", got: %s", got)
		}
		if !strings.Contains(got, "<figure>") {
			t.Errorf("expected figure element, got: %s", got)
		}
	})

	t.Run("with alt and caption", func(t *testing.T) {
		doc := &Document{
			Blocks: []Block{
				{ID: "b1", Type: BlockTypeImage, Image: &ImageFields{Src: "/photo.png", Alt: "A sunset", Title: "Sunset", Caption: "Beautiful sunset", Decorative: false}},
			},
		}
		got := string(RenderHTML(doc))
		if !strings.Contains(got, "alt=\"A sunset\"") {
			t.Errorf("expected alt text, got: %s", got)
		}
		if !strings.Contains(got, "title=\"Sunset\"") {
			t.Errorf("expected title attribute, got: %s", got)
		}
		if !strings.Contains(got, "<figcaption>Beautiful sunset</figcaption>") {
			t.Errorf("expected figcaption, got: %s", got)
		}
	})

	t.Run("with alt no decoration no caption", func(t *testing.T) {
		doc := &Document{
			Blocks: []Block{
				{ID: "b1", Type: BlockTypeImage, Image: &ImageFields{Src: "/img.jpg", Alt: "description", Title: "", Caption: "", Decorative: false}},
			},
		}
		got := string(RenderHTML(doc))
		if !strings.Contains(got, "alt=\"description\"") {
			t.Errorf("expected alt text, got: %s", got)
		}
		if strings.Contains(got, "<figcaption>") {
			t.Errorf("unexpected figcaption, got: %s", got)
		}
	})
}

func TestRenderHTML_multiBlock(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "b1", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Intro</p>"}},
			{ID: "b2", Type: BlockTypeHeading, Heading: &HeadingFields{Text: "Section", Level: 2}},
			{ID: "b3", Type: BlockTypeQuote, Quote: &QuoteFields{Text: "A wise saying", Attribution: "Sage"}},
			{ID: "b4", Type: BlockTypeImage, Image: &ImageFields{Src: "/pic.jpg", Alt: "", Decorative: true}},
		},
	}
	got := string(RenderHTML(doc))
	if !strings.Contains(got, "<p>Intro</p>") {
		t.Errorf("missing rich text, got: %s", got)
	}
	if !strings.Contains(got, "<h2>Section</h2>") {
		t.Errorf("missing heading, got: %s", got)
	}
	if !strings.Contains(got, "<blockquote>") {
		t.Errorf("missing quote, got: %s", got)
	}
	if !strings.Contains(got, "<figure>") {
		t.Errorf("missing figure, got: %s", got)
	}
}

func TestRenderHTML_unknownBlock(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "b1", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>First</p>"}},
			{ID: "b2", Type: "unknown_type"},
			{ID: "b3", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>Last</p>"}},
		},
	}
	got := string(RenderHTML(doc))
	if !strings.Contains(got, "<p>First</p>") {
		t.Errorf("missing first block, got: %s", got)
	}
	if !strings.Contains(got, "<p>Last</p>") {
		t.Errorf("missing last block, got: %s", got)
	}
	if strings.Contains(got, "unknown_type") {
		t.Errorf("unknown block type rendered, got: %s", got)
	}
}

func TestRenderHTML_unknownBlockOnly(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "b1", Type: "unknown_type"},
		},
	}
	got := string(RenderHTML(doc))
	if got != "" {
		t.Errorf("expected empty for only unknown block, got: %s", got)
	}
}
