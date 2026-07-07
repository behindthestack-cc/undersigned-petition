# Admin signature list renders as cards below `md`, table at `md`+

The admin signature list (`admin_signatures.html`) is a 10-column `<table>` (checkbox, ID,
Name, Email, Status, Verification, Consent, Published, Created, Actions) in a horizontal-scroll
wrap — unusable on a phone. We decided that **below `md` (768px)** each signature renders as a
**compact card** carrying all the same information plus its action buttons; **at `≥md`** the
existing table is unchanged. Both layouts are rendered server-side from the same `.Rows` and
toggled by CSS (`hidden md:block` / `md:hidden`) — the desktop table keeps its dense scanning
value, and only the mobile view changes. This is the signature-list counterpart to [ADR-0020]'s
mobile treatment of the admin nav.

## Decisions

- **Breakpoint is `md` (768px), not `sm`.** [ADR-0020] flipped the admin *nav* at `sm` (640px),
  but that was 4 links; a 10-column data table is a horizontal-scroll mess on anything narrower
  than a tablet. `md` gives phones **and** small tablets the card view; only genuine
  landscape/desktop widths keep the table. The deviation from ADR-0020's `sm` is deliberate.

- **Dual markup, not a CSS-reflowed table.** We render a bespoke card block alongside the table
  rather than restyling `<tr>`/`<td>` into cards with `display:block`. The minimal card
  look (border + `shadow-card`, deliberate field hierarchy, footer action row) is far cleaner
  as its own markup than reflowed table cells. The cost — each signature is in the DOM **twice**
  (row + card, one hidden per breakpoint) — is accepted and handled below.

- **Per-layout element ids + a shared, parameterized action sub-template.** Because both layouts
  coexist in the DOM, the card cannot reuse `sig-row-{{.ID}}` (duplicate `id` → invalid HTML,
  ambiguous alpine-ajax `x-target`). The table row stays `sig-row-N`; the card is `sig-card-N`.
  The publish/unpublish/reject/unreject button block is extracted into **one** action
  sub-template that **takes the swap-target id as a parameter**, so the button *logic* has a
  single source of truth while each layout's action forms `x-target` their own element. This is
  the only piece with real branching logic (publishability, rejected-vs-published states); the
  rest of the card is static field markup.

- **Card field hierarchy (all info, but ranked).** Transposing 8 label:value rows is not
  "compact." The card leads with **Name** (bold) + the `badge-{{.Status}}` on the right; Email as
  a muted sub-line; a small meta line `#ID · Verification · Created`; Consent/Published as compact
  yes/no chips; and a footer with the shared action buttons + a **"Details ›"** link. Full-precision
  timestamp, petition version, and audit history remain on the detail page.

- **"Details ›" is a full-page navigation on mobile; desktop keeps the in-page pane.** On desktop
  the ID link is alpine-ajax-boosted (`x-target="sig-detail-pane"`) and renders detail into a pane
  below the list. On a phone that pane would land far off-screen below a long card list, so the
  card's Details link is a **plain `<a>` with no `x-target`** → a normal navigation to
  `/admin/signatures/{id}`. That route **already** serves a standalone full page by default and
  only returns the fragment when `X-Alpine-Request` is set, so this needs **no backend change**.

- **Bulk-select is kept on mobile via a sticky footer, not dropped.** Per-card checkboxes remain.
  The bulk-action bar (which sits statically above the table on desktop) would scroll off-screen
  on a phone; instead it becomes a **sticky bottom bar that appears once ≥1 card is selected**,
  showing `"{n} selected"` · the action `<select>` · **Apply** · **Clear** · a **Select-all**
  toggle. Show/hide + live count is a local Alpine expression over the checkboxes — admin already
  runs Alpine and is login-gated ([ADR-0020] rationale), so no-JS is not a constraint here. The
  underlying `<form>`/`<select>`/submit are unchanged; only position and visibility differ by
  breakpoint.

- **`select-all` is scoped to the visible layout.** The desktop header "select all" and the
  mobile footer "Select-all" each query checkboxes **within their own layout** so neither silently
  ticks the hidden twin. If a duplicate `sig_ids` ever slipped through, the bulk handler already
  operates on a set of ids and is idempotent.

- **Card-only affordances the table didn't need:** the card branch gets its **own empty state**
  (the current "No signatures found" is a `<td colspan=10>`, table-only) and the list gets
  **bottom padding while the sticky footer is up** so the last card clears it. Card controls use
  **≥44px tap targets**, matching ADR-0020's mobile-touch standard.

## Considered options

- **CSS-reflowed single table (rejected):** no duplicate DOM and one source of truth, but weak
  control over the card look and fiddly `data-label` pseudo-elements; the design system wants real
  cards.
- **Cards on all viewports (rejected):** the dense 10-column table is genuinely good for scanning
  on a wide screen and the ask was scoped to mobile.
- **Drop bulk-select on mobile (rejected):** simplest, but we chose to preserve the full
  moderation workflow on a phone via the sticky footer.
- **Keep the in-page detail pane on mobile (rejected):** detail would render far below a long card
  list; a dedicated page with browser back is the app-native expectation.

## Consequences

- The publish/reject action markup is now a shared sub-template parameterized by target id; future
  changes to per-signature actions edit one place and both layouts follow.
- The signature list now has two field layouts to keep in sync when a column is added/removed —
  the table header/row **and** the card. This is the standing cost of the dual-markup choice.
- Markup lives in Tailwind utilities compiled by the build ([ADR-0015]); `badge-{{.Status}}`
  remains the one sanctioned runtime-constructed class. The served `app.css` is generated by
  `npm run build:css`, never hand-edited — the rebuild-and-commit step applies to these template
  changes too.

[ADR-0008]: 0008-tailwind-alpine-ajax-design-system.md
[ADR-0015]: 0015-utility-first-templates-minimal-apply-core.md
[ADR-0020]: 0020-admin-nav-mobile-sheet.md
