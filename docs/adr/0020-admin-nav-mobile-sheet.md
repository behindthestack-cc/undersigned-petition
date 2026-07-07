# Admin nav collapses to a JS hamburger + full-screen sheet on mobile

The admin topbar (`base.html`) rendered a single `flex` row — `Admin` wordmark, four
`whitespace-nowrap` links (Signatures, Edit Petition, Articles, Purge PII), and a right cluster
(admin email + Log out) — that overflowed and got cut off on phones. We decided that **below
`sm` (640px)** the bar collapses to just the wordmark + a `☰` toggle; tapping opens a
**full-screen dark (`#111`) sheet** listing the four links, the **admin locale switch**, the email
as a muted label, and Log out as the visually-separated last item. At `≥640px` the current inline
bar is unchanged.

## Why this reverses the earlier nav ADRs

Two prior ADRs lean *away* from what this does, so a reader will rightly ask why admin now has a
hamburger:

- **[ADR-0010] rejected a hamburger** — but for the *public* nav, which has **two** links that fit
  any viewport. Its own words were "revisit if the nav grows." Admin carries four links **plus**
  an email + Log out cluster; that threshold is crossed here. The rejection was scoped to two
  links, not a blanket ban.
- **[ADR-0016] left the admin topbar as plain full navigations** (not boosted like the public nav).
  That still holds: this adds **no** alpine-ajax boosting. Because admin links remain full
  navigations, a tap reloads the page, Alpine re-initialises, and the sheet resets closed for
  free — no "close on navigate" logic needed. The only JS is a local `x-data` open/close toggle.

## Decisions

- **JS is allowed here.** The [ADR-0002] no-JS floor exists to protect crawlers/SEO on the
  *public* site. Admin is behind a login gate and never crawled, so the mobile menu relies on an
  Alpine `x-data` toggle rather than a CSS-only checkbox hack.
- **Full-screen sheet, not a dropdown.** The open sheet covers the viewport (dark `#111`, matching
  the bar so it reads as the bar expanding). The `☰` **morphs to `✕` in place** — the sheet's top
  row mirrors the bar (wordmark left, `✕` where `☰` was) so open/close happen in the same spot.
  `Escape` also closes it; body scroll is locked while open. *(Amended by [ADR-0028]: the glyphs
  became inline SVG icons and the toggle's redundant in-place `✕` was removed — the sheet's close
  icon is now the sole close affordance, still in the same spot.)*
- **Everything collapses except the wordmark + toggle.** There is exactly one Admin
  ([CONTEXT.md]), so the email is low-value identity confirmation and does not earn permanent bar
  space; it sits inside the sheet. Links get `≥44px` tap targets, matching the public nav.
- **The admin locale switch rides in the sheet too.** The desktop bar's language dropdown (a native
  `<select>` POSTing to `/admin/locale`, switching on change — [ADR-0022]'s cookie-backed operator
  preference) lives in the `max-sm:hidden` right cluster, so on mobile it vanished with no
  replacement. The sheet reuses **the same `<select onchange="this.form.submit()">`** — not the
  stacked link-rows — placed **after the four links, before the email + Log out**, mirroring the
  desktop cluster order (switch → email → Log out). *This ADR predated the switch:* the admin locale
  switch arrived later with the i18n admin work (issue #130) and the sheet's contents were never
  revisited, which is how the switch ended up desktop-only until this amendment.
- **Active-page highlight added (both viewports).** Previously the admin bar had *no* current-page
  indicator. Following [ADR-0010]'s pattern, each admin page's template data sets an explicit
  server-side `ActiveAdminNav` string (`signatures` / `petition` / `articles` / `purge`);
  `base.html` compares per link → `aria-current="page"`. Path-detection is rejected for the same
  reason ADR-0010 rejected it (`html/template` has no clean path access; an explicit field is
  testable at the handler seam). Active style reuses the ADR-0008 accent (`#BFD7FF`): a
  bottom-border underline on the desktop bar, a left-border + brighter text in the stacked sheet.

## Considered options

- **Horizontal-scroll strip (rejected):** hides "Purge PII" behind an invisible scroll with no
  affordance; the email/logout cluster still crowds the row.
- **Stacked / wrapping bar, no toggle (rejected):** makes the dark bar tall and loses the clean
  brand row.
- **Anchored dropdown instead of full-screen sheet (rejected):** lighter, but we chose the
  app-like full-screen sheet for a more deliberate mobile gesture.
- **CSS-only toggle to keep admin JS-off (rejected):** unjustified — the no-JS floor is a
  public-site guarantee, and Alpine already loads on the page.
- **Deferring the active-page highlight to a separate issue (rejected):** a full-screen menu with
  no "you are here" is confusing enough that we fold it in now; it touches the same templates.

## Consequences

- Every admin page's template data must set `ActiveAdminNav`; new admin pages must set it too
  (mirrors the `ActiveNav` obligation ADR-0010 created for public pages).
- The admin `<nav>` gains an Alpine `x-data` island for the sheet; this is the first stateful JS in
  the admin shell. It stays local — no global store, no boosting (ADR-0016 preserved).
- Markup lives in Tailwind utility classes compiled by the build ([ADR-0015]); the served
  `app.css` is generated, never hand-edited.
- The admin locale switch now renders in **two** places — the desktop cluster and the sheet. Any
  change to it (new locale, label, action) must touch both; a control that lives only in the
  `max-sm:hidden` cluster is invisible on mobile (the very gap this amendment closes).

[ADR-0002]: 0002-server-rendered-go-alpine-not-spa.md
[ADR-0008]: 0008-tailwind-alpine-ajax-design-system.md
[ADR-0010]: 0010-public-site-navigation.md
[ADR-0015]: 0015-utility-first-templates-minimal-apply-core.md
[ADR-0016]: 0016-boosted-public-navigation.md
[ADR-0022]: 0022-multilingual-ui-url-prefix-routing.md
[ADR-0028]: 0028-inline-svg-nav-icons.md
[CONTEXT.md]: ../../CONTEXT.md
