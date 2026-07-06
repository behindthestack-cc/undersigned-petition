# Boosted public navigation via alpine-ajax, not a SPA

Extends ADR-0002 (server-rendered, not a SPA) and ADR-0010 (global public header, server-set
`ActiveNav`). We want the public site to *feel* like a single-page app — clicking a nav link or an
article headline swaps content with no full-page reload or white flash — **without** giving up the
server-rendered-HTML-at-every-URL guarantee that ADR-0002 exists to protect.

The mechanism is **progressive enhancement**, not client-side routing: every public URL still
returns a complete server-rendered page. In the browser, annotated links fetch only the changed
region and swap it with a real `history.pushState`. Crawlers and social unfurlers never run this
JS, so they always receive the full page — SEO and link previews are untouched *by construction*.

## Decisions

- **Boosted, not routed.** No client-side router, no client-owned state. Boosting is a
  per-link enhancement (`x-target.push`) layered on ordinary `href`s. With JS off, every link is
  a normal full navigation — the no-JS floor from ADR-0002 is preserved.
- **Public navigation only.** The admin topbar is left as full navigations. The
  shareable/discoverable rationale is public-only, and admin carries CSRF/form state that boosting
  would complicate for no user-facing benefit.
- **Two-target swap, both server-rendered.** A boosted click swaps `main-content` **and**
  `site-nav` together, so the active-section highlight (`aria-current`, ADR-0010) moves atomically
  with the content and stays **server-authoritative** — no client-side active-state logic (which
  ADR-0010 explicitly rejected).
- **Server dispatches on `X-Alpine-Target`, not the bare header.** The old coarse
  `isFragmentRequest` boolean (any `X-Alpine-Request` → region fragment) collides once nav swaps
  reuse the same header: a boosted click to `/` and a names-list pagination request both send
  `X-Alpine-Request: true`. The server now reads `X-Alpine-Target` (the space-separated ids
  alpine-ajax sends) and renders the requested block(s): `names-list` → names fragment (unchanged);
  `main-content` → content block **+** `site_nav` block; no header → full page.
- **Which links are boosted.** The three header links + the "Petition" wordmark, and the article
  headlines on `/news` → `/news/{slug}` (the primary browse flow). `mailto:`/external links and the
  off-shell pages (privacy, confirm, withdraw) stay plain full navigations.
- **Title on swap, meta/OG not.** alpine-ajax does not auto-update `<title>`. A `data-page-title`
  attribute on `#main-content` plus a small post-merge listener updates `document.title` and resets
  scroll to top. OG/`head_meta` tags are **not** updated client-side — no client consumer reads
  them (crawlers/unfurlers fetch each URL fresh, server-side), so live updates would be dead code.
- **Fail open.** On a failed boosted request, fall back to a normal full navigation to the link's
  `href` rather than leaving a dead click. No loading indicator for now; alpine-ajax's `aria-busy`
  on the in-flight target is available if latency ever warrants one.

## Considered options

- **A real SPA / client router (rejected):** directly contradicts ADR-0002; breaks
  SEO/social-preview for non-JS crawlers, which is the entire reason this project is server-rendered.
- **Content-only swap, flip `aria-current` client-side (rejected):** duplicates active-section logic
  on the client, which ADR-0010 rejected; the two-target swap keeps it server-authoritative.
- **Keep `isFragmentRequest` boolean, add a separate nav header/param (rejected):** `X-Alpine-Target`
  already carries the intent; inventing a parallel signal is redundant.
- **Header-nav-only boosting (rejected):** clicking an article headline would full-reload — the one
  flow (browsing news) where the instant feel matters most.
- **Live-updating OG/meta on swap (rejected):** no client reads them; pure dead code.

## Consequences

- The public `<nav>` in `base.html` becomes a named block (`{{define "site_nav"}}`) so it can be
  rendered standalone into a fragment; the fragment renderer must emit **two** blocks
  (`main-content` + `site_nav`) concatenated, not just one.
- Every public content template must expose its content under `#main-content` carrying
  `data-page-title`, and set `ActiveNav` as today (ADR-0010) — the value now also drives the
  swapped-in nav highlight.
- Fragment dispatch is centralized on `X-Alpine-Target`; new swappable regions register by id
  rather than by adding another boolean branch.
- SEO, OpenGraph, and the JS-off guarantee (ADR-0002/0010) are unchanged: every URL still returns a
  complete server-rendered page to any client that doesn't run the boost JS.
