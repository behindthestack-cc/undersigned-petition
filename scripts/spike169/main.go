package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/joho/godotenv"
	"golang.org/x/net/html"
)

// Spike #169: measure token fidelity, glossary adherence and register on the
// OpenRouter candidates, with every request pinned and every serving endpoint
// recorded. Throwaway — the real translator lands per ADR-0035.

// promptVersion v1 put the glossary immediately after the token rules, and
// models generalised "tokens wrap the words they mark" into "wrap glossary
// terms in tokens" — inventing tokens in slots whose source had none. v2 makes
// the closed-set rule explicit. Kept as a version so v1 evidence survives.
const promptVersion = "v2"

type Candidate struct {
	Slug string
	Pin  string
	Note string
}

var candidates = []Candidate{
	{"google/gemini-3.1-flash-lite", "google-vertex/global", "#167's recommended default"},
	{"tencent/hy-mt2-7b", "tencent/fp8", "translation specialisation"},
	{"mistralai/mistral-small-3.2-24b-instruct", "deepinfra/fp8", "cheapest defensible open weight"},
	{"anthropic/claude-haiku-4.5", "anthropic", "instruction-following ceiling"},
}

var langNames = map[string]string{"de": "German", "fr": "French"}
var langFormal = map[string]string{
	"de": "Use the formal Sie/Ihr forms throughout. Never use du, dein, dich or dir.",
	"fr": "Use the formal vous/votre forms throughout. Never use tu, ton, ta, tes or toi.",
}

type Slot struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Source string `json:"source"`
}

type Corpus struct {
	Note  string `json:"note"`
	Slots []Slot `json:"slots"`
}

// Record is one measured translation: the call plus all three checks.
type Record struct {
	SlotID      string         `json:"slot_id"`
	Lang        string         `json:"lang"`
	Shape       string         `json:"shape"`
	Model       string         `json:"model"`
	Pin         string         `json:"pin"`
	Source      string         `json:"source_html"`
	Sent        string         `json:"sent"`
	Output      string         `json:"output"`
	SentEntries []string       `json:"sent_entries,omitempty"`
	OutEntries  []string       `json:"out_entries,omitempty"`
	Call        *CallResult    `json:"call"`
	Token       TokenResult    `json:"token_check"`
	Glossary    GlossaryResult `json:"glossary_check"`
	Register    RegisterResult `json:"register_check"`
	ShapeErr    string         `json:"shape_error,omitempty"`
}

