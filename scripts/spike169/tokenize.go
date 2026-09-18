package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Spike #169 tokenizer. Throwaway: the real one lands in internal/blocks per
// ADR-0035, and the whole point of this spike is to decide which shape it has.
//
// Shape A (adopted, #147 §2): every element becomes a positional paired token,
// block-level and inline alike. Shape B (the alternative the §8 trigger would
// switch to): block-level elements become array entries, only inline elements
// become tokens.
//
// In both shapes tag names and attributes are held out of band in a side map,
// so the model never receives a '<' character.

type TokenInfo struct {
	N     int      `json:"n"`
	Tag   string   `json:"tag"`
	Attrs []string `json:"attrs,omitempty"`
	Void  bool     `json:"void,omitempty"`
}

var voidTags = map[string]bool{
	"br": true, "img": true, "hr": true, "input": true, "area": true,
	"base": true, "col": true, "embed": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

var blockTags = map[string]bool{
	"div": true, "p": true, "ul": true, "ol": true, "li": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"blockquote": true, "section": true, "article": true, "table": true,
	"tr": true, "td": true, "th": true, "pre": true, "figure": true,
	"figcaption": true, "header": true, "footer": true, "main": true,
	"nav": true, "aside": true, "dl": true, "dt": true, "dd": true,
}

func isVoid(tag string) bool  { return voidTags[tag] }
func isBlock(tag string) bool { return blockTags[tag] }

func openTok(n int) string  { return "{{" + strconv.Itoa(n) + "}}" }
func closeTok(n int) string { return "{{/" + strconv.Itoa(n) + "}}" }

func parseFragment(frag string) ([]*html.Node, error) {
	ctx := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	return html.ParseFragment(strings.NewReader(frag), ctx)
}

func childrenOf(n *html.Node) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, c)
	}
	return out
}

func attrsOf(n *html.Node) []string {
	var out []string
	for _, a := range n.Attr {
		out = append(out, a.Key+"="+a.Val)
	}
	return out
}

// TokenizeA renders the whole slot as one string with every element tokenized.
// Numbering is depth-first pre-order and restarts at 1 for each slot.
func TokenizeA(frag string) (string, []TokenInfo, error) {
	nodes, err := parseFragment(frag)
	if err != nil {
		return "", nil, err
	}
	var b strings.Builder
	var info []TokenInfo
	n := 0
	var walk func(ns []*html.Node)
	walk = func(ns []*html.Node) {
		for _, c := range ns {
			switch c.Type {
			case html.TextNode:
				b.WriteString(c.Data)
			case html.ElementNode:
				n++
				idx := n
				void := isVoid(c.Data)
				info = append(info, TokenInfo{N: idx, Tag: c.Data, Attrs: attrsOf(c), Void: void})
				b.WriteString(openTok(idx))
				if !void {
					walk(childrenOf(c))
					b.WriteString(closeTok(idx))
				}
			}
		}
	}
	walk(nodes)
	return b.String(), info, nil
}

// BlockEntry is one array element of shape B.
type BlockEntry struct {
	Text      string      `json:"text"`
	Tokens    []TokenInfo `json:"tokens,omitempty"`
	Translate bool        `json:"translate"`
}

// TokenizeB splits the slot into block-level entries, tokenizing only inline
// elements. Inline numbering restarts at 1 within each entry, since each entry
// is an independently checkable string.
//
// Entries with no letters or digits (a lone <br>, say) are marked Translate
// false and are never sent to the model. A production shape-B implementation
// would obviously do the same; excluding them gives the challenger shape its
// best shot, which is what makes a "no material difference" verdict trustworthy.
func TokenizeB(frag string) ([]BlockEntry, error) {
	nodes, err := parseFragment(frag)
	if err != nil {
		return nil, err
	}
	var entries []BlockEntry
	var cur strings.Builder
	var curTokens []TokenInfo
	n := 0

	flush := func() {
		s := cur.String()
		if strings.TrimSpace(s) != "" {
			entries = append(entries, BlockEntry{
				Text:      s,
				Tokens:    curTokens,
				Translate: hasLetters(stripTokens(s)),
			})
		}
		cur.Reset()
		curTokens = nil
		n = 0
	}

	var walk func(ns []*html.Node)
	walk = func(ns []*html.Node) {
		for _, c := range ns {
			switch c.Type {
			case html.TextNode:
				cur.WriteString(c.Data)
			case html.ElementNode:
				if isBlock(c.Data) {
					flush()
					walk(childrenOf(c))
					flush()
					continue
				}
				n++
				idx := n
				void := isVoid(c.Data)
				curTokens = append(curTokens, TokenInfo{N: idx, Tag: c.Data, Attrs: attrsOf(c), Void: void})
				cur.WriteString(openTok(idx))
				if !void {
					walk(childrenOf(c))
					cur.WriteString(closeTok(idx))
				}
			}
		}
	}
	walk(nodes)
	flush()
	return entries, nil
}

var tokenRe = regexp.MustCompile(`\{\{(/?)(\d+)\}\}`)

type parsedTok struct {
	N       int
	Closing bool
}

func parseToks(s string) []parsedTok {
	var out []parsedTok
	for _, m := range tokenRe.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.Atoi(m[2])
		out = append(out, parsedTok{N: n, Closing: m[1] == "/"})
	}
	return out
}

func stripTokens(s string) string { return tokenRe.ReplaceAllString(s, "") }

func hasLetters(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// assertNoAngleBracket is the ADR-0035 guarantee, checked on every payload
// immediately before it is sent.
func assertNoAngleBracket(payload string) error {
	if strings.ContainsAny(payload, "<>") {
		return fmt.Errorf("payload contains an angle bracket, which must never reach the provider: %q", payload)
	}
	return nil
}

// DetokenizeA reassembles shape A back into HTML. Used only by -selftest to
// prove the tokenization is lossless before any money is spent.
func DetokenizeA(s string, info []TokenInfo) string {
	byN := map[int]TokenInfo{}
	for _, t := range info {
		byN[t.N] = t
	}
	var b strings.Builder
	last := 0
	for _, m := range tokenRe.FindAllStringSubmatchIndex(s, -1) {
		b.WriteString(html.EscapeString(s[last:m[0]]))
		closing := s[m[2]:m[3]] == "/"
		n, _ := strconv.Atoi(s[m[4]:m[5]])
		t := byN[n]
		switch {
		case closing:
			b.WriteString("</" + t.Tag + ">")
		case t.Void:
			b.WriteString("<" + t.Tag + attrString(t) + ">")
		default:
			b.WriteString("<" + t.Tag + attrString(t) + ">")
		}
		last = m[1]
	}
	b.WriteString(html.EscapeString(s[last:]))
	return b.String()
}

func attrString(t TokenInfo) string {
	var b strings.Builder
	for _, a := range t.Attrs {
		k, v, found := strings.Cut(a, "=")
		if !found {
			continue
		}
		b.WriteString(" " + k + `="` + html.EscapeString(v) + `"`)
	}
	return b.String()
}
