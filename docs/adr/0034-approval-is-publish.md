# Translation approval is Publish: the state rides the existing stage axis

Machine translation must never publish unreviewed. That gate needs **no new state vocabulary and
no approval column**: ADR-0019 already says the public renders the **Published Copy** and never
the **Working Copy**, and the approval gate says the public never renders unreviewed machine
output. Those are one sentence — *the public sees only what an admin promoted*.

So an unapproved translation is a `working` row for that locale, approval **is** Publish applied
per `(entity, locale)`, and a pending re-translation draft is ADR-0019's existing
**Unpublished changes** axis. Rejected: a `translation_status` column and a third `stage` value,
both of which introduce a second staging concept meaning exactly what the first one means.

| translation state | representation |
|---|---|
| machine-translated, awaiting approval | a `working` row; no `published` row |
| approved and live | a `published` row |
| live but stale | a `published` row whose stored per-slot hashes no longer match the source |
| stale with a pending re-translation | both rows — the *Unpublished changes* axis, unchanged |

## Decisions bundled here

- **The `translation` sidecar is one map keyed by Slot Path**, holding `{source_hash, provenance}`
  per slot. Per-slot rather than per-block: an edit to an image caption no longer marks its alt
  text stale, and it collapses two key spaces into the one identifier ADR-0031 already made
  universal. `internal/blocks` owns the type, so the fuzz target covers its round trip.
- **Provenance has two values, `machine` and `human`** — and **absence means inherited from the
  source**. Charting settled on three (`machine`/`edited`/`human`), but only one rule consumes
  provenance — *re-translation may overwrite `machine` freely and must never silently overwrite
  the alternative* — and `edited` and `human` behave identically under it. If a reviewer wants to
  know what the machine said, the answer is to show them the machine text, not a flag asserting
  one once existed.
- **Slot Policy has two values, `machine` and `manual`.** `shared` is dropped: once link `href`s
  stopped being slots (ADR-0031) it had zero instances, and its one plausible future user —
  per-locale link targets — attaches at the token layer instead.
- **Policy is deliberately *not* renamed to `machine`/`human`** for symmetry with provenance.
  Policy is a permission on a block type (*may the translator write here?*); provenance is a fact
  about one slot in one locale (*who wrote what is here now?*). They are different kinds of thing,
  never stored together, and the everyday case is policy `machine` + provenance `human` — a person
  corrected the machine. Identical value sets would make the bare word "human" ambiguous. And
  `manual` must not become `human`: the ordinary state of a `manual` slot is *inherited from the
  source*, written by no person in this locale.
- **Staleness is derived, never stored**, and is measured against the source's **Published Copy**.
  Against the Working Copy, every keystroke-save would mark every locale stale. A stale document
  stays *acceptable* to the Fallback Chain and renders with a notice (ADR-0036, ADR-0037), so a
  typo fix never flips a page to another language.
- **Only the Published Copy is ever translated.** Translating the Working Copy and approving the
  result would put text in the German Published Copy that the source never published — unpublished
  editorial work, leaked in another language. So jobs enqueue **on Publish**, never on save.
- **Publish promotes the source locale only.** If it promoted every locale, an unreviewed German
  draft would go public alongside the English — the approval gate defeated by the button next to
  it. Every other locale is promoted by its own approval, so a promotion is always a one-row copy.
- **Reconciliation needs no third store.** The Working and Published copies *are* the side-by-side.
  A re-translation writes only into the Working Copy and only into stale slots, so a human
  correction stays live and public until the reviewer approves.
- **`translation_jobs` is a real table in the `email_jobs` shape** — claimed, attempt-counted,
  backed off, with a partial unique index giving at most one unfinished job per `(entity, locale)`
  and enqueued in the same transaction as the Publish that caused it. A derived queue ("any
  `working` row with stale slots") was rejected because it can count no attempts and observe no
  backoff, so a failing translation would retry instantly, forever. The job holds a **pointer,
  never text**, so a job that waits behind two retries still translates the current source.
- **One new audited mutation, `translation_approved`.** No entry for the machine translation
  itself — the Audit Log records admin actions, and the sidecar already records that a machine
  wrote the text. No entry for staleness, which is derived rather than an act.

## Material change is a carry-forward policy, not a withheld state

`EditBody` **creates a new Petition Version** rather than editing one, and a new Version has no
translated documents at all — so the pull-back the material-change rule asks for is already free,
and **there is no `withheld` state**. Withheld simply means *no `published` row*.

The "this changes the meaning" checkbox — default checked — therefore chooses where the previous
Version's translations are copied: unchecked (a typo) copies into `working` **and** `published`,
so the German page stays live with an out-of-date notice; checked copies into `working` only, so
the source language shows until a reviewer approves. Per-slot hashes make the copy *born* with
correct staleness, so the reviewer keeps the old German for every paragraph that did not change.
Articles never need this; nobody signs an article.

## Consequences

- **ADR-0005 is amended**: a Petition Version's immutability covers the **source-locale document
  only**. Non-source locales get the full working/published staging, because correcting a German
  translation changes nothing a Supporter endorsed — they signed the Version, and the rendered
  locale is presentation, not identity.
- **ADR-0019 is amended**: its whole-content promotion now applies per `(entity, locale)`, and
  *Discard changes* likewise operates on one locale's pair of rows.
- **The Fallback Chain's acceptability predicate collapses to one condition**: a `published` row
  exists (ADR-0036).
- **Accepted cost, named**: an admin's half-finished German edit and an unreviewed machine draft
  are the same row state. Correct rather than sloppy — both are content the public must not see,
  and no state can disagree with any other state.
- **Accepted cost, named**: the source locale is always public first, so three languages cannot go
  live in the same minute. The machine translation takes seconds; the human review is the wait.
- Dead-letter and max-attempts policy must cover `translation_jobs` as well as `email_jobs`.
