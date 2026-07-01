# Handoff 2 — A page-view assembler for signatures & public names (Strong)

**Fold the copied pagination arithmetic and fragment-rebuild blocks into one deep view assembler.**

## Problem

The same "turn a filter into render-ready, paginated page data" work is copied across handlers, and a mutation
handler re-derives the whole list view by hand.

- **Pagination math `(total + perPage - 1) / perPage` + prev/next clamping, copied ×5:**
  `internal/web/handler.go:253` (public names) and `handler.go:352` (sign error path) ·
  `internal/web/moderation.go:143` (bulk action rebuild) · `internal/web/signatures.go:82` (list) ·
  `internal/web/updates.go:304`.
- **Fragment rebuild duplication:** after a bulk action, `moderation.go:126-164` re-lists signatures, fetches
  stats, builds `sigRows`, does pagination, and renders — a near-verbatim copy of `adminSignatureList`
  (`signatures.go:54-121`).
- **Public-page assembly triplicated:** `publicPage` (`handler.go:234-284`), the `handleSign` validation-error
  re-render (`handler.go:321-367`), and `renderSubmitted` (`handler.go:402-421`) each rebuild the full
  `publicPageData` (names, pagination, meta, siteURL).

Deletion test **passes**: extracting one assembler concentrates the pagination + page-assembly logic that's
currently smeared across the web layer.

## Solution direction

A deep assembler that maps a filter (and page) to render-ready page data — list + stats + pagination + rows folded
inside. Handlers keep only what differs: parse input, then choose fragment vs full page. Likely two assemblers (or
one parameterised): the admin signatures view and the public page/names view.

Grilling questions:
- Does the assembler live in `web` (view concern) or `service` (once store-type leakage from Handoff 5 is fixed)?
- Fragment vs full-page is the one real branch left in handlers — keep it there.
- What's the test surface — assemble-from-filter without an HTTP round-trip?

## Wins

Locality: pagination bug fixed once · testable without `httptest` · bulk handler stops re-deriving the list ·
leverage: one assembler, 4–5 call sites. Note: `handleSign` orchestration is currently covered end-to-end
(`handler_test.go`, `dedupe_test.go`, `ratelimit_test.go`), so this is low-risk.

Related: pairs naturally with Handoff 5 (store-schema leak) — a service-owned view type makes the assembler cleaner.
