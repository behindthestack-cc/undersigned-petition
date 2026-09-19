package blocks

import (
	"html/template"
	"strings"
)

// RenderHTML walks every Block in doc and produces semantic HTML.
// Rich Text emits its stored HTML verbatim; Heading emits h2/h3 from its level;
// Quote emits blockquote with an optional cite; Image emits figure/img with
// alt (empty when decorative), optional title, and figcaption from its caption.
// Unknown Block Types emit nothing, so the site stays up through a schema rollback.
func RenderHTML(doc *Document) template.HTML {
	if doc == nil {
		return ""
	}
	var buf strings.Builder
	for _, b := range doc.Blocks {
		switch b.Type {
		case BlockTypeRichText:
			if b.RichText != nil {
				buf.WriteString(b.RichText.HTML)
			}
		case BlockTypeHeading:
			if b.Heading != nil {
				tag := "h2"
				if b.Heading.Level == 3 {
					tag = "h3"
				}
				buf.WriteString("<" + tag + ">" + tmplEscape(b.Heading.Text) + "</" + tag + ">")
			}
		case BlockTypeQuote:
			if b.Quote != nil {
				buf.WriteString("<blockquote>")
				buf.WriteString(tmplEscape(b.Quote.Text))
				if b.Quote.Attribution != "" {
					buf.WriteString("<cite>" + tmplEscape(b.Quote.Attribution) + "</cite>")
				}
				buf.WriteString("</blockquote>")
			}
		case BlockTypeImage:
			if b.Image != nil {
				buf.WriteString("<figure><img src=\"" + tmplEscape(b.Image.Src) + "\"")
				if b.Image.Decorative {
					buf.WriteString(" alt=\"\"")
				} else {
					buf.WriteString(" alt=\"" + tmplEscape(b.Image.Alt) + "\"")
				}
				if b.Image.Title != "" {
					buf.WriteString(" title=\"" + tmplEscape(b.Image.Title) + "\"")
				}
				buf.WriteString(">")
				if b.Image.Caption != "" {
					buf.WriteString("<figcaption>" + tmplEscape(b.Image.Caption) + "</figcaption>")
				}
				buf.WriteString("</figure>")
			}
		}
	}
	return template.HTML(buf.String())
}

func tmplEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}