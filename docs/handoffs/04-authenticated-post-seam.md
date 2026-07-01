# Handoff 4 — An "authenticated, CSRF-checked POST" seam (Worth exploring)

**Move the repeated ParseForm + CSRF + admin-auth preamble behind one seam so a handler cannot run without it.**

## Problem (security-critical convention repeated by hand)

Every admin/sign POST inlines the same 4-step preamble before its real work:

1. `r.ParseForm()`
2. read `csrf_token` from form
3. read `csrf_token` from cookie
4. compare, `403` on mismatch — then `requireAdmin` for admin routes

The CSRF compare is copy-pasted inline rather than living behind `requireAdmin` or a wrapper. ~36 auth/CSRF sites
across the web package. Examples:

- `adminBulkAction` (`internal/web/moderation.go:85-90`)
- `adminModerationAction` (`internal/web/moderation.go:181-186`) — already factors the single-signature case
- `handleSign` (`internal/web/handler.go:310-315`)
- `handleResend` (`internal/web/handler.go:507-512`)
- plus `petition_admin.go`, `bypass.go`, `purge.go`, `updates.go`

A handler that forgets the CSRF compare is a silent hole, and there's no single place to test the check.

Deletion test **passes**: a wrapper concentrates the check; today it's smeared across handlers.

## Solution direction

A wrapper/decorator that performs ParseForm + CSRF + (optionally) admin auth and hands the handler a validated
request (admin email already in hand). Handlers registered behind it structurally cannot run without the check.
`adminModerationAction` is a partial precedent — generalise it.

Grilling questions:
- One wrapper for "authenticated admin POST" and a variant for the public `/sign` (CSRF but no auth)?
- Where does honeypot + rate-limit fit relative to CSRF for `/sign`? (Order matters for the Uniform Sign Response —
  see CONTEXT.md; honeypot currently runs *before* CSRF so bots get the uniform 200.)
- Test surface: one CSRF/auth test instead of per-handler coverage.

## Wins

Security check enforced at the seam · one place to test CSRF handling · handlers shrink to their actual work ·
deletion test passes.
