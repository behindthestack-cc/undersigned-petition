# Real Mailer: SES over SMTP (net/smtp), env-configured, logMailer fallback

Implements the **Mailer** interface that ADR-0006 left as a stub. Until now `cmd/petition/main.go`
wired `logMailer{}` — a no-op that logs "SES not configured" — so the whole queued/worked email
path (confirmation, already-signed, already-on-file) ran end-to-end but **no mail ever left the
box**. This ADR fixes the transport and the decisions bundled with turning it on for the first time.

## Decision

**Send through the SES SMTP interface using Go's standard `net/smtp`, configured from the
environment, with `logMailer` as the fallback when nothing is set.**

- **SES over SMTP, not the SES API.** `email-smtp.<region>.amazonaws.com:587` is a normal SMTP
  server; `net/smtp` is the stdlib client for it. This keeps the feature **dependency-free** on the
  transport (no AWS SDK) and honours ADR-0006 (mail still goes to SES, EU region). The SES API/SDK
  (SigV4) is deliberately **not** used.
- **STARTTLS only.** `net/smtp.SendMail` upgrades cleanly to TLS via STARTTLS on 587 (SES advertises
  it) and authenticates with `smtp.PlainAuth` over the encrypted connection. Implicit-TLS on 465 is
  **not** supported by `SendMail` (it needs a hand-rolled `tls.Dial` client) and is out of scope; a
  configured port of 465 is **rejected at startup** with a clear message rather than failing
  cryptically at first send. Port stays configurable (587/2587) but the TLS *mode* is fixed.
- **Config source = environment, all-or-nothing.** Required: `SMTP_HOST`, `SMTP_PORT`,
  `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM` (a verified SES identity, also used as the SMTP
  envelope-from). Optional: `SMTP_FROM_NAME` (renders `Name <addr>`), `SMTP_REPLY_TO` (header
  omitted when empty). The **password is a secret and lives in env only** — never in the DB.
- **Selection is "configured ⇒ on", validated loudly at boot.** 0 of the required fields set →
  `logMailer` (correct for local dev). All required set → the SMTP mailer. **Partial config
  (1–4 set, unparseable port, or SMTP on with `SITE_URL` empty) → `log.Fatal`.** "Nothing set" is a
  legitimate state; "half set" is always a mistake in prod, and failing loud beats silently
  swallowing real supporters' confirmation mail — the exact reputation/deliverability failure
  ADR-0006 exists to avoid, but worse (mail never even leaves).
- **Bodies are `multipart/alternative` (styled HTML + plaintext fallback).** HTML-only mail is a
  spam-filter red flag and blank in text-only clients, so every message carries both parts. The
  **final wording is placeholder** for now — real subjects, real links, one clear sentence per kind
  — because the polished transactional copy is the still-open **Transactional email copy** question,
  now authored **per-locale** (en/de/fr) and selected by **Email Locale** (ADR-0022/0023); v1's
  placeholder wording is locale-agnostic and is swapped for the localized catalog later without
  touching the transport or MIME structure decided here. The confirmation email
  embeds two links built from `SITE_URL`: `…/confirm?token=` and the durable `…/withdraw?token=`.
- **`SITE_URL` becomes a Mailer dependency.** The Mailer receives raw tokens
  (`SendConfirmation(address, confirmToken, withdrawalToken)`) and builds the URLs itself, so it
  must know the site's base URL — hence `SITE_URL` is required whenever the SMTP mailer is selected.
- **Failures reuse the existing durable queue unchanged.** The Mailer returns send errors as-is; the
  Worker retries uniformly with its existing backoff. Errors are **not** classified permanent vs
  transient, so a genuinely-undeliverable address (or a full SES sandbox) retries indefinitely and
  logs each attempt. This is accepted for v1 because infinite retry is self-healing once the config
  is fixed or sandbox access is granted; a real **max-attempts / dead-letter** policy is a **queue**
  concern, deferred.

## Considered options

- **SES API via aws-sdk-go-v2 — rejected.** Contradicts the FR's stated scope, adds the AWS SDK, and
  buys nothing over SMTP for our single-VPS, low-volume send path.
- **Support implicit-TLS/465 too — rejected.** Requires a hand-rolled TLS+SMTP client on a
  security-sensitive path for zero functional gain; STARTTLS/587 covers SES fully.
- **Admin-editable SMTP config in v1 — deferred.** SMTP credentials are set-once infra config, not a
  runtime toggle like Verification Bypass. Making them admin-editable would force plaintext secrets
  in SQLite, live-reconfig of a worker injected once at startup, and env-vs-DB precedence rules —
  all avoided by env-only. The Mailer interface means adding a DB-backed source later is
  non-breaking.
- **Fall back to `logMailer` on partial config instead of failing — rejected.** Lets prod boot with
  broken mail and silently drop confirmations; the loud `log.Fatal` is the safer default.
- **HTML-only or plaintext-only bodies — rejected.** HTML-only hurts deliverability; plaintext-only
  was the alternative but the operator chose a styled look, so `multipart/alternative` gives both.

## Consequences

- `cmd/petition/main.go` selects `logMailer` vs the SMTP mailer from env at startup and injects the
  chosen one (plus `SITE_URL`) into the Worker; `logMailer` **stays** as the local-dev fallback.
- New env vars are documented in `.env.example`; the SMTP password is git-ignored (see ADR-0025, the env-loader
  decision) and never persisted to the DB.
- First real send exposes SES **sandbox** limits (ADR-0006): until production access is granted, only
  verified recipients receive mail and everything else retries forever — request access early.
- Final transactional email copy (the **Transactional email copy** open question) and email-job max-attempts/dead-letter
  remain open/deferred and are now tracked as such.
