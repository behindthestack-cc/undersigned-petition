package blocks

import (
	"html"
	"html/template"
	"strings"
)

// RenderHTML walks every Block in doc and produces semantic HTML.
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
				buf.WriteString("<" + tag + ">" + html.EscapeString(b.Heading.Text) + "</" + tag + ">")
			}
		case BlockTypeQuote:
			if b.Quote != nil {
				buf.WriteString("<blockquote>")
				buf.WriteString(html.EscapeString(b.Quote.Text))
				if b.Quote.Attribution != "" {
					buf.WriteString("<cite>" + html.EscapeString(b.Quote.Attribution) + "</cite>")
				}
				buf.WriteString("</blockquote>")
			}
		case BlockTypeImage:
			if b.Image != nil {
				buf.WriteString("<figure><img src=\"" + html.EscapeString(b.Image.Src) + "\"")
				if b.Image.Decorative {
					buf.WriteString(" alt=\"\"")
				} else {
					buf.WriteString(" alt=\"" + html.EscapeString(b.Image.Alt) + "\"")
				}
				if b.Image.Title != "" {
					buf.WriteString(" title=\"" + html.EscapeString(b.Image.Title) + "\"")
				}
				buf.WriteString(">")
				if b.Image.Caption != "" {
					buf.WriteString("<figcaption>" + html.EscapeString(b.Image.Caption) + "</figcaption>")
				}
				buf.WriteString("</figure>")
			}
		}
	}
	return template.HTML(buf.String())
}