func main() {
	var (
		phase     = flag.String("phase", "1", "probe | 1 | 2 | selftest")
		only      = flag.String("models", "", "comma-separated model slugs to restrict to")
		langsFlag = flag.String("langs", "de,fr", "comma-separated languages")
		limit     = flag.Int("slots", 0, "limit number of slots (0 = all)")
		shape     = flag.String("shape", "A", "A | B")
		conc      = flag.Int("concurrency", 5, "in-flight requests")
		budget    = flag.Float64("budget", 3.0, "hard USD budget; abort when reached")
		outDir    = flag.String("out", "scripts/spike169/results", "results directory")
		envPath   = flag.String("env", "./.env", "path to .env holding OPENROUTER_API_KEY")
	)
	flag.Parse()
	log.SetFlags(0)

	corpus := mustLoadCorpus("scripts/spike169/corpus.json")
	gloss := mustLoadGlossary("scripts/spike169/glossary.json")

	if *phase == "selftest" {
		selftest(corpus, gloss)
		return
	}

	// -phase=recheck recomputes all three checks over stored outputs. Checker
	// bugs are then free to fix: no call is repeated and no money is spent.
	if *phase == "recheck" {
		files, _ := filepath.Glob(filepath.Join(*outDir, "*.json"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			var recs []Record
			if json.Unmarshal(b, &recs) != nil {
				continue
			}
			for i := range recs {
				r := &recs[i]
				if r.Output == "" {
					continue
				}
				if r.Shape == "B" && r.SentEntries != nil && r.OutEntries != nil {
					r.Token = CheckTokensMulti(r.SentEntries, r.OutEntries)
				} else {
					r.Token = CheckTokens(r.Sent, r.Output)
				}
				r.Glossary = gloss.Check(r.Source, r.Output, r.Lang)
				r.Register = CheckRegister(r.Output, r.Lang)
			}
			nb, _ := json.MarshalIndent(recs, "", "  ")
			_ = os.WriteFile(f, nb, 0o644)
			log.Printf("rechecked %s (%d records)", f, len(recs))
		}
		return
	}

	_ = godotenv.Load(*envPath)
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		log.Fatalf("OPENROUTER_API_KEY not found in %s", *envPath)
	}
	client := NewClient(key)
	ctx := context.Background()

	label, startUsage, keyLimit, err := client.KeyInfo(ctx)
	if err != nil {
		log.Fatalf("key probe failed: %v", err)
	}
	lim := "none"
	if keyLimit != nil {
		lim = fmt.Sprintf("$%.2f", *keyLimit)
	}
	log.Printf("key %s · spent so far $%.5f · limit %s · budget for this run $%.2f", label, startUsage, lim, *budget)

	slots := corpus.Slots
	if *limit > 0 && *limit < len(slots) {
		slots = slots[:*limit]
	}
	langs := strings.Split(*langsFlag, ",")

	cands := candidates
	if *only != "" {
		want := map[string]bool{}
		for _, m := range strings.Split(*only, ",") {
			want[strings.TrimSpace(m)] = true
		}
		var filtered []Candidate
		for _, c := range candidates {
			if want[c.Slug] {
				filtered = append(filtered, c)
			}
		}
		cands = filtered
	}
	if len(cands) == 0 {
		log.Fatal("no candidates selected")
	}

	if err := os.MkdirAll(filepath.Join(*outDir, "cache"), 0o755); err != nil {
		log.Fatal(err)
	}

	type job struct {
		cand Candidate
		lang string
		slot Slot
	}
	var jobs []job
	for _, c := range cands {
		for _, l := range langs {
			for _, s := range slots {
				jobs = append(jobs, job{c, l, s})
			}
		}
	}
	log.Printf("phase %s · shape %s · %d candidate(s) × %d lang(s) × %d slot(s) = %d calls",
		*phase, *shape, len(cands), len(langs), len(slots), len(jobs))

	var (
		mu      sync.Mutex
		records []Record
		spent   atomic.Value
		done    int64
		aborted atomic.Bool
	)
	spent.Store(0.0)
	addSpend := func(c float64) float64 {
		mu.Lock()
		defer mu.Unlock()
		v := spent.Load().(float64) + c
		spent.Store(v)
		return v
	}

	sem := make(chan struct{}, *conc)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func(j job) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if aborted.Load() {
				return
			}

			cacheKey := hashKey(j.cand.Slug, j.cand.Pin, j.lang, j.slot.ID, *shape, promptVersion)
			cachePath := filepath.Join(*outDir, "cache", cacheKey+".json")
			if b, err := os.ReadFile(cachePath); err == nil {
				var r Record
				if json.Unmarshal(b, &r) == nil {
					mu.Lock()
					records = append(records, r)
					mu.Unlock()
					atomic.AddInt64(&done, 1)
					return
				}
			}

			r := translateOne(ctx, client, gloss, j.cand, j.lang, j.slot, *shape)
			if r.Call != nil {
				total := addSpend(r.Call.Cost)
				if total >= *budget {
					aborted.Store(true)
					log.Printf("BUDGET REACHED at $%.4f — aborting further dispatch", total)
				}
			}
			b, _ := json.MarshalIndent(r, "", "  ")
			_ = os.WriteFile(cachePath, b, 0o644)

			mu.Lock()
			records = append(records, r)
			mu.Unlock()
			n := atomic.AddInt64(&done, 1)
			if n%25 == 0 {
				log.Printf("  %d/%d done · $%.4f", n, len(jobs), spent.Load().(float64))
			}
		}(j)
	}
	wg.Wait()

	// Second pass: resolve every call against /api/v1/generation, which is the
	// field of record for the serving endpoint. Doing it here rather than inline
	// keeps workers unblocked and gives the record time to materialise.
	backfilled, missed := 0, 0
	var bwg sync.WaitGroup
	bsem := make(chan struct{}, *conc)
	for i := range records {
		if records[i].Call == nil || records[i].Call.GenerationID == "" {
			continue
		}
		if records[i].Call.GenerationTimeMS > 0 {
			continue // already resolved on an earlier run
		}
		bwg.Add(1)
		go func(i int) {
			defer bwg.Done()
			bsem <- struct{}{}
			defer func() { <-bsem }()
			if client.Backfill(ctx, records[i].Call) {
				mu.Lock()
				backfilled++
				mu.Unlock()
				ck := hashKey(records[i].Model, records[i].Pin, records[i].Lang, records[i].SlotID, *shape, promptVersion)
				b, _ := json.MarshalIndent(records[i], "", "  ")
				_ = os.WriteFile(filepath.Join(*outDir, "cache", ck+".json"), b, 0o644)
			} else {
				mu.Lock()
				missed++
				mu.Unlock()
			}
		}(i)
	}
	bwg.Wait()
	if backfilled+missed > 0 {
		log.Printf("endpoint backfill: %d resolved, %d unresolved", backfilled, missed)
	}

	sort.Slice(records, func(i, k int) bool {
		if records[i].Model != records[k].Model {
			return records[i].Model < records[k].Model
		}
		if records[i].Lang != records[k].Lang {
			return records[i].Lang < records[k].Lang
		}
		return records[i].SlotID < records[k].SlotID
	})

	outFile := filepath.Join(*outDir, fmt.Sprintf("phase%s-shape%s-%s.json", *phase, *shape, promptVersion))
	b, _ := json.MarshalIndent(records, "", "  ")
	if err := os.WriteFile(outFile, b, 0o644); err != nil {
		log.Fatal(err)
	}

	_, endUsage, _, _ := client.KeyInfo(ctx)
	log.Printf("\nwrote %s (%d records)", outFile, len(records))
	log.Printf("spend this run (key delta): $%.5f", endUsage-startUsage)
	printSummary(records)
}

