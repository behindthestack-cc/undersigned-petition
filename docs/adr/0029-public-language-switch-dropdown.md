# Public language switch is a progressively-enhanced Alpine dropdown, not a native `<select>`

The public **Language Switch** ([ADR-0022]) shipped as an inline bar of endonym links in the
**Site Header** — `English · Deutsch · Français`, each a real `<a href="/de/…">` to the current
path under a locale prefix, active one `aria-current`. Full-page navigation (not boosted); the
`withLocale` middleware sets the explicit-choice `lang` cookie as a side effect of visiting any
prefixed page (`locale.go:97`), so the switch needs nothing but the links.

That bar is fine at three locales but **does not scale**: more locales are coming, and the
inline list already competes for room in the wrapping mobile header. We want a **dropdown** that
collapses the list into a compact trigger.

The constraint: the entire public site is **server-rendered for SEO with a no-JS baseline**
([ADR-0002]) and its i18n rests on **real crawlable prefixed links** ([ADR-0022]). A dropdown must
not quietly forfeit either.

## Decision

Build the Site-Header switch as an **Alpine dropdown, progressively enhanced from an open list**:

- **Markup renders the panel as the open list of `<a>` links** — essentially today's bar. Alpine
  **collapses** it into a closed dropdown on init (`x-cloak`/`x-show`). With **JS off** it degrades
  to a plain inline endonym bar: every locale link is present, crawlable, and clickable. No
  `<noscript>` block, no second code path.
- **Trigger:** a globe inline SVG ([ADR-0028]) + the **current locale code** (`🌐 DE`), with an
  `aria-label` naming the current language in full. Compact (serves the mobile-clutter driver),
  unambiguous as a language control, shows current state, and stays fixed-width as the locale set
  grows.
- **Panel:** full **endonyms** (`English / Deutsch / Français`), `aria-current` on the active one,
  each a real `<a>` to the current clean path under that locale's prefix. Full-page navigation, not
  boosted (switching must change `<html lang>`/`<title>`/meta, which live outside the alpine-ajax
  fragments). Cookie persistence is unchanged — it rides the navigation.
- **Mobile:** a lightweight right-aligned dropdown panel on all viewports (right-aligned to avoid
  viewport overflow). **Not** a bottom sheet — the admin sheet ([ADR-0020]) is heavy machinery for a
  short link list, and the no-JS open-list fallback already covers the degraded case.

## Scope

**Public Site Header only.** The **admin topbar** switcher is left untouched: a native `<select
onchange>` that POSTs to `/admin/locale`. Admin is **cookie-based, not URL-prefixed**, so it is a
genuinely different mechanism — and admin is not an SEO/no-JS surface. Consistency with admin was
explicitly *not* a goal here.

## Considered options

- **Native `<select onchange>` + JS navigation (like admin) — rejected.** Simplest and consistent
  with the admin switch, but breaks **both** public invariants: it needs JS to navigate (no-JS
  users can't switch) and its `<option>`s are **not crawlable anchors**. The admin can afford this;
  the public SEO surface cannot.
- **`<details>`/`<summary>` disclosure wrapping the links — rejected (viable runner-up).** Works
  with zero JS and keeps crawlable links, but `<details>` styling/animation is limited and off the
  Alpine design-system path ([ADR-0008]). The progressive-enhancement approach gives the same no-JS
  guarantee *and* the Alpine polish, so the disclosure's only edge (native no-JS) is matched without
  its cost.
- **Alpine dropdown hidden-by-default + `<noscript>` fallback — rejected.** Achieves the no-JS
  guarantee but with two markup paths to keep in sync. Rendering the panel *open* and collapsing it
  in JS is one source of truth for the same result.

## Consequences

- **No-JS users see the old inline bar** — a deliberate, acceptable degradation, not a regression:
  it is exactly the UX that shipped before, including on mobile.
- **hreflang alternates in `<head>` are unaffected** ([ADR-0022]) and continue to serve crawlers
  regardless of the switch's presentation.
- The globe icon extends the inline-SVG convention established for nav icons ([ADR-0028]); no icon
  library or build step is added.
- Utility classes remain Tailwind-compiled ([ADR-0015]); the served `app.css` is generated, never
  hand-edited.

[ADR-0002]: 0002-server-rendered-go-alpine-not-spa.md
[ADR-0008]: 0008-tailwind-alpine-ajax-design-system.md
[ADR-0015]: 0015-utility-first-templates-minimal-apply-core.md
[ADR-0020]: 0020-admin-nav-mobile-sheet.md
[ADR-0022]: 0022-multilingual-ui-url-prefix-routing.md
[ADR-0028]: 0028-inline-svg-nav-icons.md
