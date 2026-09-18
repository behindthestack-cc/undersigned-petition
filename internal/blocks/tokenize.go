package blocks

import (
	"crypto/sha256"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var voidAtoms = map[atom.Atom]bool{
	atom.Area:   true,
	atom.Base:   true,
	atom.Br:     true,
	atom.Col:    true,
	atom.Embed:  true,
	atom.Hr:     true,
	atom.Img:    true,
	atom.Input:  true,
	atom.Link:   true,
	atom.Meta:   true,
	atom.Param:  true,
	atom.Source: true,
	atom.Track:  true,
	atom.Wbr:    true,
}

const tokOpen = '\u00ab'
const tokClose = '\u00bb'

type TokenEntry struct {
	Tag  string `json:"tag"`
	Href string `json:"href,omitempty"`
}

type SideTable map[int]TokenEntry

func TokenizeSlot(text string, markup bool) (string, SideTable) {
	if !markup {
		return text, nil
	}
	return tokenizeHTML(text)
}

func DetokenizeSlot(tokenized string, side SideTable, markup bool) (string, error) {
	if !markup {
		return tokenized, nil
	}
	return detokenizeHTML(tokenized, side)
}

func SourceHash(text string, markup bool) string {
	tokenized, _ := TokenizeSlot(text, markup)
	h := sha256.Sum256([]byte(tokenized))
	return fmt.Sprintf("%x", h)
}

func tokenizeHTML(input string) (string, SideTable) {
	nodes, err := html.ParseFragment(strings.NewReader(input), &html.Node{
		Type: html.ElementNode, Data: "body", DataAtom: atom.Body,
	})
	if err != nil {
		return input, nil
	}
	t := &tokenizer{side: make(SideTable)}
	var buf strings.Builder
	for _, n := range nodes {
		t.tokenizeNode(n, &buf)
	}
	return buf.String(), t.side
}

type tokenizer struct {
	num  int
	side SideTable
}

func (t *tokenizer) nextNum() int {
	t.num++
	return t.num
}

func (t *tokenizer) tokenizeNode(n *html.Node, w *strings.Builder) {
	switch n.Type {
	case html.TextNode:
		w.WriteString(escapeGuillemets(n.Data))
	case html.CommentNode:
	case html.ElementNode:
		t.tokenizeElement(n, w)
	default:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			t.tokenizeNode(c, w)
		}
	}
}

func (t *tokenizer) tokenizeElement(n *html.Node, w *strings.Builder) {
	num := t.nextNum()
	entry := TokenEntry{Tag: n.Data}
	if n.DataAtom == atom.A {
		for _, attr := range n.Attr {
			if attr.Key == "href" {
				entry.Href = attr.Val
				break
			}
		}
	}
	t.side[num] = entry

	w.WriteRune(tokOpen)
	w.WriteString(strconv.Itoa(num))
	w.WriteRune(tokClose)

	if voidAtoms[n.DataAtom] {
		return
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		t.tokenizeNode(c, w)
	}

	w.WriteRune(tokClose)
	w.WriteString(strconv.Itoa(num))
	w.WriteRune(tokClose)
}

func escapeGuillemets(s string) string {
	if !strings.ContainsRune(s, tokOpen) && !strings.ContainsRune(s, tokClose) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if r == tokOpen || r == tokClose {
			b.WriteRune(r)
			b.WriteRune(r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func detokenizeHTML(tokenized string, side SideTable) (string, error) {
	var out strings.Builder
	r := strings.NewReader(tokenized)
	stack := make([]int, 0)

	for {
		ch, _, err := r.ReadRune()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("read error: %w", err)
		}

		if ch == tokOpen {
			next, _, err := r.ReadRune()
			if err == io.EOF {
				return "", fmt.Errorf("unexpected EOF after opening token marker")
			}
			if next == tokOpen {
				out.WriteRune(tokOpen)
				continue
			}
			// This is a token: read number until tokClose
			r.UnreadRune()
			numStr, err := readUntil(r, tokClose)
			if err != nil {
				return "", fmt.Errorf("reading token number: %w", err)
			}
			num, err := strconv.Atoi(numStr)
			if err != nil {
				return "", fmt.Errorf("invalid token number %q", numStr)
			}
			entry, ok := side[num]
			if !ok {
				return "", fmt.Errorf("unknown token number %d", num)
			}
			writeOpenTag(&out, entry)
			if !voidAtoms[atom.Lookup([]byte(entry.Tag))] {
				stack = append(stack, num)
			}
		} else if ch == tokClose {
			next, _, err := r.ReadRune()
			if err == io.EOF {
				return "", fmt.Errorf("unexpected EOF after closing token marker")
			}
			if next == tokClose {
				out.WriteRune(tokClose)
				continue
			}
			r.UnreadRune()
			numStr, err := readUntil(r, tokClose)
			if err != nil {
				return "", fmt.Errorf("reading close token number: %w", err)
			}
			num, err := strconv.Atoi(numStr)
			if err != nil {
				return "", fmt.Errorf("invalid close token number %q", numStr)
			}
			if len(stack) == 0 || stack[len(stack)-1] != num {
				return "", fmt.Errorf("unbalanced close token %d", num)
			}
			entry, ok := side[num]
			if !ok {
				return "", fmt.Errorf("unknown close token number %d", num)
			}
			stack = stack[:len(stack)-1]
			writeCloseTag(&out, entry)
		} else {
			out.WriteString(html.EscapeString(string(ch)))
		}
	}

	if len(stack) > 0 {
		return "", fmt.Errorf("unclosed token(s): %v", stack)
	}

	return out.String(), nil
}

func readUntil(r *strings.Reader, stop rune) (string, error) {
	var b strings.Builder
	for {
		ch, _, err := r.ReadRune()
		if err == io.EOF {
			return "", fmt.Errorf("expected %c but hit EOF", stop)
		}
		if ch == stop {
			return b.String(), nil
		}
		b.WriteRune(ch)
	}
}

func writeOpenTag(w *strings.Builder, entry TokenEntry) {
	w.WriteByte('<')
	w.WriteString(entry.Tag)
	if entry.Href != "" {
		w.WriteString(` href="`)
		w.WriteString(html.EscapeString(entry.Href))
		w.WriteByte('"')
	}
	w.WriteByte('>')
}

func writeCloseTag(w *strings.Builder, entry TokenEntry) {
	w.WriteString("</")
	w.WriteString(entry.Tag)
	w.WriteByte('>')
}