func translateOne(ctx context.Context, c *Client, g Glossary, cand Candidate, lang string, slot Slot, shape string) Record {
	r := Record{
		SlotID: slot.ID, Lang: lang, Shape: shape,
		Model: cand.Slug, Pin: cand.Pin, Source: slot.Source,
	}

	switch shape {
	case "A":
		sent, _, err := TokenizeA(slot.Source)
		if err != nil {
			r.ShapeErr = "tokenize: " + err.Error()
			return r
		}
		if err := assertNoAngleBracket(sent); err != nil {
			r.ShapeErr = err.Error()
			return r
		}
		r.Sent = sent
		msgs := []chatMessage{
			{Role: "system", Content: systemPromptA(lang, g)},
			{Role: "user", Content: sent},
		}
		call, err := c.Chat(ctx, cand.Slug, cand.Pin, msgs, schemaA(), 1024)
		r.Call = call
		if err != nil {
			return r
		}
		var parsed struct {
			Translation string `json:"translation"`
		}
		if json.Unmarshal([]byte(call.Content), &parsed) == nil && parsed.Translation != "" {
			call.StrictHonoured = true
			r.Output = parsed.Translation
		} else {
			// strict:true was not honoured — fall back to the raw content so the
			// other checks still have something to measure.
			r.Output = call.Content
		}

	case "B":
		entries, err := TokenizeB(slot.Source)
		if err != nil {
			r.ShapeErr = "tokenize: " + err.Error()
			return r
		}
		var send []string
		var idxMap []int
		for i, e := range entries {
			if e.Translate {
				if err := assertNoAngleBracket(e.Text); err != nil {
					r.ShapeErr = err.Error()
					return r
				}
				send = append(send, e.Text)
				idxMap = append(idxMap, i)
			}
		}
		if len(send) == 0 {
			r.Sent = ""
			r.Output = ""
			return r
		}
		payload, _ := json.Marshal(send)
		r.Sent = string(payload)
		msgs := []chatMessage{
			{Role: "system", Content: systemPromptB(lang, g)},
			{Role: "user", Content: string(payload)},
		}
		call, err := c.Chat(ctx, cand.Slug, cand.Pin, msgs, schemaB(), 2048)
		r.Call = call
		if err != nil {
			return r
		}
		var parsed struct {
			Blocks []string `json:"blocks"`
		}
		if json.Unmarshal([]byte(call.Content), &parsed) == nil && parsed.Blocks != nil {
			call.StrictHonoured = true
			if len(parsed.Blocks) != len(send) {
				r.ShapeErr = fmt.Sprintf("array-length: sent %d, got %d", len(send), len(parsed.Blocks))
			}
			// Reassemble in original order so the checks see the whole slot.
			out := make([]string, len(entries))
			for i, e := range entries {
				out[i] = e.Text
			}
			for k, i := range idxMap {
				if k < len(parsed.Blocks) {
					out[i] = parsed.Blocks[k]
				}
			}
			r.Output = strings.Join(out, "\n")
			r.OutEntries = out
		} else {
			r.Output = call.Content
		}
		srcParts := make([]string, len(entries))
		for i, e := range entries {
			srcParts[i] = e.Text
		}
		r.Sent = strings.Join(srcParts, "\n")
		r.SentEntries = srcParts
	}

	if r.Output != "" {
		if shape == "B" && r.SentEntries != nil && r.OutEntries != nil {
			r.Token = CheckTokensMulti(r.SentEntries, r.OutEntries)
		} else {
			r.Token = CheckTokens(r.Sent, r.Output)
		}
		r.Glossary = g.Check(slot.Source, r.Output, lang)
		r.Register = CheckRegister(r.Output, lang)
	}
	return r
}

