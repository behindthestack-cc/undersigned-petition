# Public site navigation: global header in base.html, server-set ActiveNav

Extends ADR-0002 (server-rendered) and ADR-0008 (minimal design system). Until now the
public side had **no site navigation** — `base.html` rendered a nav only for authenticated admins,
and the **News** section reached the **Petition** page only via ad-hoc "← Back" links. We are
adding a single global public header so every public page shares one navigation.

## Decisions

- **One global public header, in `base.html`.** Rendered for **non-admin** requests only; the
  admin topbar stays in its existing branch. A page is never shown both bars. The ad-hoc
  "← Back to petition" / "← All articles" links in the News/Article templates are removed — the
  global header replaces them.
- **Contents:** a text **"Petition"** wordmark linking to `/` (home *is* the petition — no separate
  "Home" item), and right-aligned links **News** (`/news`) and **Contact** (`/contact`). No logo
  image; system-font wordmark, consistent with ADR-0008's no-web-font rule.
- **Active section via a server-set `ActiveNav` field.** Each public page's template data carries an
  explicit `ActiveNav` string (`petition` / `news` / `contact`); `base.html` compares per link and
  marks the current one with `aria-current="page"` and an accent (`#BFD7FF`) underline (fill, not
  text — honoring ADR-0008's contrast rule). Rendered server-side, per request; **no client JS.**
  The Article detail page (`/news/{slug}`) sets `news` so the section stays highlighted on articles.
  Pages outside the nav (privacy, confirm, withdraw) leave it empty → nothing highlighted.
- **Non-sticky, no hamburger, mobile-first.** White bar, 1px black bottom border. With only two
  links the header fits any viewport; links stay inline and always visible with ≥44px tap targets.
  A hamburger for two links would add state for no benefit and hurt discoverability.
- **Contact is a placeholder for now.** `GET /contact` resolves to a complete, styled "coming soon"
  page (honoring ADR-0008's every-URL-is-real-HTML rule), so the nav link is never a dead 404. The
  future contact form drops into that template.

## Considered options

- **Nav only on the main page (rejected):** leaves News/Article on inconsistent ad-hoc links; a
  global header is one place to maintain.
- **Hamburger / collapsible menu (rejected):** unjustified for two short links; revisit if the nav
  grows.
- **Detecting the active section from the request path at render time (rejected):** `html/template`
  has no clean access to the path; an explicit `ActiveNav` field is simpler and testable at the
  handler seam.
- **Contact as a disabled label or `mailto:` only (rejected):** a real placeholder page gives the
  future form a home and keeps every nav item a real navigable URL.

## Consequences

- Every public page's template data must set `ActiveNav`; new public pages must set it too.
- The JS-off / real-HTML-at-every-URL guarantee (ADR-0002/0008) now covers `/contact`.
- News/Article pages, previously written against uncompiled Tailwind utility classes (which never
  rendered), are re-authored with semantic classes in the hand-maintained `app.css` — the path that
  actually renders. The Tailwind build remains out of the commit loop and is not revived here.

## Amendment — Issue 78

- **Content-column alignment invariant:** The public header's wordmark and navigation links
  share the same centered content-column width as the page body. A single `--content-width`
  design token (`42rem`) in `:root` locks both `.site-nav` and `.public-container` to the same
  value so widening one always widens the other.
- The `.site-header` white bar and its 1px bottom border remain **full-bleed** across the
  viewport; only the inner `.site-nav` row is constrained with `max-width: var(--content-width);
  margin: 0 auto`.
- Mobile (≤480px) is unchanged — it already matched the content column's padding.
