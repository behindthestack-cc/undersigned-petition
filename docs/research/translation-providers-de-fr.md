# Translation providers for de/fr campaign prose

Research for [#145](https://github.com/behindthestack-cc/undersigned-petition/issues/145). Reports; does not decide.
All figures verified against vendor primary sources on **2026-08-21** unless a claim is explicitly
marked unverified. Prices move — re-check before anyone signs anything.

The architecture this is measured against is the one settled while charting
[#139](https://github.com/behindthestack-cc/undersigned-petition/issues/139): **one API call per `machine` slot**,
carrying that block's sibling slots as *context the model reads but does not translate*, with inline
markup tokenized to `{{1}}`-style placeholders and verified token-set-identical on return.

---

## 1. Recommendation in one paragraph

**Claude, called per slot, with the sibling slots in the prompt as read-only context — reached over
Amazon Bedrock's EU inference profile (`eu-central-1` Frankfurt), not the first-party Claude API.**
Three facts drive it: (a) the first-party Claude API has **no EU inference geography at all** — only
`"us"` and `"global"` — while Bedrock EU is a documented, first-class option (§6); (b) DeepL cannot
carry `{{1}}` placeholders natively and its own docs tell you to rewrite them as XML tags, whose
count is **not** guaranteed to survive — DeepL documents tag *duplication* as expected behaviour
(§4), which breaks the exact invariant this design leans on; (c) in the only human-evaluated
into-German direction of WMT25, general-purpose LLMs took the top three places and beat the
professional human reference (§2). DeepL stays worth a **spike**, not a bet — the gap between the
two on register is smaller than the ticket's framing assumes, because DeepL now ships
`custom_instructions` and style rules (§3), and it is the only candidate that is EU-resident by
default with no cloud-partner detour. What the spike must settle is placeholder fidelity, which
neither vendor guarantees in writing.

---

## 2. Quality: DeepL vs LLMs for de/fr

### The independent evidence

[**Findings of the WMT25 General Machine Translation Shared Task**](https://aclanthology.org/2025.wmt-1.22/)
(ACL Anthology, `2025.wmt-1.22`) is the strongest primary source available. 60 systems, human
evaluation by professional annotators using the Error Span Annotation protocol.

Relevant limits of this evidence, stated up front: **WMT25 has no en→de and no French direction
under human evaluation.** The only into-German pair with human eval is Czech→German; English→German
existed only in an automatic-metrics-only multilingual subtrack. And **DeepL is not named** — WMT
anonymises the three commercial online services as `ONLINE-{B,G,W}`, so no DeepL-specific claim can
be made from it.

Czech→German, human ESA scores (higher is better), top of table:

| Rank | System | Human |
|---|---|---|
| 1 | Gemini-2.5-Pro | 90.7 |
| 2–4 | GPT-4.1 | 89.5 |
| 2–4 | Claude-4 | 88.8 |
| 2–6 | DeepSeek-V3 | 88.1 |
| 4–8 | Mistral-Medium | 87.0 |
| **9–12** | **Human (professional reference)** | **82.8** |

Three general-purpose LLMs, none of them translation-specific, above the professional human
reference into German; no `ONLINE-*` commercial MT system reached the human-evaluated table for this
pair at all. Where `ONLINE-B` does appear in other pairs it lands mid-table (En→Estonian rank 7–8,
En→Egyptian Arabic rank 12–16). That is real support for "LLM translation reads better", and it is
independent of any vendor.

The paper also names the failure mode that most concerns us. Table 4 measures how often each LLM
managed to translate a whole document in one shot while preserving paragraph breaks:

> "As shown in Table 4 in column Doc-lvl, one of the key limitations of current LLMs is failure to
> translate a document at once. This is caused by their window size or a failure to keep paragraph
> breaks."

Claude-4 managed 67.5%; GPT-4.1 97.1%; Gemini-2.5-Pro 95.1%. **This is an argument for the per-slot
call granularity already settled in #139, not against it.** Handing an LLM a whole block document
and trusting the structure to come back intact is the thing WMT measured and found flaky. One call
per slot removes the failure mode by construction.

### The vendor evidence

[DeepL's quality page](https://www.deepl.com/en/quality) (March 2026) reports blind evaluations by
professional native-speaking linguists — 48,000 evaluations, 80 test groups, 16 language pairs —
claiming DeepL "won 94% (75 out of 80) of all head-to-head test groups", including 16 of 16 pairs
against GPT-5.2 and 16 of 16 against Google Translate, with Claude Opus 4.6 among the systems
tested. This is **vendor-run and vendor-scored**, and DeepL itself attaches the caveat that
"competitors were not all evaluated in the same blind-test round" and that "win rates across
competitors from different rounds should not be directly compared."

Anthropic publishes no translation benchmark. There is no vendor-neutral, published, human-evaluated
en→de/en→fr comparison of DeepL against current Claude models. **Mark this evidence thin.** WMT25
and DeepL's own page point in opposite directions and neither tests the exact question.

### On the ticket's framing

- "*LLM translation reads better because it understands context and register*" — **supported but not
  proven for this pair.** WMT25 supports it into German for Czech source; register specifically is
  untested anywhere primary.
- "*DeepL beats Google but still disappoints*" — **DeepL-over-Google is DeepL's own claim**; the
  independent read (WMT25) is that both categories of dedicated MT sit below current LLMs.
- "*DeepL may be cheaper*" — **probably true per unit but the margin is small at this volume**, and
  DeepL's real per-character rate could not be verified (§5). At petition scale the whole decision is
  worth single-digit euros a month either way; cost should not decide this.

---

## 3. Context handling

### DeepL

`context` is a first-class, documented, non-experimental parameter of `POST /v2/translate`
([API reference](https://developers.deepl.com/api-reference/translate/request-translation)):

> "Additional context that can influence a translation but is not translated itself. Characters
> included in the `context` parameter will not be counted toward billing."

- **Size limit:** none stated for `context` itself; the whole request body caps at **128 KiB**
  ([Usage and limits](https://developers.deepl.com/docs/resources/usage-limits)).
- **Not billed.** Sibling-slot context is free on DeepL. That is a genuine architectural fit.
- **Purpose is narrow.** DeepL's
  [context guide](https://developers.deepl.com/docs/learning-how-tos/examples-and-guides/how-to-use-context-parameter)
  carries an explicit warning: *"Many users try to use `context` like ChatGPT system prompts. This
  does not work reliably."* It is documented for disambiguating words, resolving grammatical
  gender/number/case, and improving short snippets such as headlines — which **is exactly the
  five-word-heading problem** #139 worried about. It is **not** for tone, register, or translation
  rules.

Also load-bearing: batching several slots into one request's `text` array does **not** give them
shared context —

> "Each text in the array is translated independently — texts do not share context with each other."

So per-slot calls plus `context` is not a workaround on DeepL; it is the documented mechanism.

**Register does have a home on DeepL, just not in `context`:**
[`custom_instructions`](https://developers.deepl.com/docs/customize/custom-instructions) — up to 10
natural-language instructions per request, 300 chars each, target language must be one of
`de, en, es, fr, it, ja, ko, zh` (both our targets qualify) — plus stored
[style rules](https://developers.deepl.com/docs/customize/using-style-rules) (`style_id`, **Pro API
subscribers only**) and `formality` (`prefer_more`/`prefer_less`, relevant for de/fr Sie/vous). The
docs warn that custom instructions are applied "sentence by sentence and passage by passage… not as
an editing pass over the finished document", so whole-text directives misbehave — but per-slot calls
are already passage-shaped, so that limitation costs us nothing.

**This materially weakens "DeepL can't do register."** It could not in 2023; it has a documented
parameter for it now.

### Claude

Context is the system prompt and the user turn — unbounded relative to our needs (1M context window
on Opus 5 / Sonnet 5), fully documented, and it accepts arbitrary instruction, not just
disambiguation. The relevant mechanic for a per-slot design is **prompt caching**: the stable prefix
(system prompt + glossary + the block's sibling-slot context) can be cached and re-read at 10% of
input price across every slot in the same block, and — separately — cache reads **do not count
toward the ITPM rate limit**
([rate limits](https://platform.claude.com/docs/en/api/rate-limits)). A document with 30 slots pays
for the shared context roughly once, not thirty times. Minimum cacheable prefix is ~1024 tokens, so
this only kicks in for blocks with substantial sibling context — a short block won't cache.

Note the asymmetry: DeepL's context is **free**; Claude's is **cheap-after-the-first-call**. DeepL
wins this line item outright.

---

## 4. Placeholder / tag integrity — the decisive section

The design requires: send `Sign {{1}}here{{2}} now`, get back something whose token set is
**identical** to what was sent. Neither vendor guarantees this. They fail differently.

### DeepL: `{{1}}` is not supported, and the documented workaround has a documented hole

DeepL's own guide,
[Mustache placeholder tags](https://developers.deepl.com/docs/learning-how-tos/examples-and-guides/placeholder-tags),
is unambiguous:

> "the DeepL API does not recognize Mustache tags and does not have a built-in parameter that can be
> used to exclude them from translation."

The prescribed workaround is exactly the pre/post-processing dance: parse out the placeholders,
substitute unique-ID XML tags, translate with `tag_handling=xml`, parse the result, restore. DeepL
ships a reference implementation in `deepl-python/examples/mustache`. It attaches a quality caveat:

> "the translation engine would not know the context or meaning of a tag (i.e. the engine would not
> know if a tag will populate a name, or an address, or a color, or a numerical value, etc). This
> lack of context might affect the quality of the translation output."

The relevant tag machinery, all on `POST /v2/translate`:

| Parameter | What it does |
|---|---|
| `tag_handling` | `xml` or `html`. "The API extracts the text from the XML structure, translates it, and places the translation back into the structure." |
| `tag_handling_version` | `v2` = improved algorithm. **Accounts that first used tag handling after 2025-12-01 default to v2; all others default to v1.** Under v2, invalid XML returns `Tag handling parsing failed, please check input.` |
| `ignore_tags` | "Comma-separated list of XML tags that indicate text not to be translated." |
| `outline_detection`, `splitting_tags`, `non_splitting_tags` | Control sentence splitting across structure tags. |

Billing bonus: with `tag_handling` set, **markup characters are not billed** — only text outside the
tags counts ([DeepL Help Center, "Usage count and billing in DeepL API", updated
2026-08-20](https://support.deepl.com/hc/en-us/articles/360020685720-Usage-count-and-billing-in-DeepL-API)).

**The hole.** [Translating XML](https://developers.deepl.com/docs/translate/translating-xml) shows a
worked example where a tag pair comes back *more times than it went in*:

> Request: `<par>The firm said it had been </par><par> conducting an internal investigation.</par>`
> Response: `<par>Die Firma sagte, dass sie</par><par> eine interne Untersuchung durchgeführt</par><par> habe</par><par>.</par>`
> "Because the translation of 'had been' moved to another position in the German sentence, the tags
> are duplicated (which is expected here)."

That example uses `non_splitting_tags`, not `ignore_tags`, so it is not proof that an `ignore_tags`
placeholder duplicates. But it establishes that **DeepL's contract is structural preservation, not
count preservation**, and that de word-order movement is precisely the trigger. German is our target
language and verb-final movement is routine.

**Implication for the verification step:** a "returned multiset of tokens equals sent multiset"
check will produce false failures on DeepL. It has to be a **set** comparison plus a separate,
deliberate policy for duplicates (reject? de-duplicate? flag for review?). On an LLM the failure
mode is the opposite — a *dropped* or *rewritten* token — which a set check catches.

### Claude: no guarantee either, but the failure is instructable and checkable

Anthropic publishes **no** documented guarantee that literal strings survive verbatim, and there is
no `ignore_tags` equivalent. What exists instead:

- The instruction channel is the system prompt: "reproduce every `{{n}}` token exactly, same tokens,
  same count, do not translate or renumber them" is a normal, well-supported instruction, unlike
  DeepL where `context` is documented *not* to work that way.
- **Structured outputs** (`output_config.format` with a JSON schema, `strict: true` on tools) can
  force the response shape, though it cannot constrain string *contents*.
- Retry is cheap and stateless — a per-slot call that fails the token check can be re-issued, and at
  slot granularity the blast radius is one string.

**Neither of these was tested empirically.** No API credentials were available in this environment
(no `ANTHROPIC_API_KEY`, no `ant` CLI, no DeepL key), so nothing below the documentation level was
verified. **This is the single biggest open question and it is cheap to close:** ~50 real slots from
the existing petition body, run through both, count token-set violations. See §8.

---

## 5. Glossary / terminology

**DeepL has a real one and it is the strongest thing in DeepL's column.**
[Managing glossaries](https://developers.deepl.com/docs/customize/managing-glossaries) — v3 endpoints:

- A glossary holds one or more **dictionaries**, each a directional source→target map for one
  language pair. `en→de` and `en→fr` are two dictionaries in one glossary; reverse directions need
  their own entries.
- CSV/TSV entries. Max glossary size **10 MiB**; name limited to 1024 UTF-8 bytes.
- Applied per request via `glossary_id` (or `glossary_ids`, max 5). **Requires `source_lang`.**
- The important part for campaign vocabulary: *"During translation, DeepL intelligently flexes
  entries to account for case, gender, tense, and other grammar features when the target language
  has flexion."* German case and French gender agreement are handled — a naïve find-and-replace
  would not be.
- Both de and fr support glossaries
  ([supported languages](https://developers.deepl.com/docs/getting-started/supported-languages)).
- **Caveat that bites data residency:** *"Glossaries and style rules are unique to each of DeepL's
  global data centers and are not shared between them. Clients using regional endpoints can't access
  glossaries or style rules created in the UI at this time."*
  ([Customize overview](https://developers.deepl.com/docs/customize/overview))

DeepL also ships **translation memories** (`translation_memory_id` + `translation_memory_threshold`,
default 75%) — reuse of previously approved translations for matching segments. Given #139's
`edited`/`human` provenance and the approval gate, a TM is a natural fit for "the admin already fixed
this sentence once."

**Claude has no glossary feature.** The equivalent is a term list in the (cached) system prompt.
It works — an LLM applies terminology with morphology correctly by nature — but it is soft: nothing
enforces it, nothing reports a miss, and consistency across a document under per-slot calls rests on
every call seeing the same cached term list. That is achievable and cheap, but it is a convention we
build and maintain, not a feature we buy.

**Verdict on this axis: DeepL wins, clearly.** If campaign-vocabulary consistency turns out to
matter more than prose fluency, that flips the whole recommendation.

---

## 6. API shape, auth, limits, residency

### DeepL

| | |
|---|---|
| Endpoint | `POST https://api.deepl.com/v2/translate` (Pro) / `https://api-free.deepl.com` (Free) |
| Auth | `Authorization: DeepL-Auth-Key <key>` |
| Request cap | **128 KiB** body, 16 KiB headers |
| Rate limits | **Not published as a number.** [Error handling](https://developers.deepl.com/docs/best-practices/error-handling): HTTP 429 on "many API requests in a short period", exponential backoff recommended; *"The service dynamically adjusts to the load on the system."* HTTP **456** = quota exceeded (Free monthly cap, or Pro Cost Control limit hit). |
| Character counting | Source text, **Unicode code points**; whitespace counts; markup does not when `tag_handling` is set; `context` does not. Same-language src/tgt still bills. |
| Model selection | `model_type`: `latency_optimized` (default), `quality_optimized`, `prefer_quality_optimized`. Response echoes `model_type_used`. *"As of December 2025, all source and target languages are supported by next-gen models."* |
| de/fr | `DE` (`DE-DE`, `DE-CH`), `FR` (`FR-FR`, `FR-CA`), both directions, both with glossary + tag handling + style rules. `formality` supported. |
| **Data residency** | **EU is the default.** [Regional API endpoints](https://developers.deepl.com/docs/getting-started/regional-endpoints): `api.deepl.com` = **European Union (default)**; `api-us.deepl.com` and `api-jp.deepl.com` are the opt-ins, and *"Regional endpoints are only available to customers who have signed a regional deployment addendum."* |
| Retention | Growth/Pro plans: *"Maximum data security (your texts are deleted immediately after the translation or improvement)"* ([DeepL API plans](https://support.deepl.com/hc/en-us/articles/360021200939-DeepL-API-plans), updated 2026-08-19). [Data security page](https://www.deepl.com/en/pro-data-security): *"Texts are never stored or used for model training without your consent"*; *"DeepL adheres to the GDPR."* |

DeepL is a German company whose API's default endpoint is the EU one. **On the residency axis it is
the cleanest option available and needs no architecture around it.**

### Claude

| | |
|---|---|
| Endpoint | `POST https://api.anthropic.com/v1/messages` |
| Auth | `x-api-key` + `anthropic-version: 2023-06-01`; OAuth via `ant auth login` also supported |
| Rate limits (Start tier, Claude Opus 5) | 1,000 RPM / 2,000,000 ITPM / 400,000 OTPM. Sonnet 5 and Haiku 4.5 identical at this tier. Cache **reads** don't count toward ITPM. |
| Spend cap | Start tier $500/mo, Build $1,000, Scale $200,000 — 429 with `error_code: enforced_spend_limit_reached` when hit |
| Retention | Prompts/outputs not retained by default; ZDR available on request. **Claude Fable 5 / Mythos 5 require 30-day retention and are not ZDR-eligible** — do not pick those models here. |
| **Data residency** | **No EU option on the first-party API.** [Data residency](https://platform.claude.com/docs/en/manage-claude/data-residency) — "Current limitations: … **Inference geo: Only `"us"` and `"global"` are available. Workspace geo: Only `"us"` is currently available.**" |

**This is the constraint that shapes the answer.** `CONTEXT.md` commits to EU data residency (VPS,
SES region, Litestream bucket). Calling `api.anthropic.com` means inference in the US or "any
available geography". The routes that restore EU residency:

- **Amazon Bedrock, EU inference profile** — `eu-central-1` Frankfurt, `eu-west-1` Ireland,
  `eu-west-3` Paris, `eu-north-1` Stockholm and others all carry `Global, EU` endpoint types
  ([Claude in Amazon Bedrock](https://platform.claude.com/docs/en/build-with-claude/claude-in-amazon-bedrock)).
  Regional endpoints carry a **10% pricing premium**. Data handling is governed by AWS, not
  Anthropic — the cloud provider is the data processor. **This project is already on AWS for SES
  (EU region), so this adds a region and an IAM role, not a new vendor relationship.** Default quota
  2M input TPM.
- **Google Cloud Vertex AI, `eu` multi-region** — `https://aiplatform.eu.rep.googleapis.com`, also a
  10% premium. New vendor; no reason to prefer it here.

Third-party check: **Mistral** (Paris-headquartered) is the other EU-native LLM worth a line.
Published API prices (mistral.ai/pricing/api, USD/MTok): Mistral Large 3 $0.5 in / $1.5 out;
Medium 3.5 $1.5 / $7.5; Small 4 $0.15 / $0.6. Mistral-Medium placed 4–8 in WMT25 Czech→German
(87.0) — respectable, below Claude-4. Mistral's specific EU-residency guarantees for La Plateforme
**could not be verified** (the deployment overview URL 404'd). Worth a look only if Bedrock EU turns
out to be unacceptable.

---

## 7. Cost

### Claude, per petition body

Working assumption: a petition body of ~4,000 source characters ≈ 1,000 tokens, split across ~25
slots, two target languages. Per slot: a cached system prompt + glossary + sibling context
(~600 tokens, cached), plus the slot itself, out roughly the same size as in.

Very roughly, per language, per full document, on **Claude Sonnet 5** ($2/MTok in, $10/MTok out,
[pricing](https://platform.claude.com/docs/en/about-claude/pricing)): ~25 × (600 cached-read tokens
@ $0.20/MTok + ~100 fresh in @ $2 + ~120 out @ $10) ≈ **$0.04**. On **Claude Opus 5** ($5/$25) the
same document is ≈ **$0.10**. Add 10% for the Bedrock EU regional premium. Both languages, both
document types, plus re-translations: **cents per document; a euro or two a month at this site's
publishing rate.** The Batch API halves it again if the queue can tolerate async, which — given the
approval gate means nothing publishes immediately anyway — it plainly can.

### DeepL, per petition body

4,000 characters × 2 languages = 8,000 billed characters (context free, markup free). Under any
plausible per-character rate that is a rounding error. The **DeepL API Developer** plan is
1,000,000 characters *in total, non-renewing* — which at this volume is roughly **125 full
translations of the petition body into both languages before it runs out**, i.e. plenty for the
build and probably for the first year of operation.

### ⚠ Unverified: DeepL's actual money figures

**DeepL's per-character price could not be verified from a primary source.** deepl.com/pro renders
its pricing table client-side from a JS bundle with no server-side price data; support.deepl.com
sits behind Cloudflare's JS challenge for the pricing article. What *is* verified, from DeepL's own
help centre (updated 2026-08-19/20):

- **API Free** and **API Pro** — *"can no longer be purchased."* Free was 500,000 chars/month; Pro
  was monthly base price + per-character usage.
- **API Developer** — up to **1,000,000 characters in total**, not reset. No speech-to-text.
- **API Growth** — monthly term includes **1M characters + 10h STT**; yearly term includes
  **12M characters + 120h STT**; overage billed per exact character; hard ceiling **50M
  characters/month**. Pay-as-you-go rates are "on the Pricing page."
- **Enterprise API** — custom commitments, contact sales.

Third-party write-ups put Growth at ~$26/month with ~$27.50 per million overage characters. **Those
are blogs, not DeepL, and should not be quoted as fact.** Someone with a DeepL account should read
the real number off the pricing page and correct this section.

The cost conclusion survives the gap: at this site's volume, **both providers cost single-digit
euros per month, and cost cannot decide this.** The ticket's "DeepL may be cheaper" is likely true
per unit and irrelevant in absolute terms.

---

## 8. Hybrid split: false economy

The proposal is DeepL for short/simple slots, an LLM for prose. Against it:

1. **It doubles the integrity surface.** DeepL needs `{{1}}` → XML → `{{1}}` round-tripping with a
   set-not-multiset check that tolerates documented tag duplication; the LLM needs an
   instruction-plus-verify path with a strict multiset check. Two placeholder pipelines, two failure
   modes, two sets of tests, forever.
2. **It splits the terminology story.** A DeepL glossary and an LLM system-prompt term list are
   different artefacts that must be kept in sync by hand, or a heading and the paragraph under it
   disagree on what the campaign calls itself. That is a *worse* consistency outcome than either
   provider alone, which is the opposite of what the hybrid is for.
3. **Short slots are where DeepL's disadvantage is largest, not smallest.** DeepL's own context guide
   names short snippets and headlines as the case needing external context, and the `context`
   parameter is documented as *not* accepting register instruction. A five-word heading needs the
   document's register more than a paragraph does, and register is exactly what `context` will not
   carry.
4. **The saving is nothing.** §7: both are single-digit euros a month. A hybrid trades permanent
   complexity for an amount of money that does not appear on an invoice.
5. **It splits residency.** DeepL is EU-by-default; Claude needs the Bedrock EU detour. Two
   providers means two DPAs, two residency stories, two things to re-verify.

**A hybrid is a false economy here.** The real fork is single-provider: DeepL if terminology
consistency and effortless EU residency dominate; Claude-on-Bedrock-EU if prose quality and
placeholder instructability dominate.

The one hybrid shape that *would* earn its keep is different and cheaper: **one provider for
translation, the other as a reviewer** — e.g. Claude translates, and a second cheap call (Haiku)
checks the returned text against the source for dropped placeholders, untranslated leftovers, and
register drift, feeding the existing approval gate. That is additive, not a fork in the pipeline.

---

## 9. What could not be verified

1. **DeepL's per-character price and Growth plan monthly cost.** Pricing page is client-rendered;
   help centre is Cloudflare-gated. Plan *structure* is verified; the money is not.
2. **DeepL's published request rate limit.** No number exists in DeepL's docs — only "the service
   dynamically adjusts to the load" and a 429 with backoff guidance. For a burst of ~50 per-slot
   calls when an admin hits "translate document", that needs measuring, not reading.
3. **Empirical `{{1}}` fidelity on either provider.** No API credentials in this environment. This is
   the highest-value open item and the cheapest to close.
4. **Whether `ignore_tags` content can duplicate.** DeepL documents tag duplication for
   `non_splitting_tags`; it does not say `ignore_tags` is exempt, and it does not say it duplicates
   either. Needs a test, not a doc.
5. **DeepL vs current Claude on de/fr *campaign register* specifically.** No independent published
   evaluation exists. WMT25 has no French and no en→de human eval; DeepL's own study is vendor-run.
   Any register claim in either direction is opinion until someone reads output.
6. **Mistral's La Plateforme EU-residency guarantees.** Documentation URL 404'd.

### Cheapest experiment that would settle it

Take ~50 real slots from the existing petition body and articles — including at least ten with inline
links tokenized to `{{n}}`, and at least ten headings under six words. Run each through (a) DeepL
`quality_optimized` with `context` = sibling slots, a glossary, and `{{n}}` → `ignore_tags` XML, and
(b) Claude with the same siblings as read-only context. Then count, mechanically: token-set
violations, token-count violations, untranslated leftovers, glossary-term misses. Have one German and
one French reader rank the two blind on register. That is an afternoon and it converts every
"probably" above into a number.

---

## Sources

All fetched 2026-08-21.

**DeepL (primary)**
- [Translate text — API reference](https://developers.deepl.com/api-reference/translate/request-translation)
- [Usage and limits](https://developers.deepl.com/docs/resources/usage-limits)
- [Regional API Endpoints](https://developers.deepl.com/docs/getting-started/regional-endpoints)
- [Understanding Model Types](https://developers.deepl.com/docs/translate/understanding-model-types)
- [How to Use the Context Parameter Effectively](https://developers.deepl.com/docs/learning-how-tos/examples-and-guides/how-to-use-context-parameter)
- [Mustache placeholder tags](https://developers.deepl.com/docs/learning-how-tos/examples-and-guides/placeholder-tags)
- [Translating XML](https://developers.deepl.com/docs/translate/translating-xml)
- [Customize overview](https://developers.deepl.com/docs/customize/overview) · [Managing Glossaries](https://developers.deepl.com/docs/customize/managing-glossaries) · [Using Style Rules](https://developers.deepl.com/docs/customize/using-style-rules) · [Custom instructions](https://developers.deepl.com/docs/customize/custom-instructions)
- [Error handling](https://developers.deepl.com/docs/best-practices/error-handling) · [Supported languages](https://developers.deepl.com/docs/getting-started/supported-languages)
- [DeepL API plans](https://support.deepl.com/hc/en-us/articles/360021200939-DeepL-API-plans) (updated 2026-08-19) · [Usage count and billing in DeepL API](https://support.deepl.com/hc/en-us/articles/360020685720-Usage-count-and-billing-in-DeepL-API) (updated 2026-08-20)
- [Translation quality](https://www.deepl.com/en/quality) (vendor-run study, March 2026) · [Data security](https://www.deepl.com/en/pro-data-security)

**Anthropic (primary)**
- [Pricing](https://platform.claude.com/docs/en/about-claude/pricing) · [Rate limits](https://platform.claude.com/docs/en/api/rate-limits)
- [Data residency](https://platform.claude.com/docs/en/manage-claude/data-residency) · [API and data retention](https://platform.claude.com/docs/en/manage-claude/api-and-data-retention)
- [Claude in Amazon Bedrock](https://platform.claude.com/docs/en/build-with-claude/claude-in-amazon-bedrock) · [Claude on Vertex AI](https://platform.claude.com/docs/en/build-with-claude/claude-on-vertex-ai)

**Independent**
- Kocmi et al., [*Findings of the WMT25 General Machine Translation Shared Task: Time to Stop Evaluating on Easy Test Sets*](https://aclanthology.org/2025.wmt-1.22/), ACL Anthology `2025.wmt-1.22`

**Other vendors**
- Mistral API pricing (mistral.ai/pricing/api)

**Not used as evidence:** third-party pricing blogs, which are the only place a DeepL per-character
figure could be found and are explicitly flagged as unverified in §7.