func glossaryBlock(lang string, g Glossary) string {
	var b strings.Builder
	for _, t := range g.Terms {
		target, _ := t.for_(lang)
		fmt.Fprintf(&b, "- %s → %s\n", t.Term, target)
	}
	return b.String()
}

func systemPromptA(lang string, g Glossary) string {
	return fmt.Sprintf(`You are a professional translator for a civic petition platform. Translate the user's text from English into %s.

Rules:
1. Register: formal. %s
2. The text may contain positional markup tokens: paired tokens like {{1}} ... {{/1}} and standalone tokens like {{3}}. The set of tokens in your output must be EXACTLY the set in the input — same numbers, same pairing, same nesting order, same count. Never invent a token. If the input contains no tokens, your output must contain no tokens. Each pair wraps the words it marks, so keep it around the corresponding translated words.
3. Never output a < character.
4. Apply this glossary exactly. Where a source term appears, its target translation must appear in your translation. This is a wording requirement only: never put tokens around a glossary term, and never add markup of any kind because of it.
%s
5. Translate only. No notes, no explanation, no commentary.`, langNames[lang], langFormal[lang], glossaryBlock(lang, g))
}

func systemPromptB(lang string, g Glossary) string {
	return fmt.Sprintf(`You are a professional translator for a civic petition platform. You receive a JSON array of text blocks in English. Translate each block into %s.

Rules:
1. Return an array with exactly the same number of elements, in the same order. Element i of your output must be the translation of element i of the input.
2. Register: formal. %s
3. Blocks may contain positional inline markup tokens: paired tokens like {{1}} ... {{/1}} and standalone tokens like {{3}}. The set of tokens in each output block must be EXACTLY the set in the corresponding input block — same numbers, same pairing, same nesting, same count. Never invent a token. If an input block contains no tokens, your output block must contain none. Numbering restarts in each block.
4. Never output a < character.
5. Apply this glossary exactly. Where a source term appears, its target translation must appear in your translation. This is a wording requirement only: never put tokens around a glossary term, and never add markup of any kind because of it.
%s
6. Translate only. No notes, no explanation, no commentary.`, langNames[lang], langFormal[lang], glossaryBlock(lang, g))
}

