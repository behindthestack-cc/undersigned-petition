# Context

A public site for **one** petition. Supporters **sign** it; an **admin** reviews, moderates,
publishes, and exports signatures. Server-rendered Go + Alpine.js, SQLite, single VPS.

This file is the domain glossary. Use these exact terms in code, issues, and docs — don't drift
to synonyms. Load-bearing decisions live in `docs/adr/`. Unresolved items are in
[Open Questions](#open-questions) at the bottom.

## Glossary

### Core entities

- **Petition** — the single campaign this whole site exists for. There is exactly one. Has an
  editable **Petition Body**, an optional **Goal**, and an open/closed state.
- **Petition Body** — the statement supporters endorse. Admin-editable through the UI and
  **versioned**: every edit creates a new **Petition Version**. The public page renders the
  current version.
- **Petition Version** — an immutable revision of the Petition Body (text + timestamp). Each
  **Signature** stamps the Petition Version it was signed under, so "what did this person
  endorse?" is always answerable.
- **Goal** — an optional target signature number. When set, the public page shows a progress
  display ("X of Y"); when unset (null), it shows a bare counter ("X people have signed").
- **Signature** — one person's act of signing. Fields: **name**, **email** (both required);
  **country**, **profession**, **comment**, **Publish Consent** (all optional). Carries a
  **Signature Status**, a **Verification Method**, a **published** flag, and a Petition Version
  stamp.
- **Supporter** — a person who has created a Signature.
- **Admin** — the single operator. Authenticates with email + password (argon2id) behind a
  login gate. No second admin, no SSO, no roles.

### Signature fields & visibility

- **Publish Consent** — the optional checkbox by which a Supporter agrees their name, country,
  profession, and comment *may* be shown publicly. Necessary but **not sufficient** for public
  display.
- **Published** — an admin-set flag putting a Signature on the public list. **Public visibility
  requires `Publish Consent == true AND published == true`** (the two gates). Publication is
  **all-or-nothing per Signature** — a problematic comment means the whole Signature stays
  unpublished (it still counts; it just isn't shown).
- **Email** — never public under any circumstances. Used for verification, dedupe, admin
  contact, and the admin CSV export only.
- **Public Signature** — the projection of a Signature shown on the public list: name, country,
  profession, comment — and **no email, structurally** (its type has no Email field). The only
  shape allowed to cross into public rendering, so the Email invariant can't be violated by a
  careless template. See ADR-0013.
- **country / profession** — **free text**, length-capped, server-validated. (Consequence: no
  reliable aggregation "by country.")

### Signature lifecycle

- **Signature Status** — the **verification lifecycle**, one of:
  - **pending** — created, awaiting email confirmation. Not counted.
  - **confirmed** — email verified (or bypassed; see Verification Method). Counted (unless
    rejected).
  - Rejection is **not** a status value — it is a separate axis (see **Rejected**). Status and
    rejection are orthogonal: a Signature can be rejected while `pending` *or* `confirmed`. See
    ADR-0017.
- **Rejected** — the **moderation axis**, independent of Signature Status: a nullable
  `rejected_at` timestamp (`NULL` = not rejected). Set by **Reject**, cleared by **Un-reject** —
  the lifecycle status underneath is never touched, so Un-reject needs no guessing. A rejected
  Signature is **frozen**: excluded from the Confirmed Count and public list, its confirmation
  link is inert (a no-op), and re-signing gets the *already-on-file* notice — but its `status` and
  tokens are preserved so Un-reject cleanly **thaws** it.
- **Email Verification** — double opt-in. A Signature is created `pending` and a
  **Confirmation Token** is emailed; clicking it makes the Signature `confirmed`.
- **Signature Dedupe** — **email is the dedupe key**: one address yields at most one live
  Signature. A re-submission never creates a second row while a `pending`, `confirmed`, or
  `rejected` Signature exists for that email. Behaviour per prior state, all behind the
  **Uniform Sign Response** (the page looks identical in every case):
  - **pending** → re-send the Confirmation email (this *is* the "resend" affordance).
  - **confirmed** → email an *already-signed notice* to that address (no DB change).
  - **rejected** → email a neutral *already-on-file notice*; **never resurrect** — Reject is
    final against that address, so a moderated Supporter cannot re-sign their way back in.
  - **withdrawn** → there is no row to match (Withdrawal purged the email), so the re-signer is
    indistinguishable from a newcomer and a fresh `pending` Signature is created. This is a
    correct consequence of erasure, not a bypass.
- **Verification Method** — how a `confirmed` Signature became confirmed: **email** (normal) or
  **bypassed** (created while the **Verification Bypass** toggle was on). Bypassed rows are
  marked so they never silently dilute the verified count.
- **Verification Bypass** — an admin toggle that turns off Email Verification for testing.
  Works in any environment, defaults OFF. While on: Signatures are created directly as
  `confirmed` with Verification Method = bypassed, the action is **audit-logged**, and a loud
  warning banner is shown in the admin.
- **Confirmed Count** — the public headline number. Invariant:
  `confirmed_count == COUNT(status='confirmed' AND rejected_at IS NULL)`. Cached as a **column on
  `petitions`** (not a live `COUNT(*)` per request, and not in-process state — it survives restart),
  so **every** count-mutating path (confirm, reject, un-reject, withdraw, purge, bypass-create) must
  adjust it respecting **both** axes. Always **≥** the number of publicly shown names (which is the
  consented + published subset). See ADR-0017.

### Admin actions on a Signature

- **Reject** — admin moderation. A **reversible soft-delete**: sets `rejected_at`, PII and the
  underlying Signature Status are retained, the Signature is excluded from the Confirmed Count and
  public list (**frozen** — see **Rejected**), and it can be un-rejected. Audit-logged. Distinct
  from **Withdrawal**.
- **Publish / Unpublish** — toggles the published flag (subject to the consent gate).
- **Publishability** — the **derived predicate** "may this Signature be published *now*":
  `publish_consent AND status='confirmed' AND rejected_at IS NULL`. When false it carries a
  **reason** from a small closed set (`no-consent | pending | rejected`). Defined **once** (a
  shared helper) so the server guard and the admin templates can't disagree — the historic
  doomed-Publish-button bug was exactly this predicate drifting between SQL and template. The
  admin surfaces non-publishability instead of failing on it: a **faux-disabled** Publish button
  (grayed, `aria-disabled`, no form so it can't submit) with the reason as a **tooltip**
  (hover/focus/click) — rendered only for the two non-frozen reasons (`no-consent`, `pending`).
  A **rejected** Signature stays **frozen** (see **Rejected**): Un-reject only, no Publish button.
  A single-publish request that still reaches the guard (only possible by circumventing the grayed
  UI) gets **one clear error**; **Bulk Actions** publish is lenient instead — it **skips**
  ineligible rows, publishes the rest, and **reports** published/skipped counts. See ADR-0021.
- **Bulk Actions** — publish/unpublish and reject/un-reject across a selection. Each row's change
  is written as its own audit-log entry. Bulk publish skips rows that fail **Publishability** and
  reports the published/skipped tally rather than failing the whole batch.

### Supporter rights (GDPR)

- **Withdrawal** — a Supporter's self-service erasure. A **durable, hashed Withdrawal Token**
  embedded in the confirmation email links to a page that **purges PII** (name, email, country,
  profession, comment) and leaves a **Tombstone**, and **decrements** the Confirmed Count.
  Distinct from Reject (Reject keeps PII and is reversible; Withdrawal destroys PII and is not).
- **Tombstone** — the anonymized remnant of a withdrawn (or purged) Signature: records that a
  Signature existed and was removed at time T, with no personal data. Exists so totals reconcile
  and the count's integrity is provable.
- **Purge** — a manual, admin-invoked bulk PII deletion for data-retention compliance (keep
  until delivered + grace window, then purge). Behind a heavy typed-confirmation dialog;
  irreversible; audit-logged. There is **no** automatic/scheduled purge.

### Tokens

- **Confirmation Token** — long random opaque value, stored **hashed**, **single-use**, ~7-day
  TTL; "resend" offered on expiry. Confirms a pending Signature.
- **Withdrawal Token** — long random per-Signature secret, stored **hashed**, **durable** (valid
  for the life of the Signature), delivered in the confirmation email. Using it triggers
  Withdrawal.

### Content (CMS)

- **Article** — a single published piece tied to the petition topic ("how it's going," related
  content). WYSIWYG-authored (sanitized on save), supports **one optional image**
  (served from `/uploads/`). Has a **draft / published** state and a **slug**-based URL frozen on
  publish. Its content is **staged**: an editable **Working Copy** the admin edits vs. a
  **Published Copy** the public renders (see below). **No public comments.** The **Body is
  required**: it must contain visible text after sanitizing — whitespace- or markup-only (e.g.
  `<br>`, `&nbsp;`) does not count. An Article **cannot be saved or published with an empty Body**,
  so a published Article always has content. (Named **Article**, not "Update" or "Post" — "update"
  collides with the software sense of updating a record / an **audited mutation**'s "content edit,"
  and "Post" collides with HTTP POST. Article collides with neither.)
- **Working Copy** — the editable content of an Article (title + body + image) the admin edits.
  Every editor action mutates it; it is **invisible to the public**. See **Commit-on-every-action**.
- **Published Copy** — the snapshot of an Article's content the public renders by slug. Overwritten
  **atomically and whole** (title + body + image together) on **Publish** — never partially. A
  Draft has no Published Copy yet. See ADR-0019.
- **Publish / Publish changes** — promotes the Working Copy → Published Copy as one whole-content
  unit (validating title + visible body). On **first** publish it also freezes the **slug** and
  **first-published-at**. Button reads *Publish* for a Draft, *Publish changes* when Published +
  dirty, and is inert when Published + up-to-date (nothing to promote).
- **Unpublished changes** — a **derived axis**, not a status value: `Working Copy ≠ Published
  Copy`. `status` stays `draft | published`; "dirty" is computed, surfaced with a badge/marker so
  the admin knows the public still sees the older Published Copy. Orthogonal to status, the same
  way **Rejected** is (ADR-0017).
- **Discard changes** — resets the Working Copy ← Published Copy (whole content), returning the
  Article to Published + up-to-date. Available **only** when Published + dirty (a Draft has nothing
  to revert to). Light confirm; an **audited mutation**.
- **Commit-on-every-action** — the edit-screen invariant that **every** action (Save, Publish,
  image upload) first commits the current Working Copy, so there is never unsaved-but-visible
  editor content after an action — no action can silently discard edits. See ADR-0019.
- **first-published-at / last-published-at** — an Article's two publish timestamps.
  **first-published-at** freezes on first publish and drives **News** order (+ the slug freeze);
  **last-published-at** moves on every promotion, for an "updated on" display. Publishing a
  correction does **not** re-order News.
- **News** — the public, reverse-chronological, paginated **index of Articles** (the `/news`
  section). "News" is the section; an **Article** is one entry in it.
- **Site Header** — the single global public navigation bar in `base.html`, shown on every
  **non-admin** page (never alongside the admin topbar). Contents: a **"Petition"** wordmark linking
  home (`/`) plus links to **News** and **Contact**. The current section is marked from a
  server-set **ActiveNav** value. See ADR-0010.
- **ActiveNav** — a per-page string (`petition` / `news` / `contact`) set by the handler and
  rendered into the **Site Header** so the current section shows as active (`aria-current="page"` +
  accent underline). Server-side only, no JS. An Article page reports `news`.
- **Contact** — the `/contact` section. Currently a styled **placeholder** page ("coming soon"); a
  contact form is planned to drop into it later. Present as a real navigable URL, not a dead link.

### Internationalization (i18n)

The **UI** is multilingual: **English (default), German, French**. The scope line is
*app-authored strings translate; user-authored **entities** don't (yet)*. See ADR-0022 (routing)
and ADR-0023 (mechanism).

- **Locale** — one of the supported languages (`en` / `de` / `fr`), BCP-47. The set lives in **one
  ordered registry** in Go (English default); adding a locale = add the tag + its YAML file.
- **Locale Prefix** — the leading path segment that carries the locale on every public route
  (`/de/news`). A middleware resolves it into the request context; on a prefixed page the **URL is
  the sole source of truth** for locale. `/` 302-redirects to the resolved locale (explicit-choice
  cookie → `Accept-Language` → English); a bad/unknown prefix is **404** (pre-launch, nothing to
  preserve). **Admin is not prefixed** — it rides a cookie instead.
- **Translatable UI String** — any string the *app* authors: nav, forms, buttons, validation
  errors, static copy, transactional email, admin. Localized **only at the web edge** (handlers +
  templates); domain/service/store stay **language-blind**. The one bare-English exception is the
  generic `"internal server error"` (500).
- **Translatable Entity** — content a *human* authored: **Petition Body** (+ versions),
  **Articles**, **Signature** free-text (name/country/profession/comment). **Deferred** — stays in
  its original language for now, but firmly on the roadmap (which is *why* routing is URL-prefixed).
- **Snippet Catalog** — one embedded **YAML file per locale** (`en.yaml`/`de.yaml`/`fr.yaml`),
  dotted area-namespaced message IDs (`nav.news`, `sign.submit`), rendered via **go-i18n**
  (CLDR plurals). A **startup coverage check** (+ CI test) makes the app **refuse to start** if any
  locale is missing a key — missing translations fail loudly, never silently fall back.
- **`$.T`** — the per-request translate helper. Every page-data struct embeds a **`Loc`** value
  (request `Lang`, localizer, number printer); templates call `{{$.T "nav.news"}}` and
  `{{$.Lang}}`, always via `$.` (root) so it survives `{{range}}`. Named interpolation
  (`{{.count}}`) lets translators reorder variables. Numbers and dates are localized too (numbers
  via x/text; dates via catalog-driven month names + format string).
- **Language Switch** — the control that changes the public UI locale. On the **Site Header** it is
  a **dropdown**: a globe icon + current locale **code** (`🌐 DE`) trigger opening a panel of full
  **endonym** links (`English / Deutsch / Français`), each pointing at the current path under its
  locale prefix. Real crawlable `<a href="/de/…">` links, a **full-page navigation, not boosted**
  (switching changes `<html lang>`/title/meta outside the alpine-ajax fragments), refreshing the
  `lang` cookie server-side. **Progressive enhancement**: the markup renders the panel as the *open*
  list of links; Alpine collapses it into the dropdown on init, so with JS off it degrades to a
  plain inline endonym bar. Scales to a growing locale set without crowding the header. The **admin
  topbar** keeps its own, unrelated switcher — a native `<select>` that POSTs to `/admin/locale`
  (admin is cookie-based, not URL-prefixed). See ADR-0029.
- **Email Locale** — the supporter's locale, captured at sign time and stored as a first-class
  **`locale` column on `email_jobs`** (a dispatch axis like **Email Kind**); the **Worker** selects
  `(kind, locale) → template` and builds locale-prefixed links. English fallback.

### Operations

- **Audit Log** — append-only, tamper-evident record of every **Audited Action**. Admin-only;
  never public.
- **Audited Action** — an admin action that must leave an Audit Log entry. Two kinds:
  - **audited mutation** — changes state (Reject/Publish, settings incl. Verification Bypass and
    Goal, open/close, content edits, login + failed logins, bypassed-signature creation). The
    audit entry is written in the **same transaction** as the change, so a state change without
    its log entry is not representable.
  - **audited read** — changes nothing (currently only **Export**). Audited, but with no
    transaction to be atomic with.
- **Export** — admin CSV of Signatures (full fields incl. Email). Default scope = `confirmed`,
  not `rejected`, Verification Method `email`. The petition's deliverable. Audited.
- **Mailer** — the interface all transactional email goes through. Implementation: **Amazon
  SES** (EU region) reached over its **SMTP** endpoint (Go `net/smtp`, STARTTLS), configured from
  the environment. The interface exists so the provider can be swapped without code churn. When SMTP
  is **unconfigured**, a no-op **logMailer** logs instead of sending, so local dev works without a
  real provider; a **partial** configuration fails startup rather than silently dropping mail. See
  ADR-0024.
- **Email Job** — a durable row in a SQLite-backed job queue, enqueued in the same transaction as
  the Signature it serves, processed by a background goroutine **Worker** with retries, so a
  process restart never loses a confirmation email. Also load-bearing for the **Uniform Sign
  Response**: moving the send off the request path removes the one timing difference large enough
  to script against (see ADR-0007). Carries an **Email Kind**.
- **Email Kind** — the closed, typed vocabulary (`domain.EmailKind`) the **Worker** dispatches on,
  each value mapping 1:1 to a **Mailer** method: **confirmation**, **already_signed**,
  **already_on_file**. Producers enqueue through one typed path, so an unknown kind can't be
  produced. Distinct from the **suppression kind** below: they share two string values by
  coincidence, not identity — `confirmation_resend` is a suppression kind only and is never an Email
  Kind. See ADR-0014.

### Anti-abuse

- **Rate Limit** — per-IP and per-email throttling on the submit and login endpoints; kills bulk
  junk and email-bombing.
- **Honeypot** — a hidden form field real users leave empty; filled submissions are silently
  dropped. (CAPTCHA is held in reserve, not built.)
- **Signature Enumeration** — the threat that an attacker probes the submit endpoint with a list
  of emails and reads back, from the page's response, which ones already signed. Because signing
  reveals a political opinion (GDPR special-category data), "did email X sign?" is itself the
  sensitive fact. Defended by the **Uniform Sign Response**.
- **Uniform Sign Response** — the invariant that the submit endpoint's on-page response is
  identical in wording, shape, **and timing** whether the email is new, `pending`, or already
  `confirmed`. All information that differs by case travels **only** in the email sent to that
  address (which only the inbox owner can read). The page never reveals whether an email already
  signed. (Implication: duplicate-signature feedback is an emailed notice, never an on-page one.)
- **Notice Suppression** — because the Uniform Sign Response means "always behave identically"
  (in practice, always try to email the submitted address), and the attacker chooses that
  address, an unthrottled notice becomes an email-bomb amplifier aimed at a known supporter. So
  the **already-signed / already-on-file notice and the `pending` resend are sent at most once
  per email per cooldown window**; further re-submits silently send no mail. This is distinct
  from the **Rate Limit** (which throttles endpoint acceptance): suppression governs whether a
  *mail* goes out. Both are invisible to the page — it returns the identical response regardless.
  Keyed by a **suppression kind** (`confirmation_resend`, `already_signed`, `already_on_file`) —
  a separate vocabulary from **Email Kind** and still a bare string, though at the notice site the
  key is derived from the typed Email Kind so the two can't drift. See ADR-0014.

## Architecture (load-bearing)

- **Go + `html/template` + Alpine.js**, single static binary, server-rendered for SEO/OG.
- **SQLite (WAL) + Litestream** off-server backup; image uploads on the VPS persistent disk.
- **Single VPS**, **Caddy** reverse proxy (auto-TLS), CSRF tokens on all forms, secure session
  cookies, strict CSP, secrets via env.
- **EU data residency** (VPS, SES region, Litestream bucket). No analytics → no cookie banner.

Recorded in `docs/adr/`: 0001 SQLite-not-Postgres · 0002 Go+Alpine-not-SPA · 0003 two-gate
publication · 0004 Reject (soft-delete) vs Withdrawal (erasure) · 0005 versioned Petition Body ·
0006 SES-behind-Mailer · 0007 duplicate-feedback-by-email (anti-enumeration) · 0008
Tailwind/Alpine AJAX design system · 0009 audited-mutation runner (audit owned by a seam) · 0010
public site navigation (global header + server-set ActiveNav) · 0011 interfaces earn their place by
narrowing · 0012 authenticated/CSRF POST behind a registration-time decorator · 0013 PublicSignature
projection type (Email can't leak to the public list) · 0014 email-kind vocabulary (typed
`EmailKind` in `domain`, one enqueue path) · 0015 utility-first templates + minimal `@apply` core
(refines 0008: styling moves into templates as Tailwind utilities; tokens in `@theme`;
buttons/badges/`.article-body` stay) · 0016 boosted public navigation · 0017 rejection is a
separate axis from status · 0018 admin decorator parses multipart · 0019 staged Article content
(Working Copy vs Published Copy; commit-on-every-action) · 0021 Publishability is one shared
predicate (guard + templates), surfaced as a faux-disabled button + reason, not a doomed control ·
0022 multilingual UI: URL-prefix routing + per-request locale resolution (app strings translate,
entities deferred; en/de/fr; `/` redirect, 404 bad prefix; admin+email locale) · 0023 UI translation
mechanism (go-i18n + per-locale YAML catalog; embedded `Loc`/`$.T`; loud-on-missing coverage check) ·
0024 real Mailer: SES over SMTP (`net/smtp`, STARTTLS-only), env-configured all-or-nothing with
logMailer fallback and hard-fail on partial config; multipart HTML+text bodies · 0025 `.env` loading
via godotenv (non-override: real env wins; `.env` git-ignored, optional).

## Deferred (decided: later, not unknown)

CAPTCHA · PDF deliverable · RSS feed · scheduled Articles · admin 2FA · SES bounce/complaint
(SNS) handling · **admin-editable SMTP config** (set-once infra config; env-only for now, DB-backed
source can be added later behind the Mailer interface, see ADR-0024) · **email-job max-attempts /
dead-letter** (the queue retries forever today; a genuinely-undeliverable address or full SES sandbox
loops indefinitely — a give-up policy is a queue concern, see ADR-0024) · multiple images per
Article · admin IP allowlist · **entity translation** (Petition
Body, Articles, Signature free-text — firmly on the roadmap; UI routing is URL-prefixed *now* so it
lands without a URL migration, see ADR-0022) · **multiple admins** (a stated
future direction; makes the single mutable Article **Working Copy** a concurrent-edit hazard —
needs optimistic concurrency/locking, see ADR-0019; the Audit Log already records `actor`).

## Open Questions

Everything left unresolved during design. Resolve before the code that depends on it.

1. **Closed-petition public state** — agreed that an admin can **close** the Petition (freezes
   signing, shows a delivered state), but the exact UX/copy of the closed page is undefined.
2. **Transactional email copy** — the actual templates for the confirmation email (with the
   embedded Withdrawal Token link) and any follow-up mail. Now authored per locale (en/de/fr),
   selected by **Email Locale** (ADR-0022/0023).
