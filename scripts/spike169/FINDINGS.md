# Spike #169 — token fidelity, glossary adherence and register on the OpenRouter candidates

Closes the empirical test [#145](https://github.com/behindthestack-cc/undersigned-petition/issues/145) §9 named as
the highest-value open item, deferred across three tickets. Measures what
[#167](https://github.com/behindthestack-cc/undersigned-petition/issues/167) chose to measure.

**1,112 pinned calls · $0.3609 · 50 Text Slots × de/fr × 4 candidates × 2 tokenization shapes.**

---

## Two verdicts

### 1. ADR-0035 / #147 §8 tokenization trigger: **stays unpulled**

Shape A (tokenize-everything, adopted) against Shape B (inline-only-plus-array), same 50 **Text
Slots**, both languages, on the two candidates that survived Phase 1:

| Candidate | Shape A token violations | Shape B token violations |
|---|---|---|
| `google/gemini-3.1-flash-lite` | **0 / 100** | **0 / 100** |
| `anthropic/claude-haiku-4.5` | **0 / 100** | **0 / 100** |

The adopted shape is not materially worse. It is indistinguishable. The trigger's condition is not
met, so `internal/blocks` keeps tokenize-everything and **PRD 1 can specify the tokenizer now**.

ADR-0035's consequence line — *"Tokenize-everything is adopted without empirical evidence, behind a
named trigger"* — can be retired. It now has evidence.

### 2. Default model: `google/gemini-3.1-flash-lite`, pinned `google-vertex/global`

Zero violations on all three checks across 200 delivered calls. 100% valid structured output.
~67 tok/s median. Fallback is `anthropic/claude-haiku-4.5` pinned `anthropic`: identical token
numbers, one **Campaign Glossary** miss, ~4.8× the cost ($0.2449 vs $0.0515 for the same work).

Cost was not a selection criterion — #167 already put every candidate under €1/month.

---

## Phase 1 — all four candidates, Shape A, corrected prompt

Violations are counted **separately per check**, never blended. Glossary is counted per applicable
term occurrence, not per slot.

| Candidate | Pin | Lang | Token X | Glossary X / applicable | Register X | Served by |
|---|---|---|---|---|---|---|
| `gemini-3.1-flash-lite` | `google-vertex/global` | de | **0 / 50** | 0 / 57 | 0 | Google |
| `gemini-3.1-flash-lite` | `google-vertex/global` | fr | **0 / 50** | 0 / 57 | 0 | Google |
| `claude-haiku-4.5` | `anthropic` | de | **0 / 50** | 1 / 57 | 0 | Anthropic |
| `claude-haiku-4.5` | `anthropic` | fr | **0 / 50** | 0 / 57 | 0 | Anthropic |
| `hy-mt2-7b` | `tencent/fp8` | de | 34 / 50 | 3 / 57 | 0 | Tencent |
| `hy-mt2-7b` | `tencent/fp8` | fr | 26 / 50 | 2 / 57 | 0 | Tencent |
| `mistral-small-3.2-24b` | `deepinfra/fp8` | de | 41 / 50 | 49 / 57 | 0 | DeepInfra |
| `mistral-small-3.2-24b` | `deepinfra/fp8` | fr | 41 / 50 | 51 / 57 | 0 | DeepInfra |

### Pin integrity

Every call carried `provider.order` + `allow_fallbacks: false` + `require_parameters: true`. The
serving endpoint was read back from `/api/v1/generation` → `provider_name` for every call.

**0 cross-provider fallbacks in 1,112 calls.** 1,095 endpoints recorded; 17 mistral calls returned
no `provider_name` on lookup, so they are unrecorded rather than mismatched.

### `strict: true` honoured

| Candidate | Honoured |
|---|---|
| `gemini-3.1-flash-lite` @ `google-vertex/global` | 300 / 300 |
| `claude-haiku-4.5` @ `anthropic` | 300 / 300 |
| `hy-mt2-7b` @ `tencent/fp8` | 205 / 212 |
| `mistral-small-3.2-24b` @ `deepinfra/fp8` | **24 / 200** |

---

## Disqualifications

### `mistralai/mistral-small-3.2-24b-instruct` @ `deepinfra/fp8` — structured output not honoured

**87 of 100 calls hit `finish_reason: length`, emitting `{` followed by whitespace to
`max_tokens`.** Only 13 returned usable output. This is degenerate constrained decoding at an
endpoint that *advertises* `structured_outputs` in its `supported_parameters`.

This is exactly the failure #169 said to watch for: advertised is not honoured, and capability
varies per endpoint rather than per model. ADR-0035 makes `strict` structured output a hard gate,
so this candidate is out.

It was the only candidate with a published independent en→de number and never got to show it. Its
token and glossary violation counts above are an artefact of non-delivery, not of translation
quality — do not cite them as quality figures.

### `tencent/hy-mt2-7b` @ `tencent/fp8` — token fidelity

51–68% token violation rate. The failure is consistent and specific: it **strips the outer
block-level token pair while preserving inline ones**. A translation-specialised model treats a
whole-string wrapper as noise.

Notably this is the one failure Shape B would have fixed, since Shape B never wraps a block in a
**Token**. But tencent is not the winner, so that does not rescue it.

**Its throughput listing is wrong.** Measured first and cheaply as #169 directed: **51.2 tok/s
median over 212 calls**, against the ~5 tok/s listed — roughly 10×. The listing was a low-sample
artefact. Tencent dies on fidelity, not on speed. The 8,192-token context remains real and would
have forced batching.

---

## #167's predicted ordering is inverted

#167 expected the token check to be closest to saturated and the **Campaign Glossary** and
**Register** checks to be the genuinely unguarded failures. On this corpus the opposite held.

- **Register: 0 violations in 1,112 calls, both languages, every candidate.** No `du`/`dein`/`dich`,
  no `tu`/`ton`/`toi`. One explicit instruction in the system prompt guarded it completely. Zero
  suspected false positives too, so this is not the heuristic being blind.
- **Campaign Glossary: 1 violation in 228 applicable terms** on the two viable candidates.
- **The token check was the only check that discriminated** between candidates at all.

**Do not over-read this.** One corpus, formal source prose, a short hand-written term list, and an
explicit register instruction that a production prompt may not always carry. What it does support:
register and glossary are cheap to guard with prompt instructions, and the structural check remains
the one worth automating.

The single genuine glossary miss is precisely ADR-0035's "looks perfectly clean" case:

> `The Ostpark Residents' Initiative` → `Bürgerinitiative Ostpark`

Idiomatic German, wrong glossary term, and no structural check would ever catch it. That is the
argument for the deterministic glossary check surviving into `internal/translator`.

---

## Three harness defects — two would have produced a wrong verdict

Recorded because the real checks in `internal/translator` will meet all three.

### 1. Constraint bleed from prompt v1 (load-bearing)

With **Campaign Glossary** rules sitting next to **Token** rules in one system prompt, models
generalised "tokens wrap the words they mark" into "wrap glossary terms in tokens" — **inventing
Tokens in slots whose source contained none**:

> `How to object before the deadline`
> → `Wie Sie vor Ablauf der {{1}}Frist{{/1}} eine {{2}}Einwendung{{/2}} einreichen`

Separating the two rule blocks took gemini 4/100 → 0/100 and haiku 14/100 → 0/100.

**Both result sets are committed** (`*-v1.json` and `*-v2.json`). Without the fix this spike would
have reported a ~4% token violation rate for the adopted shape — exactly the kind of number that
pulls #147 §8's trigger when it should not be pulled.

### 2. Go's `\b` is ASCII-only (load-bearing)

`\b` fires inside `complète` and `councillors`, manufacturing 3 phantom register hits and 1 phantom
glossary violation. Word boundaries in this domain must be spelled `[^\p{L}\p{N}_]`. Both the
**Register** scan and the glossary matcher need it.

### 3. Shape B numbering is per entry

Shape B restarts **Token** numbering in each array entry, so `{{1}}` legitimately recurs across
entries. The token check must run per entry, never on the joined string, or every multi-entry slot
reads as a duplicate-token violation.

---

## Caveats — read before citing any number here

**The corpus is a realistic stand-in, not real campaign content.** This project has no real
campaign yet: the database holds one **Petition** and two stub **Articles**, ~114 bytes of prose
in total. `corpus.json` is 50 slots of representative civic-campaign prose carrying markup that
mirrors what this app's editor actually emits.

- **Token-fidelity conclusions carry over.** Token violations depend on markup density and
  structure, not on whose campaign the words came from. Both verdicts rest on this check.
- **Glossary and register numbers are indicative only.** Both depend on real terminology and real
  authorial voice. Re-measure once real content exists.
- **French has no independent published evidence at all** (#167). These are the only French numbers
  that exist. Treat them as a green light to proceed, not as proof of French quality.

---

## Reproducing

```sh
# Needs OPENROUTER_API_KEY in the repo-root .env
go run ./scripts/spike169 -phase=selftest   # tokenizer round-trip, no API calls, no cost
go run ./scripts/spike169 -phase=recheck    # recompute all checks over cached output, free
go run ./scripts/spike169 -phase=1          # resumable; cache makes re-runs free
```

Files: `tokenize.go` (both shapes, round-trip assertions, no-`<` guard), `checks.go` (the three
checks), `client.go` (pinned calls, endpoint read-back), `main.go` (cache, concurrency, budget
abort), `analyze.py`, `corpus.json`, `glossary.json`, `results/`.

## Resolution records for #169

| Record | Value |
|---|---|
| Per-check violation rates per candidate | Table above, counted separately |
| Endpoint that served each run | Recorded per call; 0 fallbacks in 1,112 |
| Verdict on #147 §8's trigger | **Unpulled** — shapes indistinguishable |
| Confirmed default model for config | `google/gemini-3.1-flash-lite` @ `google-vertex/global` |
| Fallback | `anthropic/claude-haiku-4.5` @ `anthropic` |
| Spend | $0.3609 |
