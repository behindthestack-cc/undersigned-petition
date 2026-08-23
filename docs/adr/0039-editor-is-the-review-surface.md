# The block editor is the translation review surface

There is **no `/admin/translations`**. A translated locale is reviewed and approved in the same
block editor that authors the source — the editor grows a locale strip, a not-published band, a
per-block provenance rail, an on-demand source toggle, and a Publish button that relabels to
*Approve & publish DE*. It is the same verb, since approval already *is* a stage promotion
(ADR-0034).

Two dedicated surfaces were prototyped alongside it and rejected: a **Queue** (an urgency-sorted
worklist with reason lines) and a **Matrix** (an entity × locale grid where the cell is the unit).
Both kept the editor source-only and cost a whole second surface; the Matrix additionally puts a
4+ column grid on a 390px phone, which is what the editor's own design was chosen to avoid.

## The corollary outranks the choice

> **Every affordance bolted onto the editor needs a touch answer, not a desktop one.**

Building it caught a gutter button that was off-screen *and* hover-gated on a phone — the same
trap the editor's own reorder design hit with a handle-only drag, now twice in two tickets on a
site whose admin is expected to work from a phone. This is the rule those two failures generalise
to, and it is why it is recorded here rather than left as prototype feedback. It sits in the
ADR-0020 / ADR-0026 / ADR-0027 lineage of mobile-first admin care.

## Decisions bundled here

- **One hard gate on approval: an unresolved human-vs-machine edit.** Nothing auto-picks.
- **An unset `manual` slot warns durably rather than blocking.** Because `Fill` starts from the
  source (ADR-0031), "unset" means *inheriting* — a working page — and blocking would gate every
  locale launch on sourcing a per-locale image. The `(entity, locale)` instead keeps an
  `inherits N` marker that survives approval and is **derived from the absent provenance entry**,
  like staleness, so it costs no column.
- **The `blocked` state is deleted**; it only modelled the gate above.
- **Re-translating a `human` slot produces a proposal beside it, never a write over it.**
- **Re-translate is a block button, not a per-slot one.** The block is the only unit the editor
  draws, and the coarseness is free because the no-silent-overwrite rule is enforced per slot.
- **The queue survives as a "needs review" filter on the article list**, with its reason lines —
  a table at `md`+ and cards below, following ADR-0026's dual-markup pattern rather than inventing
  a second one. On a card the locale grid is the hero: four 44px tap targets each labelled with its
  state, not four 10px pills.
- **Backfill gets a per-locale count and a "translate all missing" action on `/admin/settings`**,
  beside the Fallback Chain (ADR-0036) — backfill needs a *count*, not a coverage grid, which is
  what killed the Matrix's one real advantage.

## Consequences

- **A reconcile conflict can only exist on a live-but-stale copy.** A never-approved draft has no
  published human text to preserve, so the machine is free to overwrite it and there is nothing to
  reconcile. This follows from ADR-0034's "the Working and Published copies *are* the side-by-side"
  but was never stated there, and it means the reconcile UI is reachable from exactly one state.
- Translated locales being editable in the editor is what makes the locale strip navigation *plus*
  a mode switch, rather than navigation alone.
- **Budget control is still open.** All three prototypes placed the backfill action; none placed a
  cap, a rate limit, or anything stopping a runaway retry loop.
