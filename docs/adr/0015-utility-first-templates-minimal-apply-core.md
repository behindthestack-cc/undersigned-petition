# Utility-first templates, minimal `@apply` component core

Refines **ADR-0008** (Tailwind/Alpine AJAX design system). ADR-0008 stood up the design system as a
large hand-written `@layer components` block in `src/app.css` that the templates referenced by
semantic class name. Now that Tailwind v4 is the build source of truth, we move the styling **into
the templates as utility classes** and shrink the hand-written CSS to an irreducible core. The visual
design system from ADR-0008 is unchanged; only *where the styling lives* changes.

## Decisions

- **Utility-first templates (pragmatic, not purist).** Layout, composition, one-off, shell, nav,
  table, card, and form styling moves inline into the templates as Tailwind utilities. The
  `:root { --… }` plain custom properties and the bulk of `@layer components` are deleted.

- **Design tokens live in `@theme`.** Brand-only tokens move into a Tailwind v4 `@theme` block so
  Tailwind *generates* the utilities: `--color-accent` (→ `bg-accent`/`text-accent`/`border-accent`),
  `--shadow-card` = `0 1px 3px 0 #0000001f` (→ `shadow-card`), `--shadow-card-sm`, and the focus
  ring. The old `--gray-*` custom values are **dropped** in favour of Tailwind's stock scale
  (`neutral-*`/`gray-*`/`stone-*`), whichever is visually closest.

- **Not pixel-identical; sub-perceptible shifts accepted.** Dropping the custom `--gray-*` hexes for
  stock Tailwind values shifts a few grays by a hair. That is an accepted cost of shedding tokens.
  The design *intent* (minimal, one pale-blue accent, soft shadow on key elements only)
  is preserved.

- **Irreducible CSS core stays as `@apply` component classes.** Three things cannot or should not be
  inlined and remain in `@layer components`, now built from `@theme` tokens via `@apply`:
  1. **Buttons** — `.btn`, `.btn-primary`, `.btn-danger`, `.btn-sign`, `.btn-logout`. Repeated at
     ~10+ sites; the shadow-collapse `hover:/active:/focus-visible:` recipe is a single design
     concept where drift is a bug.
  2. **Badges** — `.badge` + `.badge-confirmed/-pending/-rejected/-withdrawn/-bypassed`. The markup
     is `badge-{{.Status}}` — a **runtime-constructed class name Tailwind cannot scan**, so it could
     never be a generated utility. It *must* be a component class.
  3. **`.article-body` prose** — styles admin-authored HTML injected from the DB. Those
     `<h2>`/`<blockquote>`/`<ul>` elements never pass through our templates, so utilities physically
     cannot attach to them. Descendant-selector CSS is the only option.

- **Test-coupled class names survive as bare marker classes.** `go test` asserts on
  `site-header`, `site-brand`, `admin-topbar`, and `sign-form` as semantic anchors (existence,
  admin/public mutual-exclusion). These stay on the elements as marker classes with **no CSS rule**,
  with utilities alongside (`class="site-header border-b border-black bg-white"`). Tests remain green
  as a genuine regression guard; no test rewrites.

- **No template-variable class construction.** Beyond the sanctioned `badge-{{.Status}}` (a
  component class), templates must never build utility class names from variables — Tailwind's
  scanner can't see them and the utility won't be generated.

## Migration & verification

Executed as ~6 serial GitHub issues (they all edit `src/app.css`; parallel = conflicts), each a
reviewable commit:

1. **Foundation** (no visual change): `@theme` tokens + buttons/badges rebuilt via `@apply`.
   Blocks all others.
2. **Base shell + nav** (`base.html`).
3. **Public pages** (`public`, `public_news`, `public_article`, `confirm`, `withdraw`, `contact`,
   `privacy`).
4. **Admin signatures list** (`admin_signatures`).
5. **Admin rest** (detail, dashboard, petition, article edit, articles, purge, login).
6. **Final sweep**: only buttons + badges + `.article-body` remain in `@layer components`.

Verification is **not visual** (screenshots don't survive the agentic-loop boundary; layout is
simple). Every template issue's Definition of Done: `go test ./...` green · `go build`/`go vet`
clean · `npm run build:css` re-run **and the regenerated `internal/web/static/css/app.css`
committed** (Tailwind only emits utilities for classes it scans — skip the rebuild and the served
sheet renders unstyled) · orphan-grep clean · `.article-body` untouched.

## Considered options

- **Purist zero-`@layer` (rejected):** impossible for `.article-body` (DB-injected HTML) and hostile
  for `badge-{{.Status}}` (dynamic class); would smear a 12-utility button recipe across ~15 copies.
- **Tokens-only via `@apply`, templates unchanged (rejected):** technically "all Tailwind" but
  misses the goal of putting utilities in the templates.
- **Keep custom `--gray-*` tokens for pixel-fidelity (rejected):** more token surface for a
  sub-perceptible gain; ADR accepts stock-scale drift instead.
- **Decouple tests from class names (deferred):** rewrite the 4 assertions to ARIA/landmarks.
  Sound, but expands scope into test rewrites; marker classes keep the diff small.

## Consequences

- Styling review moves from one CSS file to the templates; the design-system source of truth for
  buttons/badges is `@theme` + the `@apply` core, not scattered utilities.
- `.article-body` remains the one place raw prose CSS lives; future prose tweaks go there (or adopt
  `@tailwindcss/typography` later).
- The "rebuild + commit `app.css`" step is now load-bearing on every template change, not just this
  migration.
