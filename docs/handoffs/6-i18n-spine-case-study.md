# Case study: implementing #113 (i18n spine)

## What it was

Locale registry + URL-prefix routing middleware + go-i18n Snippet Catalog + a `Loc`
value (`$.T`/`$.Lang`/`$.Num`/`$.Date`) embedded in every public page-data struct,
English-only. Every public template and handler string converted to catalog keys.
~54 files touched, ~1300 insertions.

## Why it took long

- **Blast radius is inherent, not accidental.** URL-prefix routing can't be
  half-migrated — ADR-0022 explicitly rejects dual old/new URLs (soft-404
  duplicates). So the cutover had to touch every public route, handler, and
  template in one pass.
- **New dependency, unfamiliar mechanics.** go-i18n's plural/message-file format
  needed reading library source (YAML unmarshaling, `PluralCount` vs
  `TemplateData`, tag matching), not just docs.
- **~200 test breakages from the routing change** — every `GET /`, `/sign`,
  `/news/...` etc. across 20+ test files needed an `/en` prefix. Mechanical but
  high-volume; needed a scripted pass plus manual sweep for edge cases (query
  strings, backtick string literals, format strings that merely *contain* a
  path-shaped substring).
- **Design landmines discovered mid-flight:** `*int64` Goal field breaking naive
  pointer formatting; admin templates sharing `base.html` with public templates
  (needed an `AdminEmail`/`AdminPage` short-circuit so `$.Lang` never evaluates
  against a struct that has no `Loc`); dev-vs-prod panic/500 semantics for a
  missing catalog key.
- **8-agent parallel code review** at the end (correctness ×3, cleanup ×3,
  altitude, conventions) caught a **real production-breaking bug**:
  transactional email links (confirm/withdraw) weren't locale-prefixed and would
  have 404'd for every supporter — plus 8 more (dropped `<strong>` emphasis on
  the privacy page, redirect dropping query strings, nil-pointer panic in `Num`,
  redundant per-request work, two hardcoded admin links). Fixing and
  re-verifying those was its own pass.

## Would splitting into more issues have helped?

The routing/URL-prefix core itself: no. It's inherently atomic — a
half-prefixed route table is worse than the one-shot cutover.

Where splitting *would* help: separate "prove the mechanism end-to-end" from
"mechanically roll it out everywhere."

1. **Spine + one page.** Registry, middleware, catalog, coverage check, `Loc`
   and its methods, applied to just the smallest public page (contact.html)
   plus routing tests. Small enough to review carefully — and this is exactly
   where the cross-cutting consumers (mailer links, sitemap, admin view-links)
   would surface, at a fraction of the diff size.
2. **Roll out to remaining pages.** sign/public.html, confirm.html,
   withdraw.html, privacy.html, news/article — mechanical repetition of an
   already-proven pattern, lower risk per page, reviewable in parallel.

That split would have caught the email-link regression on a ~200-line diff
instead of a ~2600-line one.

## Files
- `internal/web/i18n/` (new package: registry, catalog, `Loc`)
- `internal/web/locale.go` (middleware)
- `internal/mailer/smtp.go` (regression fix: locale-prefixed links)
- `docs/adr/0022-multilingual-ui-url-prefix-routing.md`,
  `docs/adr/0023-ui-translation-mechanism-go-i18n-yaml.md` (governing decisions)
