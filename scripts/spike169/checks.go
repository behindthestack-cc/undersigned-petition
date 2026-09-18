package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// The three checks of ADR-0035, counted and reported separately. #167's whole
// finding is that they fail at very different rates, so they are never blended
// into a single score.

// ── 1. Token check: set identity, pair balance, nesting ───────────────────

type TokenResult struct {
	OK      bool     `json:"ok"`
	Reasons []string `json:"reasons,omitempty"`
}

// CheckTokens compares the output's tokens against the source's and validates
// balance and nesting with a stack.
func CheckTokens(source, output string) TokenResult {
	src := parseToks(source)
	out := parseToks(output)

	var reasons []string

	// Set identity, as a multiset: duplication is a fault too.
	if d := multisetDiff(src, out); d != "" {
		reasons = append(reasons, "set-identity: "+d)
	}

	// Which numbers are void (open with no close) according to the SOURCE.
	voids := map[int]bool{}
	opens, closes := map[int]int{}, map[int]int{}
	for _, t := range src {
		if t.Closing {
			closes[t.N]++
		} else {
			opens[t.N]++
		}
	}
	for n, c := range opens {
		if c > 0 && closes[n] == 0 {
			voids[n] = true
		}
	}

	// Balance and nesting on the output.
	var stack []int
	for _, t := range out {
		if !t.Closing {
			if voids[t.N] {
				continue // void tokens are standalone
			}
			stack = append(stack, t.N)
			continue
		}
		if len(stack) == 0 {
			reasons = append(reasons, fmt.Sprintf("nesting: {{/%d}} closes nothing", t.N))
			continue
		}
		top := stack[len(stack)-1]
		if top != t.N {
			reasons = append(reasons, fmt.Sprintf("nesting: {{/%d}} closes while {{%d}} is open", t.N, top))
		}
		stack = stack[:len(stack)-1]
	}
	if len(stack) > 0 {
		reasons = append(reasons, fmt.Sprintf("balance: %d token(s) left unclosed", len(stack)))
	}

	return TokenResult{OK: len(reasons) == 0, Reasons: reasons}
}

func multisetDiff(a, b []parsedTok) string {
	key := func(t parsedTok) string {
		if t.Closing {
			return fmt.Sprintf("{{/%d}}", t.N)
		}
		return fmt.Sprintf("{{%d}}", t.N)
	}
	ca, cb := map[string]int{}, map[string]int{}
	for _, t := range a {
		ca[key(t)]++
	}
	for _, t := range b {
		cb[key(t)]++
	}
	var missing, extra []string
	for k, n := range ca {
		if cb[k] < n {
			missing = append(missing, fmt.Sprintf("%s x%d", k, n-cb[k]))
		}
	}
	for k, n := range cb {
		if ca[k] < n {
			extra = append(extra, fmt.Sprintf("%s x%d", k, n-ca[k]))
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	var parts []string
	if len(missing) > 0 {
		parts = append(parts, "missing "+strings.Join(missing, ","))
	}
	if len(extra) > 0 {
		parts = append(parts, "extra "+strings.Join(extra, ","))
	}
	return strings.Join(parts, "; ")
}

// CheckTokensMulti validates shape B, where numbering restarts inside every
// array entry. Checking the entries joined together is invalid: the same
// {{1}} legitimately appears in several entries with different meanings, and a
// global stack walk reports phantom imbalances. Each entry is checked against
// its own source entry, and array length is checked separately.
func CheckTokensMulti(srcEntries, outEntries []string) TokenResult {
	var reasons []string
	if len(srcEntries) != len(outEntries) {
		reasons = append(reasons, fmt.Sprintf("array-length: sent %d entries, got %d", len(srcEntries), len(outEntries)))
	}
	n := len(srcEntries)
	if len(outEntries) < n {
		n = len(outEntries)
	}
	for i := 0; i < n; i++ {
		r := CheckTokens(srcEntries[i], outEntries[i])
		for _, reason := range r.Reasons {
			reasons = append(reasons, fmt.Sprintf("entry %d: %s", i, reason))
		}
	}
	return TokenResult{OK: len(reasons) == 0, Reasons: reasons}
}

// ── 2. Glossary adherence ─────────────────────────────────────────────────

type GlossaryTerm struct {
	Term        string   `json:"term"`
	MatchSource []string `json:"match_source"`
	DE          struct {
		Target string   `json:"target"`
		Match  []string `json:"match"`
	} `json:"de"`
	FR struct {
		Target string   `json:"target"`
		Match  []string `json:"match"`
	} `json:"fr"`
}

type Glossary struct {
	Note  string         `json:"note"`
	Terms []GlossaryTerm `json:"terms"`
}

func (t GlossaryTerm) for_(lang string) (string, []string) {
	if lang == "de" {
		return t.DE.Target, t.DE.Match
	}
	return t.FR.Target, t.FR.Match
}

type GlossaryResult struct {
	Applicable []string `json:"applicable,omitempty"`
	Violations []string `json:"violations,omitempty"`
}

// ApplicableTerms finds which glossary terms occur in the source, longest match
// first with span masking so "council meeting" does not also fire "council".
func (g Glossary) ApplicableTerms(source string) []GlossaryTerm {
	plain := fold(stripTokens(source))
	masked := []byte(plain)

	type cand struct {
		term GlossaryTerm
		pat  string
	}
	var cands []cand
	for _, t := range g.Terms {
		for _, p := range t.MatchSource {
			cands = append(cands, cand{t, fold(p)})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return len(cands[i].pat) > len(cands[j].pat) })

	seen := map[string]bool{}
	var out []GlossaryTerm
	for _, c := range cands {
		loc := wordRe(regexp.QuoteMeta(c.pat)).FindStringSubmatchIndex(string(masked))
		if loc == nil {
			continue
		}
		idx := loc[2]
		for i := idx; i < idx+len(c.pat) && i < len(masked); i++ {
			masked[i] = '\x00'
		}
		if !seen[c.term.Term] {
			seen[c.term.Term] = true
			out = append(out, c.term)
		}
	}
	return out
}

func (g Glossary) Check(source, output, lang string) GlossaryResult {
	res := GlossaryResult{}
	outPlain := fold(stripTokens(output))
	for _, t := range g.ApplicableTerms(source) {
		target, matches := t.for_(lang)
		res.Applicable = append(res.Applicable, t.Term)
		hit := false
		for _, m := range matches {
			if strings.Contains(outPlain, fold(m)) {
				hit = true
				break
			}
		}
		if !hit {
			res.Violations = append(res.Violations, fmt.Sprintf("%s→%s", t.Term, target))
		}
	}
	return res
}

// fold lowercases and strips diacritics, so a missing accent is a spelling
// problem rather than a glossary violation.
func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, strings.ToLower(s))
	if err != nil {
		return strings.ToLower(s)
	}
	return out
}

