# Machine translation: one call per Text Slot, positional paired tokens, OpenRouter

Translation is one request per `machine` **Text Slot**, with the whole tokenized source document
and the campaign glossary riding along as read-only context. Inline markup never reaches the
provider: it is replaced by **positional paired tokens** (`Sign {{1}}here{{/1}} now`) whose tag
names and attributes are held out of band, so the model never receives a `<` character.

## Why per-slot, and not the reason you would expect

Whole-document — send `[{id, text}, …]`, require the same array back, validate by set identity —
was seriously considered and is the shape that buys terminology consistency across a piece, which
is what campaign prose needs most. Two arguments for per-slot were raised and **withdrawn**:
a WMT25 structure-preservation figure that measured free prose rather than a schema-enforced id
array, and prompt caching (Anthropic's cache floor is 4,096 tokens, so a system prompt plus
glossary plausibly caches nothing at all).

The argument that survives is **constraint composition**. Instruction-following degrades with
model size far more sharply than translation quality does — one benchmark puts a 0.8B model at
7.46 on multi-constraint against 82.48 on single-constraint at 27B. A whole-document call adds
*"return the same array, same ids, same length"* as one more simultaneous constraint on top of
tokens, glossary and register, on precisely the axis that collapses first. Per-slot minimises the
number of things the model must satisfy at once, the blast radius of a failure is one string, and
a retry costs one call. Whole-document remains additive behind the port if review ever shows
terminology drifting.

## EU data residency does not bind this flow

This is the surprising part, and the reason it is recorded. `CONTEXT.md` commits the project to EU
data residency, which is why the Mailer is SES in an EU region (ADR-0006, ADR-0024) — and an
earlier decision put translation on Amazon Bedrock's EU inference profile for the same reason.

That reasoning does not extend here. Translation reads the source's **Published Copy** (ADR-0034)
and Signature free text is out of scope for machine translation entirely, so the translator
receives text that is **already public** and **no Supporter PII whatsoever**. The residency line
covers the VPS, the SES region and the backup bucket because those hold personal data. This flow
holds none.

Consequence: the provider is **OpenRouter** over `net/http` and `encoding/json` —
**no SigV4, no AWS SDK, no IAM user, zero new dependencies**.

## Decisions bundled here

- **Tokens are paired and positional** — `{{1}}here{{/1}}`, voids single. Positional (never
  tag-named) is a hard requirement from the `source_hash` design: `<b>`→`<strong>` must not fake
  staleness. Paired is what makes **balance and nesting** checkable; an earlier `{{1}}…{{2}}`
  illustration used two unrelated numbers for one element, so `{{2}}here{{1}}` would have passed a
  set comparison.
- **Every element is tokenized, block-level and inline alike.** The rejected alternative —
  newline-delimited block structure — reads more naturally to a model but trades a checkable fault
  for dropped paragraph breaks, which is the one failure mode the literature actually measured and
  found bad.
- **Numbering restarts at 1 in each slot.** Document-scoped numbering would renumber every later
  slot when a block is inserted, faking staleness across the whole document.
- **The tokenizer and the hash live together in `internal/blocks`**, not in the translator
  package. The requirement is that the bytes hashed are *exactly* the bytes sent; two packages
  cannot guarantee that, one function can. The translator owns the call, the wire shape, the
  checks, and href re-injection — but not the token format.
- **The port follows ADR-0006**: `domain.Translator` with one method, implementation in
  `internal/translator/openrouter`, fake for tests. **The glossary is passed as domain data**, not
  as a provider handle — that is what keeps DeepL a swap rather than a rewrite, and it is what
  makes the adherence check possible at all.
- **Routing is pinned with three parameters**: `provider.order`, `allow_fallbacks: false`, and
  **`require_parameters: true`**. Silent cross-provider fallback is OpenRouter's default, and
  capability varies **per endpoint, not per model** — the same model at the same price has
  structured outputs on one provider's endpoint and not on another's. `require_parameters` turns
  "this endpoint ignored my schema" into a retryable routing failure instead of a silently
  degraded response.
