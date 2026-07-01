# Tailwind + alpine-ajax, progressive enhancement, minimal design system

Extends ADR-0002 (server-rendered Go + Alpine, not a SPA). We are giving the public page and
admin a deliberate visual design and an "SPA feel" **without** becoming a SPA: Tailwind CSS v4
(built and embedded), Alpine.js plus the `alpine-ajax` plugin for AJAX fragment navigation, all
as **progressive enhancement** over the existing server-rendered HTML. The server keeps rendering
real, complete HTML at every URL; AJAX only swaps fragments when JS is present.

## Decisions

- **Styling: Tailwind CSS v4, built and embedded.** A build step runs `npx tailwindcss` (scanning
  `templates/*.html`) to emit a CSS file that Go `go:embed`s into the binary. No Play CDN, no Node
  at runtime. Honors the single-static-binary architecture (ADR-0001/0002).
- **Interactivity: Alpine.js + `alpine-ajax`, vendored and embedded.** The JS is vendored and
  served from `/static/`, not a CDN. `alpine-ajax` provides `x-target` fragment swaps for AJAX
  navigation; plain Alpine handles in-component state (modals, toggles, live counter).
- **Progressive enhancement is mandatory.** Every link/form resolves to a complete server-rendered
  page on its own. There are **no AJAX-only endpoints.** Handlers render the same content two ways
  — full page for direct navigation/crawlers/JS-off, fragment when `alpine-ajax`'s request header
  is present. The fragment and its in-page slot share an element `id`.
- **Template architecture: base layout + fragment partials.** The 14 standalone HTML documents are
  refactored to one `base.html` (shared `<head>`, shell, asset links) via `{{define}}`/`{{block}}`,
  with `{{define}}` partials for the AJAX-swappable regions (supporters list + pagination,
  sign-form/feedback, admin signatures table, admin detail). Done as a no-visual-change refactor
  commit first, then styling layered on top, to keep tests green.
- **AJAX-enhanced interactions:** public — sign-form submit, supporters pagination, live confirmed
  count; admin — filter/search, bulk actions, per-row publish/reject toggles, signature detail.
  Everything else stays plain navigation.
- **Design system: minimal, restrained.** Clean neutral editorial base (slate/stone),
  generous whitespace, strong type hierarchy, **system font stack** (no web-font payload),
  **light mode only** for v1. The single accent is **pale blue `#BFD7FF`**, used as a fill
  color **only — never as text** (it has no contrast on white; accent fills carry near-black text).
  Depth comes from a **soft, subtle shadow** (`0 1px 3px 0 #0000001f`, small blur, removed on
  press) plus a 1px near-black border, applied to **interactive/key elements
  only** (primary buttons, sign-form card, key admin actions, count/progress) — not every surface,
  which is what keeps it "non-invasive" rather than busy. Soft neutral shadow only; never accent-coloured.

## Considered options

- **htmx or Hotwire Turbo (rejected for now):** both deliver AJAX navigation, but htmx is a second
  paradigm alongside Alpine, and Turbo is heavier/more opinionated. `alpine-ajax` stays in the
  single Alpine mental model already sanctioned by ADR-0002.
- **Tailwind Play CDN (rejected):** ships the compiler to the browser, explicitly not for
  production, and depends on a live CDN — cuts against the self-contained single-VPS binary.
- **Heavy decoration (rejected):** strong shadows + thick borders on most surfaces reads too loud
  for a trust-sensitive petition; restraint was the goal.
- **Dark mode (deferred):** doubles QA surface for little benefit on a public petition; revisit later.

## Consequences

- Build pipeline gains a pre-`go build` CSS step (npm script / `//go:generate`); CI must run it.
- Handlers must learn the full-page-vs-fragment split; partials become a shared rendering unit.
- The JS-off guarantee is a standing constraint on every future page, not a one-time effort.