func schemaA() any {
	return map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   "translation",
			"strict": true,
			"schema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{"translation": map[string]any{"type": "string"}},
				"required":             []string{"translation"},
				"additionalProperties": false,
			},
		},
	}
}

func schemaB() any {
	return map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   "translation_blocks",
			"strict": true,
			"schema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"blocks": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required":             []string{"blocks"},
				"additionalProperties": false,
			},
		},
	}
}

// ── summary ───────────────────────────────────────────────────────────────

type agg struct {
	n, tokenBad, glossApplicable, glossBad, regHits, regFP, callErr, strictNo, shapeErr int
	cost                                                                                float64
	tps                                                                                 []float64
	served                                                                              map[string]int
}

func printSummary(records []Record) {
	byKey := map[string]*agg{}
	order := []string{}
	for _, r := range records {
		k := r.Model + " [" + r.Pin + "] " + r.Lang
		a, ok := byKey[k]
		if !ok {
			a = &agg{served: map[string]int{}}
			byKey[k] = a
			order = append(order, k)
		}
		a.n++
		if r.ShapeErr != "" {
			a.shapeErr++
		}
		if r.Call != nil {
			a.cost += r.Call.Cost
			if r.Call.Err != "" {
				a.callErr++
			}
			if !r.Call.StrictHonoured && r.Call.Err == "" {
				a.strictNo++
			}
			if r.Call.ServedBy != "" {
				a.served[r.Call.ServedBy]++
			}
			if r.Call.TokensPerSecond > 0 {
				a.tps = append(a.tps, r.Call.TokensPerSecond)
			}
		}
		if r.Output != "" && !r.Token.OK {
			a.tokenBad++
		}
		a.glossApplicable += len(r.Glossary.Applicable)
		a.glossBad += len(r.Glossary.Violations)
		a.regHits += len(r.Register.Hits)
		a.regFP += len(r.Register.SuspectedFalsePos)
	}
	sort.Strings(order)
	fmt.Println()
	fmt.Printf("%-58s %5s %8s %10s %9s %8s %8s\n", "candidate / lang", "n", "tokenX", "glossX", "regX", "strictNo", "errs")
	for _, k := range order {
		a := byKey[k]
		fmt.Printf("%-58s %5d %8s %10s %9s %8d %8d\n", k, a.n,
			fmt.Sprintf("%d (%.0f%%)", a.tokenBad, pct(a.tokenBad, a.n)),
			fmt.Sprintf("%d/%d", a.glossBad, a.glossApplicable),
			fmt.Sprintf("%d(+%dq)", a.regHits, a.regFP),
			a.strictNo, a.callErr+a.shapeErr)
	}
	fmt.Println()
	for _, k := range order {
		a := byKey[k]
		var eps []string
		for s, n := range a.served {
			eps = append(eps, fmt.Sprintf("%s×%d", s, n))
		}
		sort.Strings(eps)
		med := median(a.tps)
		fmt.Printf("  %-58s served by %s · median %.1f tok/s · $%.4f\n", k, strings.Join(eps, ","), med, a.cost)
	}
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[len(s)/2]
}

// ── selftest: no API calls ────────────────────────────────────────────────

