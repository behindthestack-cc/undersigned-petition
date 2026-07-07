# Mobile admin-nav icons are inline SVG (Heroicons), not Unicode glyphs

The admin mobile nav ([ADR-0020]) drew its controls with Unicode glyphs: the toggle rendered
`☰` (`&#9776;`, U+2630) and swapped to `✕` (`&#10005;`, U+2715) in place, and the open sheet
carried a second `✕`. The toggle glyph sat at `text-xl` while the sheet's close glyph sat at
`text-2xl`. On mobile the perceived gesture is *tap burger → full-screen sheet with a close X*,
and those two marks looked **different sizes** — two problems compounded:

1. **Different `font-size`** — `text-xl` (toggle) vs. `text-2xl` (sheet close).
2. **Different glyph metrics** — even at equal `font-size`, `☰` and `✕` don't occupy the same
   visual box in the system font (the trigram renders shorter/wider, the multiplication X
   taller/narrower), so matching `font-size` alone would **not** make them look equal.

## Decision

Replace the Unicode glyphs with **inline SVG icons** — Heroicons `bars-3` (menu) and `x-mark`
(close) — sized by geometry, not by font. Both are `w-6 h-6` (24px), `viewBox="0 0 24 24"`,
`stroke="currentColor"`, `fill="none"`, `stroke-width="2"`, and `aria-hidden="true"` (the buttons
already carry `aria-label`). Because size is set by `width`/`height` on a shared `viewBox`, the two
icons are **pixel-identical by construction** — the mismatch cannot recur from glyph metrics.

Font-size parity (making both `text-2xl`) was considered and rejected: it fixes (1) but not (2),
so the marks could still read as unequal. SVG closes both.

## This amends ADR-0020

- ADR-0020 said the `☰` **"morphs to `✕` in place"** and the sheet's top row mirrors the bar so
  open/close happen in the same spot. That "same spot" close is the sheet's own `✕`
  (`base.html:67`, right-aligned where the toggle sat). The toggle's *own* in-place `✕`
  (`base.html:57`) was therefore **redundant and unreachable**: the sheet is `fixed inset-0 z-50`
  and covers the whole nav when open, so the toggle's `✕` rendered *underneath* the sheet and was
  never seen.
- **The dead toggle-`✕` is removed.** The toggle is now **burger-only** (`bars-3`); the sheet's
  `x-mark` is the sole close affordance, still in the same top-right spot, preserving ADR-0020's
  "close where you opened" gesture. Result: exactly two icons — one `bars-3` toggle, one `x-mark`
  close — both `w-6 h-6`.

## Consequences

- **First inline SVG in the templates.** The codebase had *no* SVG or icon convention — all
  iconography was Unicode glyphs. This establishes the pattern: prefer inline Heroicons outline
  SVG (`currentColor`, `w-/h-` sizing, `aria-hidden`) over glyphs where **visual sizing must be
  controlled**. No icon library, build step, or asset files are introduced — the paths are inline.
- Sizing is now decoupled from `font-size`; changing the surrounding text scale no longer resizes
  these controls.
- Utility classes remain Tailwind-compiled ([ADR-0015]); the served `app.css` is generated, never
  hand-edited.

## Considered options

- **Font-size parity only (both `text-2xl`), keep glyphs (rejected):** simplest, but leaves the
  glyph-metric mismatch (problem 2) unsolved; the marks could still look unequal.
- **Keep the toggle's in-place `✕`, convert it to SVG too (rejected):** faithful to ADR-0020's
  structure but maintains an icon that is never visible behind the sheet.

[ADR-0008]: 0008-tailwind-alpine-ajax-design-system.md
[ADR-0015]: 0015-utility-first-templates-minimal-apply-core.md
[ADR-0020]: 0020-admin-nav-mobile-sheet.md
