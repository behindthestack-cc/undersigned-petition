# The block editor autosaves the Working Copy; Publish is the only act

The block editor saves the **whole document on idle** into the Working Copy — a ~2s idle debounce
plus a hard ceiling forcing a write every ~15s of continuous editing, flushed on `pagehide` and
`visibilitychange` — and **Publish is the only button on the screen that means anything**.

This amends three earlier ADRs, so each change is stated plainly below.

## Why not the alternatives

- **Per-block `alpine-ajax` writes are rejected on the storage model, not on taste.** The document
  is one JSON row (ADR-0030), so a per-block write is a read-modify-write of that same row: no
  smaller write, N requests, and a half-saved document that the storage choice otherwise makes
  unrepresentable. It only pays off if blocks are rows.
- **Explicit Save is rejected because ADR-0019 already tried it.** Commit-on-every-action exists
  *because* explicit save loses work; it patched the "Publish discards my unsaved edits" bug rather
  than removing its cause. Autosave removes the cause: no dirty state to lose, no `beforeunload`
  guard, no button to forget.
- **Pure idle-debounce is rejected** because it has a hole where someone typing steadily for ten
  minutes never goes idle, never saves, and loses everything to a crash. The two-timer shape is the
  decision; the constants are cheap to change.

## Amendment to ADR-0005: a Petition Version is minted on Publish

`EditBody` is literally `CreatePetitionVersion`, so **every save mints an immutable Version** —
which under autosave would be a Version every two seconds. The Petition now gets a `working`
document exactly like an Article, autosave writes it, and **Publish mints the Version** from it.

This is not merely a concession to autosave. ADR-0005 makes a Version legally load-bearing
evidence of what a Supporter endorsed, and minting one to fix a comma dilutes exactly the evidence
that ADR exists to protect. Version-minting becomes a deliberate act instead of a side effect of
typing — and the Petition finally **has** the Publish verb that translation enqueueing (ADR-0034)
assumed it had.

## Amendment to ADR-0008: progressive enhancement narrows to the public site

A block editor cannot degrade — with no JS there is no document to serialise, and a fallback
textarea editing raw JSON is worse than nothing. **PE stays mandatory on the public site**, where
crawlers, link unfurlers and reach are the actual reason for it, and does not apply behind admin
auth with one known operator on a known browser. An amendment, not a silent violation.

## Amendment to ADR-0019: commit-on-every-action is superseded

Its entire premise is that unsaved editor content exists; autosave removes the premise. The hidden
`<textarea name="body">` smuggled into the Publish, Discard and upload forms goes away and they
become plain buttons with no payload. Superseded rather than reversed — ADR-0019's *goal*,
"unsaved-but-visible editor content is unrepresentable", is now achieved more strongly, by never
having any. **Working Copy and Published Copy now name Petition stages too.**

## Decisions bundled here

- **Concurrency is a monotonic integer `rev` plus a content hash.** Autosave sends the rev it
  loaded; `UPDATE … WHERE rev = ?` matching zero rows is a 409, and **Publish takes the rev too**
  (otherwise you publish content you were not looking at, which is ADR-0019's original bug wearing
  a different hat). The client hashes what it sent: if the 409's hash matches, that conflict *is*
  its own successful save with a lost response, so it adopts the new rev and continues silently.
  Without this, one admin on a flaky connection generates false conflicts constantly. A timestamp
  as `rev` is rejected (two writes inside a millisecond is not exotic at autosave frequency);
  hash-as-rev is rejected (it loses ordering).
- **The autosave response carries `{rev, hash}` and never the document.** The canonicalizer
  (ADR-0032) rewrites every save, and `contenteditable` emits `<div>` soup constantly, so under
  autosave this is the normal case. The client never re-hydrates mid-session — re-hydrating
  unfocused blocks replaces a keystroke's neighbour under you, re-hydrating everything is caret
  death twice a minute — and **Publish re-renders from the server**, landing reconciliation exactly
  where content goes public. Safe because canonicalization is idempotent, so drift cannot compound.
- **Autosave is a keystroke; Publish is an act.** Autosave accepts *anything* — empty title, empty
  document — and its only legitimate failures are auth, CSRF, malformed JSON and rev conflict. All
  validation moves to Publish.
- **Autosave is not audited.** `article_saved` fires per save today, which would be a row every two
  seconds. The trail becomes `article_published`, `article_changes_discarded`, and the Petition's
  Version-minted-on-Publish. A real reduction, stated plainly: the log stops recording *that
  someone typed* and records *that someone published*, which is what ADR-0009 is for.
- **No undo stack for block operations.** The browser's stack is per-`contenteditable` and knows
  nothing about an array splice, so `⌘Z` after deleting a block either does nothing or silently
  rewrites text in a *different* block. The fix is to make `⌘Z` honest rather than comprehensive:
  it means text, only inside the block you are in. Owning undo entirely is a caret-restoration
  tarpit, and *routing* `⌘Z` — browser first, our stack if it "has nothing" — is unimplementable,
  because no API asks a `contenteditable` whether it has history left.
- **Block operations get a Recovery Strip instead**: an inline "Block removed — Undo" strip in the
  block's place, not a corner toast. It generalises to lossy conversion and paste.
- **The document carries paths, never bytes.** Autosave posts JSON, so base64 image data in a
  document written every two seconds is not viable. Image upload cannot ride the save, must be its
  own request, and must therefore be **eager** — which makes orphaned files a real obligation
  rather than a hypothetical.
- **First autosave creates the Article.** Creating a draft row eagerly on `GET /admin/articles/new`
  litters empty drafts every time someone opens "new" and walks away; nothing exists until you type.

## Consequences

- **The multi-admin seam is built without the feature.** Multiple admins stay out of scope, but
  three things are cheap now and unretrofittable later: `last_saved_by`/`last_saved_at` on the
  document row (a conflict banner that cannot name who is a banner nobody trusts), a 409 carrying
  who/when/current-rev, and a client that **keeps its document** on conflict rather than discarding
  it. Because the document is a list of blocks with stable ids, a server-side three-way merge stays
  addable with no schema change.
- ADR-0019's one shared Working Copy per entity is deliberately kept. Per-user drafts are the
  change that would actually be expensive, and two or three trusted admins do not need them.
- **Named cost**, inherited from ADR-0032 and now differently timed: deliberate double spaces do
  not survive, and the admin discovers that on Publish rather than on Save.
- The rev also kills a bug that would otherwise have shipped: *Discard changes* while the editor is
  open leaves the client holding stale content whose next autosave tick would immediately re-write
  what was just discarded.