func selftest(c Corpus, g Glossary) {
	fmt.Println("tokenizer selftest — no API calls")
	bad := 0
	for _, s := range c.Slots {
		a, info, err := TokenizeA(s.Source)
		if err != nil {
			fmt.Printf("  %s TOKENIZE ERR %v\n", s.ID, err)
			bad++
			continue
		}
		if err := assertNoAngleBracket(a); err != nil {
			fmt.Printf("  %s %v\n", s.ID, err)
			bad++
		}
		// Round-trip: tokenizing must be lossless.
		if got := DetokenizeA(a, info); normalizeHTML(got) != normalizeHTML(s.Source) {
			fmt.Printf("  %s ROUND-TRIP MISMATCH\n    src %s\n    got %s\n", s.ID, s.Source, got)
			bad++
		}
		// An unchanged output must pass its own token check.
		if r := CheckTokens(a, a); !r.OK {
			fmt.Printf("  %s IDENTITY FAILS TOKEN CHECK: %v\n", s.ID, r.Reasons)
			bad++
		}
		entries, err := TokenizeB(s.Source)
		if err != nil {
			fmt.Printf("  %s SHAPE-B ERR %v\n", s.ID, err)
			bad++
			continue
		}
		for _, e := range entries {
			if err := assertNoAngleBracket(e.Text); err != nil {
				fmt.Printf("  %s shapeB %v\n", s.ID, err)
				bad++
			}
		}
	}
	fmt.Printf("\n%d slots checked, %d problems\n", len(c.Slots), bad)

	// Check checker behaviour on deliberately broken output.
	fmt.Println("\ncheck behaviour on synthetic faults:")
	src := "{{1}}Sign {{2}}here{{/2}}{{/1}}"
	cases := map[string]string{
		"identical":     "{{1}}Unterschreiben {{2}}hier{{/2}}{{/1}}",
		"dropped token": "{{1}}Unterschreiben hier{{/1}}",
		"swapped nest":  "{{1}}Unterschreiben {{2}}hier{{/1}}{{/2}}",
		"extra token":   "{{1}}Unterschreiben {{2}}hier{{/2}}{{/1}}{{3}}",
		"unclosed":      "{{1}}Unterschreiben {{2}}hier{{/2}}",
	}
	keys := make([]string, 0, len(cases))
	for k := range cases {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		r := CheckTokens(src, cases[k])
		fmt.Printf("  %-14s ok=%-5v %s\n", k, r.OK, strings.Join(r.Reasons, " | "))
	}

	fmt.Println("\nglossary applicability (first 6 slots):")
	for _, s := range c.Slots[:6] {
		var names []string
		for _, t := range g.ApplicableTerms(s.Source) {
			names = append(names, t.Term)
		}
		fmt.Printf("  %-6s %v\n", s.ID, names)
	}

	fmt.Println("\nregister heuristic:")
	for _, tc := range []struct{ lang, text string }{
		{"de", "Unterschreiben Sie hier, bitte."},
		{"de", "Unterschreibe hier und teile es mit deinen Nachbarn."},
		{"de", `Der Bericht sagt: "Du musst handeln." Ansonsten gilt Sie.`},
		{"fr", "Signez cette pétition, s'il vous plaît."},
		{"fr", "Signe ta pétition et partage-la avec tes voisins."},
	} {
		r := CheckRegister(tc.text, tc.lang)
		fmt.Printf("  %s hits=%v quoted=%v  %q\n", tc.lang, r.Hits, r.SuspectedFalsePos, tc.text)
	}
}

// normalizeHTML re-renders through the same parser, so the round-trip check
// compares structure rather than incidental attribute spelling.
func normalizeHTML(s string) string {
	nodes, err := parseFragment(s)
	if err != nil {
		return s
	}
	var b strings.Builder
	for _, n := range nodes {
		if err := html.Render(&b, n); err != nil {
			return s
		}
	}
	return b.String()
}

// ── loading ───────────────────────────────────────────────────────────────

func mustLoadCorpus(path string) Corpus {
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	var c Corpus
	if err := json.Unmarshal(b, &c); err != nil {
		log.Fatal(err)
	}
	return c
}

func mustLoadGlossary(path string) Glossary {
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	var g Glossary
	if err := json.Unmarshal(b, &g); err != nil {
		log.Fatal(err)
	}
	return g
}

func hashKey(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])[:16]
}
