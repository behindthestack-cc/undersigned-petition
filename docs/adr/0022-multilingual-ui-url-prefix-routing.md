# Multilingual UI: URL-prefix routing and per-request locale resolution

The site gains a **multilingual UI** — every string the *app* authors (nav, forms, buttons,
validation errors, static copy, transactional email, admin) is translatable, in **English
(default), German, and French**. What a *human* authored — the **Petition Body** and its versions,
**Articles**, and **Signature** free-text (name / country / profession / comment) — stays in its
original language for now. That boundary is the whole scope line: *app-authored strings translate;
user-authored entities don't.* **Entity translation is firmly on the roadmap**, and that firmness
drives the routing decision below.

Resolves Open Question #1 (site language / i18n). The translation *machinery* (catalog, `$.T`,
plurals, coverage checks) is ADR-0023; this ADR is about **where the locale comes from and what the
URLs look like**.

## Decision

**Locale is a path prefix on every public route; a single middleware resolves it.**

- **URL-prefix, not cookie-only.** Each locale is a distinct URL: `/en/news`, `/de/news`,
  `/fr/news`. Chosen over a cookie-decides-chrome scheme (one URL, `lang` cookie) specifically
  **because entity translation is committed**. A cookie scheme is simpler *today* (the indexable
  content isn't translated yet, so `/de` and `/fr` have nothing distinct to rank for), but migrating
  cookie→URL later means shifting every URL, adding 301s, and designing the locale seam twice.
  Paying the URL-prefix cost once, now, is cheaper than a later migration. See *Considered options*.
- **Prefix everything, English included.** `/en/…` is not special; it carries a prefix like the
  others. Uniform routing (one pattern, no English-as-special-case in routing, hreflang, or the
  switch), honest `x-default`, and English is already a first-class namespace for when entities land.
  Cost accepted: uglier English URLs (`/en/news`), a non-issue for a petition site.
- **`/` is the one smart redirect.** The bare root is not a page; it **302**s to the resolved
  locale, in order: (1) a `lang` cookie if the visitor has *explicitly* switched before, else
  (2) `Accept-Language` (de/fr/en), else (3) English. On any prefixed page the **URL is the sole
  source of truth** for locale — never the cookie — so there is no ambiguity.
- **Bad or missing prefix → 404, not redirect.** `/xx/news`, or any bare page path like `/news`
  with no prefix, is **404 Not Found**. We are **pre-launch**: there are no legacy bare URLs to
  preserve, so we build no redirect-from-bare-path machinery. Redirecting instead would only mask
  typos and manufacture soft-404 duplicates for search engines. `/` is the *only* unprefixed page
  entry point.
- **One middleware owns all URL-awareness.** It matches the leading segment against the locale
  registry (ADR-0023), strips it, stashes the resolved locale in the request `context`, and hands
  off to the existing handlers — which read locale from context, never from the URL. This is the
  seam that made the "cookie now, URL later" migration survivable and keeps the rest of the code
  routing-agnostic; **the bulk of the i18n work (catalog, `$.T`, translating strings) does not
  depend on URL-vs-cookie at all** — only resolution, route forking, and the switch do.

### What is and isn't prefixed

- **Prefixed** — every human-facing HTML/form route: `/{lang}/`, `/{lang}/sign`,
  `/{lang}/confirm`, `/{lang}/confirm/resend`, `/{lang}/withdraw`, `/{lang}/privacy`,
  `/{lang}/contact`, `/{lang}/news`, `/{lang}/news/{slug}`, and `/{lang}/count` (the count fragment
  renders localized text — "X people have signed" — so it is locale-bound).
- **Not prefixed** — locale-agnostic infrastructure: `/static/`, `/uploads/`, `/robots.txt`,
  `/sitemap.xml`, and **all `/admin/…`**.

### Admin locale is separate (cookie, not URL)

Admin is login-gated, never indexed, single operator — the entire SEO/hreflang rationale for
URL-prefixing evaporates, so admin is **not** prefixed. Admin locale is a **cookie-backed operator
preference**, toggled from the admin topbar (default `Accept-Language` → English). It has **zero
effect on what supporters receive**: a supporter's email language comes from *their* browsing
locale, never the admin's.

### Email locale is captured and persisted with the job

Transactional email sends off-request in the worker, minutes-to-hours after signing, when the
supporter's locale no longer exists. So:

- The supporter's locale (from the URL prefix they signed under) is captured at enqueue time and
  stored as a **first-class `locale` column on `email_jobs`** — a dispatch axis exactly like `kind`
  (the worker selects `(kind, locale) → template`). Not folded into the `payload` JSON.
- **Fallback English** for unknown/missing locale (legacy job, bypass-created signature with no
  browsing context).
- **Links inside the email are locale-prefixed too** (`/de/confirm?token=…`, `/de/withdraw?…`), so
  clicking through keeps the supporter in their language. Same captured locale drives template and
  links.

### SEO tag set (emitted now, despite identical bodies)

Because locales are distinct URLs, the search-engine plumbing has a correct shape, emitted **now**
even though the body is currently identical across locales — it's the correct signal today (stops
the identical-body case reading as duplicate content) and becomes fully honest when entities are
translated, with no rework:

