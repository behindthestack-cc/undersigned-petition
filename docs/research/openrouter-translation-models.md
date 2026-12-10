# Which OpenRouter model translates campaign prose into de/fr

Research for [#167](https://github.com/behindthestack-cc/undersigned-petition/issues/167). Reports; does not decide.

All figures verified against primary sources on **2026-08-23** unless a claim is explicitly marked
unverified. Model prices and endpoint capabilities on OpenRouter move weekly — re-check before
anyone pins a slug in code.

**This supersedes [#145](https://github.com/behindthestack-cc/undersigned-petition/issues/145)'s Bedrock / EU-residency
conclusion.** The provider is OpenRouter, and residency does not bind this flow because the
translator only ever sees the already-public **Published Copy** — never Supporter PII. What survives
from #145 is its *method* (primary sources, vendor claims separated from independent evaluation) and
its WMT25 evidence, cited here as inherited.

The architecture this is measured against is the one settled in
[#139](https://github.com/behindthestack-cc/undersigned-petition/issues/139) and
[#146](https://github.com/behindthestack-cc/undersigned-petition/issues/146): **one structured whole-document call**
per (entity, Locale) — an array of `{id, text}` out, the same array back, validated by set-identity
on the returned ids — with inline markup tokenized to `{{1}}…{{/1}}` placeholders, a supplied
glossary, a fixed formal register (*Sie* / *vous*), and no reasoning. Requests are **pinned**
(`provider.order` + `allow_fallbacks: false`) and run asynchronously on the `translation_jobs` queue.

---

## 1. Recommendation in one paragraph

**Default: `google/gemini-3.1-flash-lite`, pinned to the `google-vertex/global` endpoint (or
`google-vertex/global/flex` at half price, which the async queue can absorb), with
`reasoning: {effort: "minimal"}`, `response_format` `json_schema` + `strict: true`, and
`provider: {order: [...], allow_fallbacks: false, require_parameters: true}`.** The framing
correction in the ticket is right: this is a small-model task, and the evidence says so. On the only
*independent, published, human-adjacent* English→German comparison I could find, a **24B open-weight
model beat GPT-5.2** and sat within 1.2 COMET-22 of DeepL (§3) — translation *quality* is simply not
where light models fail. Where they do fail is **constraint composition**: IFMTBench, the only
benchmark that measures the exact shape of our call (glossary + placeholder layout + register, all
at once), shows instruction-following collapsing far faster with size than translation quality does
— Qwen3.5 goes 40.92 → 82.48 single-constraint across its 0.8B→27B ladder while its translation
score moves 70.21 → 80.16, and under multi-constraint composition the 0.8B model scores **7.46**
(§4). So the risk to design against is not "will it read badly in German", it is "will the glossary
term, the *Sie* register and the `{{1}}` token all survive the same call". Flash-Lite is the cheapest
tier where every gate we need is satisfied on a pinnable endpoint — strict structured outputs on
every one of its endpoints, prompt caching at 0.1× with a 1,024-token minimum prefix, a 1M context so
whole-document granularity is never context-bound, and reasoning that can be turned down rather than
being mandatory. Three things get spiked against it (§8): **`tencent/hy-mt2-7b`** — the only
translation-specialised family OpenRouter serves at all — for whether specialisation beats a
generalist here; **`mistralai/mistral-small-3.2-24b-instruct`** for cheapest-open-weight and because
it is the one candidate with a published independent en→de number; and **`anthropic/claude-haiku-4.5`**
as the instruction-following ceiling inside the cheap tier. Cost decides nothing: every option in
this document lands the whole system in **cents per month** (§7).

---

## 2. What OpenRouter actually serves

Verified by reading OpenRouter's own model catalogue API,
`GET https://openrouter.ai/api/v1/models` (**422 models**, fetched 2026-08-23), and each candidate's
per-endpoint record at `GET /api/v1/models/{id}/endpoints`, which is the same data the public model
pages render.

### Translation-specialised models: there is exactly one family

Searching every model `id`, `name` and `description` in the catalogue for "translat" returns
**four** hits, of which three are translation models and one is a speech model
(`mistralai/voxtral-small-24b-2507`):

| Model | Params | OpenRouter description |
|---|---|---|
| [`tencent/hy-mt2-1.8b`](https://openrouter.ai/tencent/hy-mt2-1.8b) | 1.8B dense | "a compact 1.8B-parameter translation model from Tencent … 33 language pairs" |
| [`tencent/hy-mt2-7b`](https://openrouter.ai/tencent/hy-mt2-7b) | 7B dense | "a 7B-parameter translation model from Tencent" |
| [`tencent/hy-mt2-30b-a3b`](https://openrouter.ai/tencent/hy-mt2-30b-a3b) | 30B MoE, 3B active | "Tencent's flagship translation model in the Hy-MT2 family" |

All three carry the same description of the supported workflows: *"structured, delimiter-based,
contextual, glossary-based, and style-guided translation."* That is, on paper, a description of this
project's exact call.

**The translation-specialised models one might expect are not on OpenRouter.** Searching the
catalogue for `tower`, `aya`, `eurollm`, `madlad`, `translategemma`, `nllb` returns **zero** models.
Unbabel's TowerInstruct, Cohere's Aya Expanse, Google's TranslateGemma, EuroLLM and MADLAD-400 all
appear in the academic literature below as strong en→de systems, and **none of them can be reached
through OpenRouter**. If a translation-specialised model is wanted, Hy-MT2 is the only option
without adding a second provider — which the ticket has ruled out.

### German and French are supported by Hy-MT2

The [Hy-MT2 GitHub repository](https://github.com/Tencent-Hunyuan/Hy-MT2) lists the 33 languages
verbatim: *"Chinese, English, French, Portuguese, Spanish, Japanese, Turkish, Russian, Arabic,
Korean, Thai, Italian, German, Vietnamese, …"* — both target Locales are in scope. The prompt
formats the repo documents map onto our design almost one-to-one:

> Terminology: *"Reference the following translations: `{text}` translates to `{text}` … Translate the
> following text into `{target_lang}`."*
> Style: *"Please translate the following text into `{target_lang}`. Note that the translation style
> must strictly conform to [`{target_style}`]"*

and the [technical report](https://arxiv.org/html/2605.22064v1) (arXiv 2605.22064) documents
constraint types including:

> **Structured Data**: "You MUST preserve the original data structure, nesting, hierarchy, and
> indentation exactly as they are" and "NEVER translate or alter code tags, keys, properties, object
> names, or variable placeholders"
> **Delimiters**: "You must retain the exact same number of delimiters in the translation. Strictly
> do not omit, escape, or translate these symbols"

That is the closest thing to a vendor commitment on placeholder fidelity anywhere in this research.
It is a *prompt template*, not a guarantee.

---

## 3. Do small models lose anything on en→de and en→fr?

### The honest headline

**Nobody has published an independent evaluation of the specific light models this project would
actually use — Gemini Flash-Lite, GPT-5 nano/mini, Claude Haiku 4.5 — on English→German or
English→French campaign prose.** Not one. What exists is (a) one independent academic study covering
en→de with open-weight models in a *medical* domain, (b) an author-run benchmark from Tencent, and
(c) WMT25, which as #145 established has **no en→de and no French direction under human evaluation
at all**. Everything below is read against that limit.

### Independent: open-weight models on en→de (Balashov et al., 2026)

[*Translation Analytics for Freelancers II: Benchmarking Local LLMs for Confidential Translation
Workflows*](https://arxiv.org/html/2605.31452v1) (arXiv 2605.31452), University of Georgia, NSF
Grant SES-2336713, one author an ATA-certified professional translator. Document-level COMET-22,
test corpus **1,143 sentences** of the Paralysis Resource Guide International (medical domain).
English→German:

| System | COMET-22 |
|---|---|
| DeepL (auto) | 90.07 |
| Google Translate | 89.51 |
| **Mistral Small 3.2-24B** | **88.91** |
| GPT-5.2 | 88.75 |
| NeuralDesktop 2.1.0 (medical) | 88.68 |
| TranslateGemma-27B | 88.31 |
| Aya Expanse-32B | 88.18 |
| Gemma3-27B | 88.05 |
| GPT-OSS-20B (T=1.0) | 88.01 |
| Qwen3-32B (T=0.6) | 87.31 |
| **Llama3.1-8B** | **86.23** |
| Qwen2.5-32B | 85.75 |
| DeepSeek-R1-32B (T=0.8) | 84.30 |

The authors state *"most of the pairwise score differences are statistically significant at the
p<0.05 level."*

Three things this does and does not say:

- **It does say** that a 24B open model at **$0.075 / $0.20 per MTok** on OpenRouter outscored
  GPT-5.2 on en→de, and that the whole 20B–32B band clusters within ~1 COMET-22 point of a
  commercial MT system. Small models are not the quality problem.
- **It does say** that genuinely small matters: Llama3.1-**8B** is 2.7 points below the 24B leader,
  the largest gap in the table below the reasoning-model failures.
- **It does not** cover French, does not cover any closed light model (no Flash, no Haiku, no nano),
  is a single 1,143-sentence medical chapter, and uses an automatic metric rather than human
  judgement. **Mark it thin, and mark the domain wrong for us.** Campaign prose is persuasive
  register, not clinical exposition.

The paper also names a failure mode worth carrying into the design: reasoning models produced
*"infinite reasoning loops"* at temperature 0.0, with *"gpt-oss-20b … by far the most affected,
producing 99 failed lines."* This is one of two reasons §5 rejects models with **mandatory** reasoning.

### Vendor/author-run: Hy-MT2's own report

The [Hy-MT2 technical report](https://arxiv.org/html/2605.22064v1) is written by the Tencent Hunyuan
team and evaluates its own models. Aggregate EN⇔XX scores (XCOMET-XXL / CometKiwi / GEMBA):

| System | XCOMET-XXL | CometKiwi | GEMBA |
|---|---|---|---|
| Hy-MT2-7B | 62.05 | 43.60 | 68.93 |
| Hy-MT2-30B-A3B | 62.44 | 42.37 | 69.43 |
| Gemini 3.1 Pro | 61.11 | **53.50** | **79.70** |
| DeepSeek-V4-Pro | 55.61 | 51.47 | 66.02 |

Hy-MT2 wins on the reference-based metric and **loses badly on both the reference-free and the
LLM-judge metric** to a general-purpose flagship. The report gives **no en→de or en→fr breakdown** —
"EN⇔XX" aggregates across 33 languages including low-resource ones, where a translation-specialised
model has the most to gain and we have nothing to gain. **This is vendor evidence about a language
mix that is not ours.** It is a reason to spike Hy-MT2, not a reason to pick it.

### WMT25 (inherited from #145, verified 2026-08-21)

WMT25's human-evaluated table has no en→de and no French pair; the only into-German human eval is
Czech→German, where general-purpose LLMs took the top three places and beat the professional human
reference. That finding survives here and supports "general-purpose LLM translation reads well into
German" — it says nothing about *small* general-purpose LLMs, because WMT25's table is entirely
flagships, which is precisely the framing error this ticket exists to correct.

### English→French

**No usable independent evidence was found.** Searching for published en→fr LLM translation
evaluations returns marketing scoreboards and vendor blogs, not primary evaluation. The only primary
source that touches French at all is IFMTBench (§4), which covers French as an *instruction* and
content language for constraint-following but publishes no en→fr translation-quality figure.
**Treat every en→fr claim in this document as an extrapolation from en→de.** Both are high-resource
Western European languages with abundant training data, so the extrapolation is reasonable; it is
still an extrapolation, and the spike should test both directions rather than assume one transfers.

---

## 4. Instruction-following on literal placeholders — the decisive section

The design sends tokenized text and requires the token set to return intact, *at the same time as* a
glossary constraint and a register constraint. There is exactly one benchmark that measures this
composition, and it is the most important source in this document.

### IFMTBench

[*IFMTBench: A Comprehensive Benchmark for Multilingual Translation Instruction
Following*](https://arxiv.org/html/2605.28218) (arXiv 2605.28218). **7,344 human-aligned samples**
(4,506 single-constraint, 2,838 multi-constraint) covering *"Chinese, English, German, French,
Japanese, Korean, and Spanish"* — both our target Locales are in it.

Seven constraint dimensions, in three groups, with our design's needs mapped on:

| IFMTBench dimension | Our design's use |
|---|---|
| **Glossary** (gating) | campaign vocabulary term list |
| **Context** (continuous) | sibling slots / document context |
| **Structured-data** | the `[{id, text}, …]` array coming back intact |
| **Layout** — *"separator and placeholder preservation"* | `{{1}}…{{/1}}` token fidelity |
| **Code-keep** / **Code-tag** | (not used) |
| **Style** — *"formality level and tone alignment"* | *Sie* / *vous* |

Crucially, the checks are mechanical, not vibes: *"Layout, code-keep, and code-tag constraints use
string-level verifiers that ensure protected separators, inline code spans, and code-tag markers are
preserved verbatim"*, and structured data is checked by *"a dedicated parser to verify JSON, HTML,
CSV, or Markdown well-formedness, then compare the topology."* **That verifier design is a ready-made
specification for the follow-on spike** (§9).

### The finding that decides the shortlist

> "Instruction following ability scales much more sharply with model size than translation quality
> does, and the gap is amplified by an order of magnitude under multi-constraint composition."

Quantified on the Qwen3.5 ladder:

> "the single-constraint IF_Score rises monotonically from 40.92 (0.8B) to 82.48 (27B) … while
> xCOMET-XXL rises from 70.21 to 80.16 between 0.8B and 4B (a 10-point gain … while IF_Score jumps
> from 40.92 to 72.58)."

Full Table 1 (S = single constraint, M = multi-constraint; IF = instruction-following score,
xC = xCOMET-XXL):

| Model | S-IF | S-xC | M-IF | M-xC |
|---|---|---|---|---|
| Gemini 3.1 Pro | **91.95** | 83.31 | **84.53** | 69.65 |
| Hy-MT2 30B-A3B | 91.94 | **85.55** | 75.80 | **74.79** |
| Hy-MT2 7B | 89.73 | 84.29 | 72.67 | 72.76 |
| gemma4 31B | 84.00 | 83.56 | 72.64 | 69.50 |
| gemma4 A4B | 83.17 | 83.30 | 73.89 | 69.61 |
| Qwen3.5 27B | 82.48 | 82.64 | 78.81 | 69.29 |
| Qwen3.6 A3B | 77.95 | 82.56 | 71.43 | 68.91 |
| Hy-MT2 1.8B | 76.76 | 80.74 | 57.61 | 67.80 |
| Qwen3.5 A3B | 76.46 | 81.74 | 70.32 | 68.48 |
| Qwen3.5 9B | 75.59 | 80.80 | 64.28 | 67.62 |
| gemma4 E4B | 74.64 | 82.26 | 69.25 | 67.77 |
| Qwen3.5 4B | 72.58 | 80.16 | 57.23 | 66.44 |
| gemma4 E2B | 63.71 | 80.22 | 50.72 | 66.92 |
| Qwen3.5 2B | 54.77 | 75.77 | 24.60 | 61.83 |
| Qwen3.5 0.8B | 40.92 | 70.21 | **7.46** | 52.74 |

### Read this carefully — placeholders alone are *not* the risk

Per-dimension (Figure 4):

> "Layout and code-keep constraints are near-saturated (most models >0.90)" while "glossary,
> code-tag, and context exhibit much wider cross-model spreads (0.71, 0.66, 0.38)."
> "Glossary adherence and structured-format preservation dominate the difficulty gradient, while
> layout and code-keep constraints remain near-saturated."

And under composition:

> "the structure dimension drops from above 0.94 to between 0.55 and 0.72 — even Gemini 3.1 Pro is
> capped at 0.72."

**This overturns the intuition in the ticket.** Preserving `{{1}}` *by itself* is near-solved, even
for small models. What breaks is holding placeholders, a glossary and a register **in the same
response** — and it breaks for flagships too. Two consequences for the design:

1. **The `{{n}}` set-identity check is not paranoia removal, it is the cheap half.** The expensive,
   unguarded failure is the **glossary term silently not applied** and the **register drifting to
   *du* / *tu***, neither of which any structural check catches. That belongs in the spike's metric
   set and, plausibly, in the Admin's review UI.
2. **Structured-output strictness is doing real work.** IFMTBench's structured-data dimension drops
   to 0.55–0.72 under composition when the model is merely *asked* for a shape. Enforcing the shape
   with `response_format` + `strict: true` at the endpoint removes that dimension from the model's
   burden entirely, which is an argument for treating strict structured-output support as a **hard
   gate** on candidate selection rather than a nice-to-have.

### Provenance caveat, stated plainly

IFMTBench's authors are *"Mingrui Sun, Mao Zheng, Zheng Li … Mingyang Song"* of the **Large Language
Model Department, Tencent** — the same organisation that ships Hy-MT2, which appears in the table.
This is **not an independent benchmark**. Two things partly offset that: the LLM judge is an
*external* open-weight model (`gpt-oss-120b`), and the headline result is **self-penalising** —
Google's Gemini 3.1 Pro beats every Tencent model on the primary metric, single and multi. A vendor
benchmark whose top line is a competitor is more trustworthy than one whose top line is not. It is
still Tencent's benchmark, its ladders are Qwen/Gemma/Hy-MT2, and **it contains no Gemini Flash, no
GPT, no Claude, and no Mistral at all** — so it cannot rank our actual shortlist. It establishes a
*shape* (size → constraint composition), not a ranking.

---

## 5. Per-candidate capability facts

All from `GET https://openrouter.ai/api/v1/models/{id}/endpoints`, **2026-08-23**. Prices are USD per
million tokens. `SO` = the endpoint advertises `structured_outputs` (not merely `response_format`).
"Pinnable" = the provider slug to put in `provider.order` with `allow_fallbacks: false`.

OpenRouter's own warning is the reason this table is per-endpoint:

> "Support is determined per endpoint, not just per model: the same model may be served by multiple
> providers, and only some of those providers may support structured outputs."
> — [Structured outputs](https://openrouter.ai/docs/features/structured-outputs)

### Light / cheap tier

| Model | Pinnable endpoint | Ctx | SO | In | Out | Cache read | Reasoning |
|---|---|---|---|---|---|---|---|
| `google/gemini-3.1-flash-lite` | `google-vertex/global` | 1,048,576 | ✅ | 0.25 | 1.50 | 0.025 (0.1×) | optional, default `minimal` |
| ″ (flex tier) | `google-vertex/global/flex` | 1,048,576 | ✅ | 0.125 | 0.75 | 0.0125 | ″ |
| `google/gemini-2.5-flash-lite` | `google-vertex/eu` | 1,048,576 | ✅ | 0.10 | 0.40 | 0.01 | optional |
| `google/gemini-2.5-flash` | `google-vertex/eu` | 1,048,576 | ✅ | 0.30 | 2.50 | 0.03 | optional |
| `google/gemini-3.7-flash` | `google-vertex/global` | 1,048,576 | ✅ | 0.375 | 1.875 | 0.0375 | **mandatory** |
| `openai/gpt-5-nano` | `azure/swedencentral` | 400,000 | ✅ | 0.055 | 0.44 | 0.011 | **mandatory**, effort `minimal` available |
| `openai/gpt-5.4-nano` | `azure` | 400,000 | ✅ | 0.20 | 1.25 | 0.02 | (see note) |
| `openai/gpt-5.4-mini` | `openai` | 400,000 | ✅ | 0.75 | 4.50 | 0.075 | — |
| `anthropic/claude-haiku-4.5` | `anthropic` | 200,000 | ✅ | 1.00 | 5.00 | 0.10 (0.1×) | optional |
| `mistralai/mistral-small-3.2-24b-instruct` | `deepinfra/fp8` | 128,000 | ✅ | 0.075 | 0.20 | none | none |
| `mistralai/mistral-small-2603` | `mistral` | 262,144 | ✅ | 0.15 | 0.60 | 0.015 | — |
| `mistralai/ministral-14b-2512` | `mistral` | 262,144 | ✅ | 0.20 | 0.20 | 0.02 | — |
| `google/gemma-4-31b-it` | `open-inference/bf16` | 262,144 | ✅ | 0.08 | 0.35 | 0.01 | — |
| `qwen/qwen3.7-flash` | `alibaba` | 1,000,000 | ❌ | 0.03 | 0.13 | 0.006 | optional |
| `deepseek/deepseek-v4-flash` | `streamlake/fp8` | 1,024,000 | ✅ | 0.0517 | 0.1033 | 0.0103 | — |

### Translation-specialised tier

| Model | Pinnable endpoint | Ctx | Max out | SO | In | Out | Cache |
|---|---|---|---|---|---|---|---|
| `tencent/hy-mt2-30b-a3b` | `tencent/fp8` | **8,192** | 4,096 | ✅ | 0.074 | 0.295 | **none** |
| `tencent/hy-mt2-7b` | `tencent/fp8` | **8,192** | 4,096 | ✅ | 0.074 | 0.295 | **none** |
| `tencent/hy-mt2-1.8b` | `tencent/fp8` | **8,192** | 4,096 | **❌** | 0.044 | 0.177 | **none** |

### Quality ceiling (bracket only)

| Model | Pinnable endpoint | Ctx | SO | In | Out | Cache read |
|---|---|---|---|---|---|---|
| `anthropic/claude-sonnet-5` | `anthropic` | 1,000,000 | ✅ | 2.00 | 10.00 | 0.20 |
| `google/gemini-3.1-pro-preview` | `google-vertex/global` | 1,048,576 | ✅ | 2.00 | 12.00 | 0.20 |

### The per-endpoint traps, named

These are the reason the ticket asked for endpoint-level checking, and every one of them is real:

- **`anthropic/claude-haiku-4.5` loses structured outputs on Vertex.** The `anthropic`,
  `azure/global`, `amazon-bedrock/global`, `amazon-bedrock/us` and `amazon-bedrock/eu-west-1`
  endpoints all advertise `structured_outputs`. The three **`google-vertex/*` endpoints
  (`global`, `us-east5`, `europe`) advertise neither `structured_outputs` nor `response_format`.**
  Same model, same price, different contract. `anthropic/claude-sonnet-5` has the identical split.
- **`qwen/qwen3.7-flash` has `response_format` but not `structured_outputs`** on its only endpoint
  (`alibaba`). At $0.03/$0.13 it is the cheapest thing in the catalogue that could plausibly do this
  job, and it **cannot take a strict schema**. Ruled out by the §4 gate, not by quality.
- **`deepseek/deepseek-v4-flash` is served by 17 endpoints and they disagree.** `streamlake/fp8`,
  `baidu/fp8`, `deepinfra/fp8`, `digitalocean`, `alibaba/fp8`, `atlas-cloud/fp4`, `coreweave/fp8`,
  `parasail/fp8` support structured outputs; `gmicloud/fp8`, `sail-research/fp4`, `siliconflow/fp8`,
  `novita/fp8` and `azure/us` **do not**. They also range across fp4/fp8/unknown quantization at
  near-identical prices. Routing this model without `order` + `allow_fallbacks: false` +
  `require_parameters: true` is a coin flip on both schema support and precision.
- **`google/gemma-4-31b-it` is the same story** — `together`, `sambanova` and `deepinfra/ultra` lack
  structured outputs while eleven other endpoints have it.
- **`tencent/hy-mt2-1.8b` supports neither `response_format` nor `structured_outputs`** while its 7B
  and 30B siblings support both. The cheapest translation-specialised model on OpenRouter cannot
  participate in a structured whole-document call at all.
- **Mandatory reasoning is a real cost and a real risk.** `google/gemini-3.7-flash` reports
  `reasoning: {mandatory: true, default_effort: "medium"}` and `openai/gpt-5-nano` reports
  `{mandatory: true, default_effort: "medium"}` — thinking tokens bill at the *output* rate on a task
  the ticket correctly describes as needing no reasoning, and Balashov et al. observed reasoning
  models looping to timeout at low temperature. `gemini-3.1-flash-lite`, `gemini-2.5-flash-lite`,
  `claude-haiku-4.5`, `mistral-small-3.2` and the Hy-MT2 family are all either optional-reasoning or
  non-reasoning. **This alone demotes `gemini-3.7-flash` from default to also-ran.**
- **Endpoint health is exposed and non-zero.** `openai/gpt-5.4-nano`'s two `openai` endpoints report
  `status: -5` (its `azure` endpoints report `0`); `mistralai/mistral-small-2603`'s `mistral/zdr`
  endpoint reports `-5`; `qwen/qwen3.5-9b`'s `deepinfra/bf16` reports `-2`. Pinning with
  `allow_fallbacks: false` means pinning to a **specific** endpoint's health. OpenRouter's docs do
  not define the numeric status scale — **unverified**, see §10.
- **Service-tier slugs need explicit opt-in.** Per
  [provider routing](https://openrouter.ai/docs/features/provider-routing): *"service tier endpoints
  (e.g. `openai/priority`, `google-vertex/flex`) are **not** matched by base slugs — they require
  explicit opt-in via the `service_tier` parameter or a tier-suffixed slug."* The flex tier is
  exactly half price on Google and OpenAI, and an async `translation_jobs` queue is the ideal
  consumer of it — but it must be asked for by name.

### Prompt caching, per candidate

From [OpenRouter's prompt-caching docs](https://openrouter.ai/docs/features/prompt-caching), with
multipliers cross-checked against the per-endpoint `pricing` fields in the API:

| Family | Mode | Minimum cacheable prefix | Read multiplier | TTL |
|---|---|---|---|---|
| Google Gemini | **implicit**, no configuration | **1,024** tokens (Flash class); 4,096 (Pro) | 0.1× on the 3.x endpoints per API pricing (docs page says 0.25×) | "on average 3–5 minutes" |
| OpenAI | **automatic**, no configuration | 1,024 tokens | 0.1× per API pricing (docs say 0.25×/0.50×) | — |
| Anthropic | **explicit** `cache_control` breakpoints, max **four** | **4,096 tokens for Claude Haiku 4.5** (1,024 for Sonnet 4.5/4.6) | 0.1×; writes 1.25× at 5-min TTL, 2× at 1-hour | 5 min default, 1 h optional |
| Mistral | not documented on OpenRouter's caching page; the `mistral` endpoint prices `input_cache_read` at 0.1× | — | 0.1× | — |
| DeepInfra / Parasail / most open-weight hosts | varies per endpoint; `mistral-small-3.2` on `deepinfra/fp8` prices **no** cache read at all | — | — | — |
| Tencent (Hy-MT2) | **no cache pricing on the endpoint — no caching** | — | — | — |

**The Haiku 4.5 minimum is a design gate, not a footnote.** OpenRouter lists Claude Haiku 4.5 among
the *"4,096 tokens"* models — the same tier as the Opus family, and four times Gemini Flash's
threshold. A system prompt carrying the register rules plus a modest campaign glossary will very
plausibly land under 4,096 tokens, in which case Haiku 4.5 **caches nothing** and every call pays
full input price. Gemini and OpenAI cache from 1,024 tokens automatically, with no `cache_control`
bookkeeping in our client at all.

**Discrepancy flagged:** OpenRouter's caching *page* states Gemini reads at 0.25× and OpenAI at
0.25×/0.50×, but the *pricing fields returned by the API for the specific endpoints* give 0.1× for
Gemini 3.1/3.7 Flash and 0.1× for GPT-5 nano (e.g. `gemini-3.1-flash-lite`: prompt 0.25, cache read
0.025). The API's per-endpoint number is what actually bills, so the table uses it — but the two
primary sources disagree and **the prose page should be treated as stale, not authoritative**.

---

## 6. Structured outputs, precisely

[OpenRouter's structured outputs docs](https://openrouter.ai/docs/features/structured-outputs):

- Send `response_format` with `type: "json_schema"` and a `json_schema` object.
- *"Set `strict: true` so that providers with a native strict mode enforce your schema exactly."*
  Enforcement is **not uniform**: some providers guarantee compliance, others treat the schema as a
  hint.
- *"Support is determined per endpoint, not just per model."*
- There is **no automatic fallback** to a compatible endpoint. The docs' instruction is to set
  **`require_parameters: true`** in provider preferences so routing only reaches endpoints that
  support everything in the request.

For a pinned design, that means the request must carry **all three** of `provider.order`,
`allow_fallbacks: false` and `require_parameters: true`. The first two pin; the third is what turns
"this endpoint silently ignored my schema" into a routing failure the `translation_jobs` queue can
retry, which is exactly the behaviour #146's attempts-and-backoff machinery wants.

Rate limits are not a concern at our volume:
[limits](https://openrouter.ai/docs/api-reference/limits) documents credit-based 402s and per-minute
caps only on `:free` model variants (20 req/min); upstream provider 429s are surfaced with
`X-RateLimit-*` and `Retry-After` headers, which the queue's backoff already knows how to consume.

---

## 7. Cost

Working assumption, consistent with #145 §7: a Petition Body of ~4,000 source characters ≈ 1,000
tokens; one structured whole-document call per (entity, Locale); a system prefix of system prompt +
glossary + register rules ≈ 1,500 tokens; output roughly the size of input plus JSON overhead ≈ 1,300
tokens.

Per document, per Locale, cold (no cache hit):

| Model | Input cost | Output cost | Total |
|---|---|---|---|
| `qwen/qwen3.7-flash` (ruled out — no strict SO) | $0.000075 | $0.00017 | **$0.00024** |
| `mistralai/mistral-small-3.2-24b-instruct` | $0.00019 | $0.00026 | **$0.00045** |
| `tencent/hy-mt2-7b` | $0.00019 | $0.00038 | **$0.00057** |
| `google/gemini-2.5-flash-lite` | $0.00025 | $0.00052 | **$0.00077** |
| `google/gemini-3.1-flash-lite` (flex) | $0.00031 | $0.00098 | **$0.0013** |
| `google/gemini-3.1-flash-lite` | $0.00063 | $0.00195 | **$0.0026** |
| `anthropic/claude-haiku-4.5` | $0.0025 | $0.0065 | **$0.0090** |
| `anthropic/claude-sonnet-5` | $0.0050 | $0.0130 | **$0.0180** |

Two target Locales, a Petition Body plus a handful of Articles a month, plus re-translations when a
Published Copy changes: **the entire translation bill is under one euro a month on any row of that
table, including the quality ceiling.** The spread between the cheapest and the most expensive
candidate is roughly 75× and amounts to **less than the price of a coffee per year**.

**Cost cannot decide this and should not appear in the argument.** The ticket says so; the arithmetic
agrees. The only cost-shaped fact worth acting on is the *flex* tier — half price, higher latency,
and an async queue that does not care — which is free money and should simply be taken.

---

## 8. Recommended default and spike candidates

### Default: `google/gemini-3.1-flash-lite`

```json
{
  "model": "google/gemini-3.1-flash-lite",
  "provider": {
    "order": ["google-vertex/global/flex"],
    "allow_fallbacks": false,
    "require_parameters": true
  },
  "reasoning": { "effort": "minimal" },
  "response_format": { "type": "json_schema", "json_schema": { "strict": true, "...": "..." } }
}
```

Why this one, in order of what actually drives it:

1. **Every gate is satisfied on a pinnable endpoint.** Strict structured outputs on *all seven* of
   its endpoints (unlike Haiku on Vertex, unlike DeepSeek V4 Flash on five of seventeen); implicit
   prompt caching from a 1,024-token prefix at 0.1× with no `cache_control` bookkeeping; a 1,048,576
   context so whole-document granularity is never context-bound; a flex-tier slug at exactly half
   price for a queue that tolerates latency.
2. **Optional reasoning.** `mandatory: false`, `default_effort: "minimal"`. The task needs no
   reasoning and the one independent study in §3 watched reasoning models loop to timeout.
3. **It is a genuinely light model** — Flash-**Lite** class, ~6× cheaper on input than Claude Haiku
   4.5 — which is what the ticket's framing correction asks for, and §3 gives no reason to think
   the prose will suffer for it.
4. **The Gemini family is the only shortlist member with a published multi-constraint result**, and
   it is the best of fifteen systems (Gemini 3.1 Pro, 84.53 M-IF). Flash-Lite is several steps down
   from Pro and **that step is unmeasured** — which is not a defence of this choice, it is the
   precise thing the spike exists to measure.

**What would change this.** If the spike shows glossary adherence or register drift is materially
worse on Flash-Lite than on Haiku 4.5, move up — the cost difference is noise. If Flash-Lite passes
cleanly, try `google/gemini-2.5-flash-lite` on `google-vertex/eu` (2.5× cheaper again, and EU-resident
as a free bonus even though residency does not bind this flow).

### Spike candidates

Three, each testing a different axis. All three are pinnable, all three take a strict schema.

| # | Candidate | Endpoint to pin | Axis it tests | What a win means |
|---|---|---|---|---|
| 1 | `tencent/hy-mt2-7b` | `tencent/fp8` | **Translation specialisation.** The only translation-specialised family OpenRouter serves; ships documented glossary, style and delimiter-preservation prompt templates that map onto our call one-to-one. | Specialisation beats generalist scale on constrained short-passage MT — and the design should adopt its prompt templates verbatim. |
| 2 | `mistralai/mistral-small-3.2-24b-instruct` | `deepinfra/fp8` | **Cheapest defensible open weight.** $0.075/$0.20, and the *only* candidate with a published independent en→de number (88.91 COMET-22, above GPT-5.2). No reasoning at all. | The floor is lower than Flash-Lite and we can halve an already-negligible bill while gaining a self-hostable escape hatch. |
| 3 | `anthropic/claude-haiku-4.5` | `anthropic` (**not** `google-vertex/*`) | **Instruction-following ceiling in the cheap tier.** 10× the default's input price and still under a euro a month. | Composed constraints (glossary + `{{n}}` + *Sie*/*vous*) are materially better held, and the extra cents are worth paying. |

Optional bracket, run once on the same corpus purely to size the gap:
**`google/gemini-3.1-pro-preview`** on `google-vertex/global` — the system IFMTBench ranks first
overall. If the default is within noise of it, the question is closed permanently.

**Deliberately excluded, with reasons:**

- `tencent/hy-mt2-1.8b` — no `response_format` at all, and IFMTBench puts the 1.8B model at 57.61
  multi-constraint against the 7B's 72.67. Two independent disqualifications.
- `qwen/qwen3.7-flash` — cheapest plausible candidate in the whole catalogue, one endpoint, and it
  advertises `response_format` without `structured_outputs`.
- `google/gemini-3.7-flash`, `openai/gpt-5-nano`, `openai/gpt-5.4-nano` — mandatory reasoning on a
  task with none.
- Anything under ~7B — IFMTBench's ladder (Qwen3.5 0.8B at **7.46** multi-constraint) makes the
  bottom of the size range indefensible for a call that composes three constraints.

---

## 9. What the follow-on spike should measure

This ticket picks *what* to measure; the empirical run is a separate ticket. IFMTBench's verifier
design is the template — mechanical checkers for the gating constraints, a human read for the rest.

**Corpus.** ~50 real Text Slots drawn from the existing Petition Body and Articles, tokenized as the
design will tokenize them: at least ten containing inline links as `{{1}}…{{/1}}`, at least ten
headings under six words, and at least one whole-document call large enough to stress the
`[{id, text}, …]` round trip. Run every candidate on **both** en→de and en→fr, because §3 found no
French evidence at all and the extrapolation from German is untested.

**Mechanical metrics** (each a pass/fail per slot, counted):

1. **Token set identity** — returned `{{n}}` set equals sent set. Note that #145 found the *LLM*
   failure mode is a dropped or rewritten token, which a set check catches; DeepL's duplication
   problem does not apply here.
2. **Id set identity** — the returned array's ids equal the sent ids, exactly as #146 specifies.
3. **Schema conformance** — does `strict: true` actually bind on this endpoint, or is the schema
   being treated as a hint? Measure it; OpenRouter's docs say enforcement varies by provider.
4. **Glossary adherence** — regex per required term, per IFMTBench's method. **This is the metric
   §4 says is most likely to fail and least likely to be noticed.**
5. **Untranslated leftovers** — source-language text surviving into the target.

**Human metrics** (one German and one French reader, blind, ranking the candidates):

6. **Register** — is it consistently *Sie* / *vous*, and does it stay that way across a whole
   document? No automatic check exists for this and it is the thing an Admin will be asked to
   approve.
7. **Campaign tone** — the domain gap in §3's evidence is medical prose versus persuasive prose;
   this is where it would show.

**Operational metrics:** latency per whole-document call, cache-hit rate on the shared prefix across
a document's calls, and observed failure/retry rate against the `translation_jobs` backoff.

Compose the constraints. §4's central finding is that single-constraint performance predicts
nothing about multi-constraint performance, so a spike that tests placeholders **without**
simultaneously imposing the glossary and the register will produce a number that does not transfer
to production.

---

## 10. What could not be verified

1. **Any published evaluation of the actual shortlist on en→de or en→fr.** Gemini Flash-Lite, GPT-5
   nano/mini, Claude Haiku 4.5 and Mistral Small 2603 appear in **no** primary evaluation found for
   either direction. The recommendation rests on capability gates and a scaling *shape*, not on a
   measured quality ranking of these models on these pairs. **This is the largest gap in the
   document and the spike exists to close it.**
2. **English→French, at all.** No independent published en→fr LLM translation evaluation was found —
   only vendor scoreboards and marketing blogs, which are not cited here. Every en→fr claim is an
   extrapolation from en→de.
3. **Hy-MT2's per-language quality.** Both the technical report and IFMTBench publish aggregates
   ("EN⇔XX", 33 languages). No en→de or en→fr figure exists for any Hy-MT2 model, and the aggregate
   is dominated by languages we do not use.
4. **IFMTBench's independence.** It is authored by Tencent's LLM department and includes Tencent's
   own models. Partly offset by an external judge model and a self-penalising headline; still not
   independent, and it contains no Gemini Flash, no GPT, no Claude and no Mistral.
5. **What OpenRouter's numeric endpoint `status` means.** Values of `0`, `-2` and `-5` were observed
   across candidate endpoints; the scale is not documented on the pages read. This matters because
   pinning with `allow_fallbacks: false` pins to one endpoint's health.
6. **Which cache-read multiplier actually bills.** OpenRouter's caching prose page and its
   per-endpoint pricing API disagree (0.25× vs 0.1× for Gemini and OpenAI). The API figure was used;
   neither was tested against a real invoice.
7. **Hy-MT2's real throughput.** The `tencent/hy-mt2-7b` model page reports ~1.5 s latency and
   **~5 tokens/s** throughput on its single endpoint. If accurate that is disqualifying for a
   whole-document call; it is more likely a low-sample artefact of a new listing. Not verified —
   the spike will measure it directly, and single-endpoint models have no fallback if it is real.
8. **Whether `strict: true` binds on any specific endpoint.** OpenRouter documents that enforcement
   varies by provider and does not publish a per-endpoint enforcement flag. Only a real request
   settles it.
9. **Empirical `{{n}}` fidelity, still.** Carried forward unclosed from #145 §9. No API credentials
   in this environment; no empirical testing was attempted, per the ticket's scope.

---

## Sources

All fetched **2026-08-23**.

**OpenRouter (primary)**
- [Model catalogue API](https://openrouter.ai/api/v1/models) and per-model endpoint records at `/api/v1/models/{id}/endpoints` — the source of every price, context, quantization, `structured_outputs` flag and endpoint slug in §5
- [Structured outputs](https://openrouter.ai/docs/features/structured-outputs)
- [Prompt caching](https://openrouter.ai/docs/features/prompt-caching)
- [Provider routing](https://openrouter.ai/docs/features/provider-routing)
- [Rate limits](https://openrouter.ai/docs/api-reference/limits)
- [Privacy and logging](https://openrouter.ai/docs/features/privacy-and-logging)
- Model pages: [Hy-MT2-7B](https://openrouter.ai/tencent/hy-mt2-7b) · [Hy-MT2-1.8B](https://openrouter.ai/tencent/hy-mt2-1.8b) · [Hy-MT2-30B-A3B](https://openrouter.ai/tencent/hy-mt2-30b-a3b)

**Independent**
- Balashov, VanHorn, Xu & Downes, [*Translation Analytics for Freelancers II: Benchmarking Local LLMs for Confidential Translation Workflows*](https://arxiv.org/html/2605.31452v1), arXiv 2605.31452 (University of Georgia, NSF SES-2336713) — the en→de COMET-22 table in §3
- Kocmi et al., [*Findings of the WMT25 General Machine Translation Shared Task*](https://aclanthology.org/2025.wmt-1.22/), ACL Anthology `2025.wmt-1.22` — inherited from #145, verified 2026-08-21

**Vendor / author-run (flagged as such)**
- Sun, Zheng, Li & Song (Tencent LLM Dept.), [*IFMTBench: A Comprehensive Benchmark for Multilingual Translation Instruction Following*](https://arxiv.org/html/2605.28218), arXiv 2605.28218
- Tencent Hunyuan Team, [*Hy-MT2: A Family of Fast, Efficient and Powerful Multilingual Translation Models in the Wild*](https://arxiv.org/html/2605.22064v1), arXiv 2605.22064
- [Hy-MT2 GitHub repository](https://github.com/Tencent-Hunyuan/Hy-MT2) — language list and prompt templates

**Not used as evidence:** LLM-translation "scoreboard" blogs and vendor comparison posts, which are
the only places an en→fr ranking could be found and are excluded for the same reason #145 excluded
third-party DeepL pricing blogs.