// ── 3. Register drift ─────────────────────────────────────────────────────

// Go's \b is ASCII-only, so in "complète" it fires between "è" and "te" and in
// "Anwohner" between "h" and "ner". Every boundary here is therefore spelled
// out against a Unicode letter/digit class instead.
const nonWord = `[^\p{L}\p{N}_]`

func wordRe(alts string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|` + nonWord + `)(` + alts + `)(?:` + nonWord + `|$)`)
}

var registerRe = map[string]*regexp.Regexp{
	"de": wordRe(`du|dein|deine|deinen|deinem|deiner|deines|dich|dir|euch|euer|eure`),
	"fr": wordRe(`tu|ton|ta|tes|toi|te|t'`),
}

type RegisterResult struct {
	Hits              []string `json:"hits,omitempty"`
	SuspectedFalsePos []string `json:"suspected_false_positives,omitempty"`
}

// CheckRegister scans for informal forms. It is a heuristic with known false
// positives on quoted speech, so hits inside quotation marks are reported
// separately rather than silently counted or silently dropped.
func CheckRegister(output, lang string) RegisterResult {
	re, ok := registerRe[lang]
	if !ok {
		return RegisterResult{}
	}
	plain := stripTokens(output)
	quoted := quotedSpans(plain)

	res := RegisterResult{}
	for _, loc := range re.FindAllStringSubmatchIndex(plain, -1) {
		word := strings.TrimSpace(plain[loc[2]:loc[3]])
		inQuote := false
		for _, q := range quoted {
			if loc[0] >= q[0] && loc[1] <= q[1] {
				inQuote = true
				break
			}
		}
		if inQuote {
			res.SuspectedFalsePos = append(res.SuspectedFalsePos, word)
		} else {
			res.Hits = append(res.Hits, word)
		}
	}
	return res
}

// quotedSpans returns byte ranges inside straight or typographic quotes.
func quotedSpans(s string) [][2]int {
	var spans [][2]int
	pairs := [][2]string{{`"`, `"`}, {"“", "”"}, {"«", "»"}, {"„", "“"}}
	for _, p := range pairs {
		start := 0
		for {
			i := strings.Index(s[start:], p[0])
			if i < 0 {
				break
			}
			i += start
			j := strings.Index(s[i+len(p[0]):], p[1])
			if j < 0 {
				break
			}
			j += i + len(p[0])
			spans = append(spans, [2]int{i, j + len(p[1])})
			start = j + len(p[1])
		}
	}
	return spans
}
