# The Fallback Chain is data, and it outranks the source locale

When a reader asks for a content document in a locale that has none, resolution walks an ordered
**Fallback Chain** and renders the first acceptable document. The chain is stored as a single row
in the existing `settings` table (`fallback_chain = "en,fr,de"`) and is admin-editable. The locale
*set* stays in code — registry entry, catalog YAML, startup coverage check — and only the
*preference order* is data.

## The chain outranks `source_locale`

The source language is **not** tried first and is **not** privileged. The motivating case: an
Article authored in French, a reader on `/de/`, no German document. Source-first hands them French.
Chain-first hands them **English** — a translation of the French source, and far more readable for
a German audience. The source language is frequently the *worst* remaining option for a given
reader, which is the entire reason the chain is load-bearing rather than dead code.

The source document's actual role is narrower and stronger: **it is always acceptable, which makes
the walk total.** It is authored content rather than a translation, so the approval gate does not
apply and it cannot be stale relative to itself. Resolution therefore never returns nothing for a
published entity — which is why no per-entity-type rules are needed and one global chain serves
every type.

## Decisions bundled here

- **Default Locale and Fallback Chain are separate concepts and must not be collapsed.** They
  coincide today (`en` for both), which is exactly what makes collapsing tempting and wrong: an
  operator reordering the chain would otherwise silently move where `/` redirects (ADR-0022) and
  change which catalog every other locale is validated against (ADR-0023). **The chain has zero
  effect on routing and zero effect on the coverage check.**
- **The stored value is a partial ordering hint, not the whole truth.** On read: drop codes not in
  the registry, dedupe, then **append every registered locale not already listed**, in registry
  order. So a stored chain can never be invalid or incomplete — adding Polish leaves it working,
  with `pl` at the end until an operator moves it — and an empty setting degrades to registry
  order. Rejected: a dedicated `locale_preferences` table, a column-vs-row inversion for a single
  ordered list.
- **Acceptable means a `published` row exists** (ADR-0034). Stale is deliberately *inside*
  acceptable: keeping it there is what stops a typo fix on the source from silently flipping the
  whole German page to English.
- **Resolution returns `{Locale, Document, Stale}` and carries no skip reason.** Whether the
  requested locale was absent, unapproved or pulled back is *admin workflow state*; surfacing it
  publicly would leak the review queue ("the German version is awaiting approval"). Admin screens
  query the table directly and do not go through this seam.
- **Resolution happens in the store**, as one query ordered by a `CASE` built from the normalised
  chain. Rejected: returning every acceptable document for the service to pick (reads N to use
  one), and looping locale-by-locale at the web edge (up to N queries per entity).
- **The chain governs content documents only.** Explicit non-goals, so this is never wired in
  later by reflex: chrome and the Snippet Catalog (missing chrome cannot exist — the app refuses to
  boot), `email_jobs.locale` (a bad-data fallback, not a content-availability one), and the `/`
  redirect (routing, not content).
- **Admin UI is up/down buttons, not drag-and-drop.** At three to five items, drag-and-drop is the
  reflex answer and strictly worse: fiddly on touch and needing bespoke keyboard handling to stay
  accessible, where two buttons are keyboard- and touch-operable for free with no library.
  Audited as `fallback_chain_changed`.
- **The chain is read once per request**, not cached. A News index resolves N articles, so a naive
  per-entity read is N settings queries; hoisting removes that with no invalidation problem to get
  wrong.

## Consequences

- **ADR-0023 is sharpened.** Its rule reads *"no `Loc`, no locale, no English copy threads into
  domain/service/store"*, which is already overstated — ADR-0022 deliberately put `locale` on
  `email_jobs` as a first-class dispatch axis. The real intent is **no translated prose** below the
  web edge; locale as a data axis was never its target, and `content_documents` is keyed by locale
  by construction.
- **Per-audience chains are deferred, for free.** Because storage is a settings row, a later
  refinement is additional keys (`fallback_chain.de`, …), never a migration. Rejected for run one
  because the walk already skips the requested locale and English is realistically first for every
  audience, so the extra expressiveness only appears in the *second* fallback.
