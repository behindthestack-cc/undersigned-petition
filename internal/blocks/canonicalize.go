package blocks

import (
	"io"
	"net/url"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/unicode/norm"
)

type cNode struct {
	element  atom.Atom
	text     string
	href     string
	children []*cNode
}

func CanonicalizeHTML(input string) string {
	nodes, err := html.ParseFragment(strings.NewReader(input), &html.Node{
		Type: html.ElementNode, Data: "body", DataAtom: atom.Body,
	})
	if err != nil {
		return input
	}
	var out []*cNode
	for _, n := range nodes {
		out = append(out, processNode(n)...)
	}
	out = wrapInlineRuns(out)
	out = pruneEmptyInline(out)
	var buf strings.Builder
	for _, n := range out {
		n.serialize(&buf)
	}
	return buf.String()
}

func processNode(n *html.Node) []*cNode {
	switch n.Type {
	case html.TextNode:
		text := processText(n.Data)
		if text == "" {
			return nil
		}
		return []*cNode{{text: text}}

	case html.CommentNode:
		return nil

	case html.ElementNode:
		return processElement(n)

	default:
		return processChildren(n)
	}
}

func processText(s string) string {
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = norm.NFC.String(s)
	s = collapseWhitespace(s)
	if s == "" || s == " " {
		return ""
	}
	return s
}

func collapseWhitespace(s string) string {
	inSpace := false
	var b strings.Builder
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteRune(' ')
				inSpace = true
			}
		} else {
			b.WriteRune(r)
			inSpace = false
		}
	}
	return b.String()
}

var allowlistAtoms = map[atom.Atom]bool{
	atom.P:      true,
	atom.Strong: true,
	atom.Em:     true,
	atom.S:      true,
	atom.Br:     true,
	atom.A:      true,
	atom.Ul:     true,
	atom.Ol:     true,
	atom.Li:     true,
}

var removalAtoms = map[atom.Atom]bool{
	atom.Script:   true,
	atom.Style:    true,
	atom.Iframe:   true,
	atom.Object:   true,
	atom.Embed:    true,
	atom.Applet:   true,
	atom.Template: true,
}

var rewriteAtoms = map[atom.Atom]atom.Atom{
	atom.B:      atom.Strong,
	atom.I:      atom.Em,
	atom.Strike: atom.S,
	atom.Del:    atom.S,
}

func processElement(n *html.Node) []*cNode {
	a := n.DataAtom

	if removalAtoms[a] {
		return nil
	}

	if newAtom, ok := rewriteAtoms[a]; ok {
		a = newAtom
	}

	if a == atom.Span || a == atom.Div {
		return processChildren(n)
	}

	if a == atom.P && isInsideListItem(n) {
		return processChildren(n)
	}

	if a == atom.Li && !isInsideList(n) {
		return processChildren(n)
	}

	if allowlistAtoms[a] {
		cn := &cNode{element: a}

		if a == atom.A {
			cn.href = extractValidHref(n)
			if cn.href == "" {
				return processChildren(n)
			}
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			cn.children = append(cn.children, processNode(c)...)
		}

		cn.children = pruneEmptyInline(cn.children)

		if a == atom.A && len(cn.children) == 0 {
			return nil
		}

		return []*cNode{cn}
	}

	return processChildren(n)
}

func processChildren(n *html.Node) []*cNode {
	var out []*cNode
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, processNode(c)...)
	}
	return out
}

func isInsideListItem(n *html.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Li {
			return true
		}
	}
	return false
}

func isInsideList(n *html.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Ul || p.DataAtom == atom.Ol {
			return true
		}
	}
	return false
}

func extractValidHref(n *html.Node) string {
	for _, attr := range n.Attr {
		if attr.Key == "href" {
			return validateHref(attr.Val)
		}
	}
	return ""
}

func validateHref(raw string) string {
	raw = html.UnescapeString(raw)

	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}

	scheme := strings.ToLower(u.Scheme)

	if scheme == "" {
		if strings.HasPrefix(raw, "//") {
			return ""
		}
		return raw
	}

	if scheme == "http" || scheme == "https" || scheme == "mailto" {
		return raw
	}

	return ""
}

func isBlockAtom(a atom.Atom) bool {
	return a == atom.P || a == atom.Ul || a == atom.Ol || a == atom.Li
}

func isInlineAtom(a atom.Atom) bool {
	return a == atom.Strong || a == atom.Em || a == atom.S || a == atom.A || a == atom.Br
}

func wrapInlineRuns(nodes []*cNode) []*cNode {
	var out []*cNode
	var run []*cNode

	flushRun := func() {
		if len(run) == 0 {
			return
		}
		if len(run) == 1 && run[0].element == atom.P && len(run[0].children) == 0 {
			out = append(out, run[0])
			run = nil
			return
		}
		out = append(out, &cNode{element: atom.P, children: run})
		run = nil
	}

	for _, cn := range nodes {
		if cn.element == 0 {
			run = append(run, cn)
		} else if isBlockAtom(cn.element) {
			flushRun()
			out = append(out, cn)
		} else {
			run = append(run, cn)
		}
	}
	flushRun()
	return out
}

func pruneEmptyInline(nodes []*cNode) []*cNode {
	for i := range nodes {
		nodes[i].children = pruneEmptyInline(nodes[i].children)

		if nodes[i].element == 0 {
			continue
		}

		if isBlockAtom(nodes[i].element) {
			continue
		}

		if nodes[i].element == atom.Br {
			continue
		}

		if len(nodes[i].children) == 0 {
			nodes[i] = nil
		}
	}

	j := 0
	for _, n := range nodes {
		if n != nil {
			nodes[j] = n
			j++
		}
	}
	return nodes[:j]
}

func serializeContainer(w io.Writer, tag string, children []*cNode) {
	io.WriteString(w, "<"+tag+">")
	for _, c := range children {
		c.serialize(w)
	}
	io.WriteString(w, "</"+tag+">")
}

func (cn *cNode) serialize(w io.Writer) {
	if cn.element == 0 {
		io.WriteString(w, html.EscapeString(cn.text))
		return
	}

	switch cn.element {
	case atom.Br:
		io.WriteString(w, "<br>")
	case atom.A:
		io.WriteString(w, `<a href="`)
		io.WriteString(w, html.EscapeString(cn.href))
		io.WriteString(w, `">`)
		for _, c := range cn.children {
			c.serialize(w)
		}
		io.WriteString(w, "</a>")
	case atom.P:
		serializeContainer(w, "p", cn.children)
	case atom.Strong:
		serializeContainer(w, "strong", cn.children)
	case atom.Em:
		serializeContainer(w, "em", cn.children)
	case atom.S:
		serializeContainer(w, "s", cn.children)
	case atom.Ul:
		serializeContainer(w, "ul", cn.children)
	case atom.Ol:
		serializeContainer(w, "ol", cn.children)
	case atom.Li:
		serializeContainer(w, "li", cn.children)
	default:
		for _, c := range cn.children {
			c.serialize(w)
		}
	}
}
