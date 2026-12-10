# Context

Open-source software for running a public site for **one** petition. Each **Deployment** runs
exactly one; any group can run its own. Supporters **sign** it; an **admin** reviews, moderates,
publishes, and exports signatures. Server-rendered Go + Alpine.js, SQLite, single VPS.

This file is the domain glossary. Use these exact terms in code, issues, and docs — don't drift
to synonyms. Load-bearing decisions live in `docs/adr/`. Unresolved items are in
[Open Questions](#open-questions) at the bottom.

## Glossary

### Core entities

- **Petition** — the single campaign this whole site exists for. There is exactly one. Has an
  editable **Petition Body**, an optional **Goal**, and an open/closed state.
- **Petition Body** — the statement supporters endorse, authored as a **Block Document**.
  Admin-editable through the UI and **versioned**: editing writes a **Working Copy**, and
  **Publish** mints a new **Petition Version** from it. The public page renders the current
  version. (Minting is a deliberate act, not a side effect of typing — see ADR-0038.) Like an
  Article's body, it must hold **Visible Text** to be published.
- **Petition Version** — an immutable revision of the Petition Body (a Block Document +
  timestamp). Each **Signature** stamps the Petition Version it was signed under, so "what did
  this person endorse?" is always answerable. Immutability covers its **Source Locale** document;
  translations of a Version stage and change like any other content (ADR-0034).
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

- **Block Document** — the shape all admin-authored content takes: a JSON envelope
  `{schema, title, blocks[], translation{}}` holding an **ordered array of Blocks**. Stored as one
  **Content Document** per `(entity, stage, **Locale**)`, so adding a language adds **rows, never
  columns**. Both the **Petition Body** and an **Article** body are Block Documents. See ADR-0030.
- **Content Document** — one **Block Document** as stored for one **Translatable Entity** (an
  Article or a **Petition Version**), one stage and one **Locale**, together with its revision and
  who last saved it. Its two stages are the **Working Copy** and the **Published Copy**. Block
  Document names the format; Content Document names the stored unit. *Avoid*: document row,
  content row.
- **Block** — one typed unit of content inside a Block Document, carrying an immutable **UUIDv4
  id** that is shared with its translations — that *is* the link between them, so there is no join
  table. **Array position is the order**; reordering is a splice.
- **Block Type** — the closed vocabulary of Blocks: **Rich Text**, **Heading**, **Image**,
  **Quote**. A Heading is a Block, and `<h*>` is banned from Rich Text — one concept, one
  representation.
- **Text Slot** — a single translatable string inside a Block Document, addressed by a stable
  **Slot Path** (`$.title`, `<block id>.<field>`) and carrying a **Slot Policy**. `Extract` yields
  every slot in document reading order; `Fill` writes them back. One seam serves the editor, the
  translator, the **Visible Text** check, the **Summary** and **staleness**. See ADR-0031.
- **Slot Policy** — a *permission* declared statically by the Block Type: **machine** (the
  translator may write it) or **manual** (per-**Locale**, human-set — e.g. a different image on
  the German page; unset means *inherited from the Source Locale*). Distinct from **Provenance**,
  which is a fact rather than a permission.
- **Visible Text** — the words a reader sees as page content: Rich Text, Heading text, Quote text
  and attribution, Image caption. **Not** the document title (rendered apart from the body), Image
  alt text, Image title (a tooltip) or Image source. Which fields count is declared by the Block
  Type, like Slot Policy. Whitespace and markup alone are not Visible Text. One definition serves
  both the "Body is required" rule and the **Summary**.
- **Summary** — a Block Document's **Visible Text** in reading order, with a space between Text
  Slots and between paragraphs, list items and line breaks, and whitespace runs collapsed — never two words
  glued together. News excerpts and meta descriptions are cut from it. *Avoid*: "plain text" (the
  old tag-stripped rendering, which glued Blocks together).
- **Canonicalizer** — the allowlist pass that rewrites rich text into one canonical form on both
  decode and encode, so a Block Document in memory is canonical whatever the row said. It replaces
  the old regex denylist and is what makes translation **staleness** stable against markup churn.
  See ADR-0032.
- **Autosave** — the editor's save model: the whole Block Document is written to the **Working
  Copy** on idle. It is **not** an **audited mutation** — the Audit Log records that someone
  *published*, not that someone typed. See ADR-0038.
- **Recovery Strip** — the inline "…removed — Undo" strip left in place after a destructive
  editor action (block delete, lossy type conversion, paste). There is no undo *stack* for block
  operations; `⌘Z` means text, inside the block you are in.
- **Upload** — an image file the Admin put on the site, served from `/uploads/`. It is named after
  its own bytes, so the same picture uploaded twice is one Upload. JPEG, PNG, WebP or GIF, at most
  10MB. Referenced by an **Image** Block's source or by an **Article**'s **hero image**.
  *Avoid*: asset, media, attachment.
- **Orphan** — an **Upload** nothing references: no **Block Document** of any entity, stage or
  **Locale**, and no Article hero image, working or published. The `gc-uploads` sweep removes
  Orphans older than a week. It refuses to run, rather than guess, when any Block Document cannot
  be read: an unreadable document might reference anything. See ADR-0041.

- **Article** — a single published piece tied to the petition topic ("how it's going," related
  content). Its body is a **Block Document**; it also carries a **hero image** — one per Article,
  outside the document, served from `/uploads/`. Has a **draft / published** state and a
  **slug**-based URL frozen on publish. Its content is **staged**: an editable **Working Copy**
  the admin edits vs. a **Published Copy** the public renders (see below). **No public comments.**
  The **Body is required**: the document must hold **Visible Text** — whitespace- or
  markup-only does not count. Enforced at **Publish** only, since **Autosave** accepts anything
  (ADR-0038), so a published Article always has content. (Named **Article**, not "Update" or "Post" — "update"
  collides with the software sense of updating a record / an **audited mutation**'s "content edit,"
  and "Post" collides with HTTP POST. Article collides with neither.)
- **Working Copy** — the editable **Content Document** for one `(entity, **Locale**)`, **invisible
  to the public**. Both Articles and the Petition Body have one. **Autosave** writes it on idle,
  and an unapproved machine translation is physically a Working Copy too — same row state, which
  is the point (ADR-0034).
- **Published Copy** — the **Content Document** the public renders for one `(entity, **Locale**)`.
  Overwritten **atomically and whole** on **Publish** — never partially. A Draft has no Published
  Copy yet. See ADR-0019, ADR-0034.
- **Publish / Publish changes** — promotes the Working Copy → Published Copy as one whole-content
  unit, **for one Locale at a time**, as **one act**: one audited mutation, and nothing else is
  saved on the way. It publishes the Working Copy the Admin was last looking at: if anything saved
  over it since, that is a **conflict** and nothing is published. On **first** publish it also
  freezes the **slug** and **first-published-at**. Button reads *Publish* for a Draft, *Publish
  changes* when Published + dirty, and is inert when Published + up-to-date. A Publish with nothing
  to publish writes nothing: no promotion, no **Petition Version**, no Audit Log entry. It may be
  refused (see **Publish Refusal**). See ADR-0038, ADR-0043. On the **Petition** it also mints a **Petition Version**. On a
  non-source **Locale** it *is* the **approval gate** and reads *Approve & publish DE*. Publishing
  the **Source Locale** enqueues a **Translation Job** per other registered Locale.
- **Publish Refusal**: why a **Publish** was refused, from a closed set. The set is: an Article
  with no title, a document with no **Visible Text**, an **Image** Block with neither alt text nor
  the decorative mark, and a document written by a newer version of the editor. The same rules
  hold for the Article and the **Petition**, except the title, which the Petition does not have.
  Nothing is written. The Admin sees the reason on the editor, in their own UI language. Distinct
  from **Publishability**, which governs publishing a **Signature**. See ADR-0043.
- **Unpublished changes** — a **derived axis**, not a status value: `Working Copy ≠ Published
  Copy`. `status` stays `draft | published`; "dirty" is computed, surfaced with a badge/marker so
  the admin knows the public still sees the older Published Copy. Orthogonal to status, the same
  way **Rejected** is (ADR-0017). What counts as *different* is **per entity, deliberately**: an
  **Article** compares what a reader would see (title, rendered body, hero image), so an invisible
  change does not count; the **Petition** compares its stored document exactly, so one does
  (ADR-0042).
- **Discard changes** — resets the Working Copy ← Published Copy (whole content), returning the
  Article to Published + up-to-date. Available **only** when Published + dirty (a Draft has nothing
  to revert to). Light confirm; an **audited mutation**.
- **Commit-on-every-action** — *superseded.* It was the edit-screen invariant that every action
  first committed the Working Copy, so no action could silently discard edits. **Autosave** now
  achieves that goal more strongly, by never having unsaved content at all. See ADR-0038.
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

The **UI** is multilingual: **English (default), German, French**. App-authored strings are
covered here; human-authored **entities** are covered in *Entity translation* below. See ADR-0022
(routing) and ADR-0023 (mechanism).

- **Locale** — one of the supported languages (`en` / `de` / `fr`), BCP-47. The set lives in **one
  ordered registry** in Go; adding a locale = add the tag + its YAML file.
- **Default Locale** — the registry's default (`en`). It has exactly two jobs: the `/` redirect
  target (ADR-0022) and the coverage baseline for the **Snippet Catalog** check (ADR-0023) — plus
  `x-default` for search engines, which is the same question. It is **not** the head of the
  **Fallback Chain**, and the two must not be collapsed (ADR-0036).
- **Locale Prefix** — the leading path segment that carries the locale on every public route
  (`/de/news`). A middleware resolves it into the request context; on a prefixed page the **URL is
  the sole source of truth** for locale. `/` 302-redirects to the resolved locale (explicit-choice
  cookie → `Accept-Language` → English); a bad/unknown prefix is **404** (pre-launch, nothing to
  preserve). **Admin is not prefixed** — it rides a cookie instead.
- **Translatable UI String** — any string the *app* authors: nav, forms, buttons, validation
  errors, static copy, transactional email, admin. Localized **only at the web edge** (handlers +
  templates); domain/service/store stay **language-blind**. The one bare-English exception is the
  generic `"internal server error"` (500).
- **Translatable Entity** — content a *human* authored: the **Petition Body** (+ versions) and
  **Articles**, both authored as **Block Documents** and machine-translated per **Text Slot**. See
  *Entity translation* below. **Signature** free text is **never** translated: a supporter's
  comment is attributed speech, and a translated quote under someone's real name misattributes
  them.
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

### Entity translation

How a **Block Document** reaches a reader in a language nobody typed it in. The **UI** half is
above; this half is about **Translatable Entities**.

- **Source Locale** — the language an entity was actually authored in, stored per entity (per
  **Petition Version** for the Petition). **Any** registered **Locale** may be it — a German-first
  Article is authored in German and English is its translation — and it is changeable, which
  re-baselines every other Locale as **stale**. There is no "fall back to English" rule.
- **Fallback Chain** — the admin-editable preference order over Locales, consulted **only** when
  choosing which content document to render. Stored as one `settings` row and normalised on read
  into a total order, so it can never be invalid or incomplete. **It outranks the Source Locale**:
  a German reader meeting an untranslated French Article gets English, not French. See ADR-0036.
- **Locale Presence** — the set of Locales a public page is really in. For a page that is mostly
  the document (ADR-0037's test), the Locales whose **Published Copy** exists; for a page that is
  mostly the site, every registered Locale. It decides the hreflang alternates, the sitemap entries
  and x-default. It does **not** decide canonical, which is resolution's answer. See ADR-0044.
- **Provenance** — a *fact* about one **Text Slot** in one Locale: **machine** or **human** —
  who wrote what is there now. **Absence of an entry means inherited from the Source Locale.**
  Re-translation may overwrite `machine` freely and never silently overwrites `human`. Distinct
  from **Slot Policy**, which is a permission.
- **Stale** — a translated **Text Slot** whose stored hash of the source text no longer matches
  the source's current **Published Copy**. **Derived, never stored.** A stale document still
  renders, with a notice — a typo fix must never flip a whole page to another language. Public
  pages see one document-level notice; only the admin editor sees per-Block markers. A **Petition
  Version**'s translation can never go stale after approval, because its source text is frozen.
  The hash covers the source **exactly as the translator receives it**, with inline markup reduced
  to **Tokens**. So any change to the words, including a fix to a typo, case, punctuation or an
  accent, makes the slot stale. Swapping one tag for another (bold → italic) or editing a link
  target does not, because Tokens carry neither; adding or removing markup does, because the
  translation lacks that Token. A source slot that was deleted or emptied leaves its translation
  stale. See ADR-0040.
- **Carry-forward** — what the "this changes the meaning" checkbox chooses when an edit mints a
  new **Petition Version**: unchecked copies the old translations into both stages (the German
  page stays live, marked out of date); checked copies them into the **Working Copy** only, so the
  source language shows until a reviewer approves. There is no "withheld" state — withheld simply
  means no **Published Copy** for that Locale. See ADR-0034.
- **Translation Job** — a durable row in a queue shaped exactly like an **Email Job**: claimed,
  attempt-counted, backed off, at most one unfinished job per `(entity, Locale)`, enqueued in the
  same transaction as the **Publish** that caused it. It holds a **pointer, never text**, so a job
  retried twice still translates the current source.
- **Token** — a positional, paired placeholder (`{{1}}here{{/1}}`) standing in for inline markup
  while a **Text Slot** is translated. Tag names and `href`s are held out of band and re-injected
  from source, so the provider never sees a `<`, link integrity is structural, and markup churn
  cannot fake **staleness**. See ADR-0035.
- **Campaign Glossary** — the campaign's terms and their agreed target-language equivalents,
  passed to the translator as domain data and then **checked deterministically** in the output. It
  is the mitigation the whole per-slot translation design leans on: a silently unapplied term is
  one of only two failure modes no structural check would otherwise catch. *(Shape undecided.)*
- **Register** — the formality the translations commit to: **German *Sie*, French *vous***. Drift
  into `du`/`tu` is the other unguarded failure mode, and is scanned for.

### Operations

- **Audit Log** — append-only, tamper-evident record of every **Audited Action**. Admin-only;
  never public.
- **Audited Action** — an admin action that must leave an Audit Log entry. Two kinds:
  - **audited mutation** — changes state (Reject/Publish, settings incl. Verification Bypass,
    Goal and the **Fallback Chain**, open/close, translation approval, login + failed logins,
    bypassed-signature creation). The audit entry is written in the **same transaction** as the
    change, so a state change without its log entry is not representable. **Autosave is
    deliberately not audited** — the log records that someone *published*, not that someone typed
    (ADR-0038).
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

### Deployment & theming

- **Deployment** — one running installation of this software, serving exactly one **Petition**
  for the group that operates it. Everything specific to that group — its look, its secrets, its
  hosting — belongs to the Deployment, never to this codebase.
- **Base Theme** — the neutral look this codebase ships: stone greys, one accent colour, thin
  borders, small radius, no offset shadows. It is complete on its own; a Deployment needs nothing
  more to look finished.
- **Child Theme** — a Deployment's optional overrides of the Base Theme: its design tokens
  (colours, borders, shadows), site name and logo, and replacements for individual templates.
  Anything it does not provide falls back to the Base Theme. It never lives in this codebase.
  _Avoid_: skin, brand pack, fork.

## Architecture (load-bearing)

- **Go + `html/template` + Alpine.js**, single static binary, server-rendered for SEO/OG.
- **SQLite (WAL) + Litestream** off-server backup; image uploads on the VPS persistent disk.
- **Single VPS**, **Caddy** reverse proxy (auto-TLS), CSRF tokens on all forms, secure session
  cookies, secrets via env. **A CSP is planned, not shipped** — there is no such header in the
  codebase today, and Alpine's inline expressions are what make the policy a real decision.
- **EU data residency** (VPS, SES region, backup bucket) — because those hold personal data. It
  does **not** bind machine translation, which carries only already-published text and no
  Supporter PII (ADR-0035).

Recorded in `docs/adr/`: 0001 SQLite-not-Postgres · 0002 Go+Alpine-not-SPA · 0003 two-gate
publication · 0004 Reject (soft-delete) vs Withdrawal (erasure) · 0005 versioned Petition Body
*(amended by 0034, 0038)* · 0006 SES-behind-Mailer · 0007 duplicate-feedback-by-email
(anti-enumeration) · 0008 Tailwind/Alpine AJAX design system *(amended by 0038)* · 0009
audited-mutation runner (audit owned by a seam) · 0010 public site navigation · 0011 interfaces
earn their place by narrowing · 0012 authenticated/CSRF POST behind a registration-time decorator ·
0013 PublicSignature projection type · 0014 email-kind vocabulary · 0015 utility-first templates +
minimal `@apply` core · 0016 boosted public navigation · 0017 rejection is a separate axis from
status · 0018 admin decorator parses multipart *(see 0041)* · 0019 staged Article content *(amended by 0034,
0038)* · 0020 admin nav mobile sheet · 0021 Publishability is one shared predicate · 0022
multilingual UI: URL-prefix routing · 0023 UI translation mechanism (go-i18n + YAML catalog)
*(sharpened by 0036)* · 0024 real Mailer: SES over SMTP · 0025 `.env` loading via godotenv
(non-override) · 0026 admin signature list mobile cards · 0027 form controls visible by default ·
0028 inline SVG nav icons · 0029 public language-switch dropdown.

**Blocks and entity translation**: 0030 content is a **Block Document**, one JSON document per
`(entity, stage, Locale)` — rows, not columns · 0031 **Extract / Fill** is the one text seam,
document-level and total · 0032 rich text is **canonicalized** against an allowlist, replacing the
regex denylist · 0033 legacy bodies move in a **clean cut**, no converter · 0034 translation
**approval is Publish** — the state rides the existing `stage` axis · 0035 machine translation:
one call per **Text Slot**, positional paired **Tokens**, OpenRouter · 0036 the **Fallback Chain**
is data, and it outranks the **Source Locale** · 0037 search engines see only the Locales an
entity really has *(sharpened by 0044)* · 0038 the block editor **autosaves** the Working Copy; **Publish is the only
act** · 0039 the block editor **is** the translation review surface · 0040 **staleness** is
the exact source hash: a typo fix is stale, a tag swap is not.

**Uploads**: 0041 one **Uploads** module owns `/uploads/`; the size cap is checked at the request
edge, and the **Orphan** sweep refuses rather than delete when a document cannot be read.

**Content Documents**: 0042 one store-internal module owns every read and write of a **Content
Document**; each entity keeps its own **Unpublished changes** rule.

**Publish**: 0043 **Publish** is one operation per entity. The rev pins what was validated, a
Publish with nothing to publish writes nothing, a **Publish Refusal** comes from a closed set, and
the editor settles the Working Copy before any form leaves it.

**SEO**: 0044 **Locale Presence** is the one input to hreflang alternates, sitemap entries and
x-default (the Default Locale resolved over the presence); canonical stays resolution's answer.

## Deferred (decided: later, not unknown)

CAPTCHA · PDF deliverable · RSS feed · scheduled Articles · admin 2FA · SES bounce/complaint
(SNS) handling · **admin-editable SMTP config** (set-once infra config; env-only for now, DB-backed
source can be added later behind the Mailer interface, see ADR-0024) · **job max-attempts /
dead-letter** (both queues retry forever today; a give-up policy is a queue concern, and it must
cover **Translation Jobs** as well as Email Jobs, see ADR-0024/ADR-0034) · admin IP allowlist ·
**tables in rich text** · **image downscaling and `srcset`** (bytes are stored as uploaded, capped
at 10MB, so an admin can put a 9MB phone photo on a page a supporter opens over mobile data; the
honest fix needs a real scaler, a new dependency family) · **per-locale Article slugs** and
**per-locale link targets** · **translation budget control** (nothing caps a bulk backfill or a
runaway retry loop) · **multiple admins** (a stated future direction; the single shared **Working
Copy** is a concurrent-edit hazard — the `rev`, `last_saved_by` and conflict-response seams are
built, the three-way merge is not, see ADR-0019/ADR-0038; the Audit Log already records `actor`). · **configurable
Signature fields** (the fields above are the common core every petition shares; a Deployment
switching optional ones off or adding its own is a later, data-driven change — a field is a row,
not a column)

*Superseded rather than deferred*: **multiple images per Article** — inline **Image** Blocks are
exactly that. **Entity translation** is no longer deferred; it is specified above.

## Open Questions

Everything left unresolved during design. Resolve before the code that depends on it.

1. **Closed-petition public state** — agreed that an admin can **close** the Petition (freezes
   signing, shows a delivered state), but the exact UX/copy of the closed page is undefined.
2. **Transactional email copy** — the actual templates for the confirmation email (with the
   embedded Withdrawal Token link) and any follow-up mail. Now authored per locale (en/de/fr),
   selected by **Email Locale** (ADR-0022/0023).
3. **Source slots a translation does not cover** — a Block added to the source after a Locale was
   translated has no entry in that Locale's translation record. The translated page simply lacks
   it, and no **Stale** notice appears. Whether an uncovered source slot counts as stale belongs
   with the **Provenance** workflow (absence of an entry means *inherited*), not with staleness.