- **`<html lang>` dynamic** (BCP-47: `en`/`de`/`fr`).
- **hreflang cluster on every page** — `en`, `de`, `fr` alternates + `x-default` → English. Declares
  the three URLs as translations of each other.
- **Self-referential canonical** — `/de/news`'s canonical is `/de/news`, *not* English.
  Canonicalizing all three to English would tell search engines to drop `/de` and `/fr`; self-canonical
  + hreflang is the standard pairing.
- **sitemap.xml lists all three** per page, each `<url>` carrying `xhtml:link` hreflang annotations.
- **OpenGraph** — `og:locale` per page (`en_US`/`de_DE`/`fr_FR`) + `og:locale:alternate`; the *fixed*
  meta (site title, `og:site_name`) translated; the **body-derived `MetaDescription` left
  untranslated** (it's the entity, deferred).

### The `lang` cookie does not require a consent banner

`CONTEXT.md` holds "No analytics → no cookie banner" as load-bearing. The `lang` cookie does **not**
break it: a language preference set by a user's explicit action is a *strictly-necessary / functional*
cookie, exempt from consent under ePrivacy — same category as the existing `csrf_token` cookie. Two
constraints keep it exempt, and are part of this decision:

1. **Set only on an explicit switch**, never silently on first visit. First-visit language comes from
   the `Accept-Language` *header* (no cookie); the cookie is written only when the user *chooses*.
2. **Purely functional** — name `lang`, value is the locale code only, `SameSite=Lax`, no PII, no
   identifier, no cross-site anything.

## Considered options

- **Cookie decides chrome, single URL (no prefix) — rejected.** Simpler today and SEO-neutral while
  only chrome is translated, but entity translation is committed, and the cookie→URL migration then
  costs a site-wide URL shift, 301s, and designing the locale seam twice. URL-prefix pays that cost
  once, now.
- **Bare English at the root (`/news` = English, only `/de` `/fr` prefixed) — rejected.** Prettier
  English URLs, but makes English an asymmetric special case in routing, hreflang, and the switch,
  and leaves English squatting at the root instead of owning a namespace for when entities arrive.
  SEO-neutral vs. prefix-everything (Google supports both), and pre-launch there's no ranking English
  content to protect, so the tie breaks on engineering uniformity.
- **`Accept-Language` only, no persistence, no switch — rejected.** A language switch was an explicit
  requirement; header-only offers no way to override the guess.
- **Redirect bare/unknown paths to default instead of 404 — rejected.** Masks typos and manufactures
  soft-404 duplicates. Pre-launch, nothing to preserve.
- **Email locale in the `payload` JSON instead of a column — rejected.** Locale is a dispatch axis
  like `kind`; a column keeps `(kind, locale) → template` selection legible and queryable.

## Consequences

- **Schema:** `email_jobs` gains a `locale` column.
- **A locale-resolution middleware** fronts the mux; handlers read locale from `context`. The
  existing `http.ServeMux` route table moves under a `/{lang}/` shape for public routes; admin,
  static, uploads, robots, and sitemap stay as-is.
- **The switch is a full-page navigation, not boosted** (ADR-0023 covers the switch UI and why it
  opts out of alpine-ajax fragment swaps).
- **Entity translation, when it lands, reuses this routing** unchanged — it only adds *translated
  content* behind the already-forked URLs, at which point the hreflang cluster becomes fully honest.
- **`Locale`, `Locale Prefix`, `Language Switch` join the ubiquitous language** (CONTEXT glossary).
