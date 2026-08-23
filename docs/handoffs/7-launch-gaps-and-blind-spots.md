# Handoff: launch gaps & blind spots (2026-07-17)

Domain model in `CONTEXT.md` is ~fully implemented (sign/confirm/dedupe/withdraw,
reject/publish + bulk, versioned body, bypass, purge, audit, articles/news staged
content, CSV export, i18n en/de/fr, email queue+worker, rate-limit/honeypot/
suppression, SEO). What's left:

## Missing functionality (still on the plan)

- **Contact form** — `/contact` is a hardcoded "coming soon" placeholder (`contact.go`). Form planned, not built.
- **Closed-petition UX/copy** — Open Question #1 unresolved. `renderClosed` exists but copy/state thin.
- **Entity translation** — deferred; UI is trilingual but Petition Body / Articles / Signature free-text stay original-language. Biggest functional gap.
- **Email dead-letter / max-attempts** — queue retries forever; undeliverable addr / SES sandbox loops indefinitely.
- **SES bounce/complaint (SNS)** — none. Reputation + retry risk.
- Deferred-by-design: CAPTCHA, PDF deliverable, RSS, scheduled Articles, admin 2FA, multi-image, IP allowlist, multiple admins, admin-editable SMTP.

## Blind spots

1. **No deploy/ops artifacts** (launch blocker) — arch mandates Caddy + Litestream + systemd + EU residency; repo has none (no Caddyfile, Litestream config, unit, restore runbook). Backups load-bearing but unwired.
2. **No confirmed_count reconcile/repair** — cached SQLite column mutated by ~6 paths; any bug → silent drift, no self-heal/verify tool. (Doc drift: CONTEXT says "in memory," impl is a column — survives restart, fine.)
3. **No scheduled purge** — GDPR retention relies on admin manually purging. Compliance risk for special-category data.
4. **Rate limiter in-memory** — resets on restart. OK: email-bomb guard (`notice_suppression`) is DB-backed.
5. **No admin password-reset / lockout recovery** — only CLI `create-dummy-admin.sh`.
6. **No `/healthz`** for Caddy/monitoring.

## Suggested next issues (launch-critical first)

deploy+Litestream artifacts · confirmed_count reconcile · email dead-letter · contact form.