- **`strict` structured output is a hard gate**, because endpoint-level schema enforcement removes
  a whole constraint dimension from the model, which is the scarce resource. A model whose pinned
  endpoint lacks it is not a candidate.
- **Model and endpoint are configuration, not code.** OpenRouter makes the model a string, so this
  is a tunable, not a commitment.
- **Target register is formal — German *Sie*, French *vous*.**

## Verification is three checks, not one

Token-set identity alone is the *cheap* half: placeholder preservation on its own is near-saturated
even in small models. The genuinely unguarded failures are a **silently unapplied glossary term**
and **register drift to du/tu**, both of which produce output that looks perfectly clean.

1. **Token check** — set identity, pair balance, nesting. Structural and total.
2. **Glossary adherence** — if a source slot contains a glossary term, the output must contain its
   target term.
3. **Register drift** — scan for informal forms. A heuristic with known false positives on quoted
   speech.

**Semantic token position is explicitly unchecked** — a response can carry the right token set with
the emphasis on the wrong word, and no automatic check catches that. The approval gate is the
control; that is what it is for.

**The paragraph above this list is in tension with the first measurement, and is left standing.**
Spike #169 found the opposite ordering: **zero** register drift in 1,112 calls across both
languages and every candidate, **one** glossary miss in 228 applicable terms on the viable
candidates, and the token check as the only check that discriminated between candidates at all. On
that corpus the "cheap half" was the discriminating half. This is one corpus of formal source
prose with an explicit register instruction in the prompt, which is far too little to overturn the
reasoning here — but whoever builds `internal/translator` should know the prediction has been
tested once and did not hold. All three checks stay. See `scripts/spike169/FINDINGS.md`.

The one glossary miss is precisely the failure this section describes: `The Ostpark Residents'
Initiative` → `Bürgerinitiative Ostpark`, idiomatic German carrying the wrong glossary term, with
every structural check passing. That case is the argument for keeping check 2 deterministic.

## Consequences

- **Failure is a repair retry naming the fault**, then a **partial write**: slots that passed get
  `machine` provenance, slots that failed get none and therefore inherit from source. The job is
  idempotent by construction — each attempt translates only the slots whose hash is missing or
  stale — and `done_at` is set only when every `machine` slot lands.
- Nothing partial can reach the public: it lands in the Working Copy, and approval is Publish.
- **Tokenize-everything was adopted without empirical evidence**, behind a named trigger: if a
  fidelity spike showed it violating materially more often than the alternative shape, it would be
  replaced. The choice is reversible inside `internal/blocks` — the port and the checks do not
  change — so it failed the hard-to-reverse test that would have justified stalling on it.

  **The trigger was tested and stays unpulled** (spike #169, `scripts/spike169/FINDINGS.md`).
  Tokenize-everything against inline-only-plus-array, 50 Text Slots × de/fr, on both models that
  passed the structured-output gate: **0 token violations out of 100 for each shape on each
  model** — indistinguishable, not merely "not materially worse". Tokenize-everything stands and
  `internal/blocks` can be specified against it.

  Two further findings from that spike bind this ADR. **The default model is
  `google/gemini-3.1-flash-lite` pinned `google-vertex/global`** (fallback
  `anthropic/claude-haiku-4.5` pinned `anthropic`), both with zero violations on all three checks.
  And **`require_parameters: true` earns its place**: `mistralai/mistral-small-3.2-24b-instruct`
  at `deepinfra/fp8` advertises `structured_outputs` and does not honour it, returning `{` padded
  to `max_tokens` in 87 of 100 calls. Advertised is not honoured, per endpoint, exactly as the
  routing decision above assumes.
- The campaign glossary becomes load-bearing, and its shape is a separate open decision.
