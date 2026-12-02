package blocks

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Summary returns doc's Visible Text in reading order: the visible slots
// yielded by Extract, with a single space between slots and at the p, li and
// br boundaries inside a markup slot. Whitespace runs collapse to one space
// and the result is trimmed. No truncation.
func Summary(doc *Document) string {
	if doc == nil {
		return ""
	}
	var parts []string
	for _, s := range Extract(doc) {
		if !s.Visible {
			continue
		}
		text := s.Text
		if s.Markup {
			text = markupSlotText(text)
		}
		parts = append(parts, text)
	}
	return strings.TrimSpace(collapseWhitespace(strings.Join(parts, " ")))
}

// HasVisibleText reports whether doc holds any Visible Text, using the same
// slot set as Summary.
func HasVisibleText(doc *Document) bool {
	return Summary(doc) != ""
}

// markupSlotText reduces a markup Text Slot's HTML to its text, with entities
// decoded and a space inserted at p, li and br boundaries.
func markupSlotText(htmlStr string) string {
	nodes, err := html.ParseFragment(strings.NewReader(htmlStr), &html.Node{
		Type: html.ElementNode, Data: "body", DataAtom: atom.Body,
	})
	if err != nil {
		return htmlStr
	}
	var buf strings.Builder
	for _, n := range nodes {
		writeMarkupText(n, &buf)
	}
	return buf.String()
}

func writeMarkupText(n *html.Node, buf *strings.Builder) {
	switch n.Type {
	case html.TextNode:
		buf.WriteString(n.Data)
	case html.ElementNode:
		boundary := n.DataAtom == atom.P || n.DataAtom == atom.Li
		if boundary || n.DataAtom == atom.Br {
			buf.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeMarkupText(c, buf)
		}
		if boundary {
			buf.WriteByte(' ')
		}
	default:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeMarkupText(c, buf)
		}
	}
}
