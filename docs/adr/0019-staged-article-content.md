# Article content is staged: Working Copy vs Published Copy

> **Amended by ADR-0034 and ADR-0038.** **Commit-on-every-action is superseded** by autosave —
> its premise, that unsaved editor content exists, no longer holds. **Working Copy** and
> **Published Copy** now name Petition stages too, and whole-content promotion applies per
> `(entity, locale)`: the `stage` axis is also the translation approval gate.

An Article now separates an editable **Working Copy** (title + body + image) from a
**Published Copy** that the public renders by slug. Save and every editor action mutate only the
Working Copy; **Publish** promotes the whole content unit atomically into the Published Copy. This
reverses the prior one-live-body model — where editing a published Article was instantly public —
so the admin can revise without leaking half-finished edits, and it makes **Publish =
save-then-publish**: any action taken from the editor first commits the current editor content, so
"Publish discards my unsaved edits" (the bug that prompted this) is no longer representable.

## Decisions bundled here

- **Commit-on-every-action.** Every button on the edit screen (Save, Publish, image upload) first
  performs a full save of the current Working Copy. There is never unsaved-but-visible editor
  content after any action, so no action can silently discard it. (Consequence: image upload also
  commits title+body and must pass the same validation.)
- **Whole-content snapshot.** Publish promotes title + body + image *together*; no partial staging
  (which would let the public show a new title over an old body).
- **Two copies only, no history.** No per-publish Article Version trail. Unlike **Petition
  Version** (legally load-bearing — "what did this Supporter endorse?"), nobody signs an Article,
  so prior published content need not be retained. Versioning is additive later if ever needed.
- **"Unpublished changes" is a derived axis, not a status value.** `status` stays
  `draft | published`; "has unpublished changes" is `Working Copy ≠ Published Copy`, computed, not
  stored as a third enum value. Mirrors ADR-0017 (rejection as a separate axis from status).
- **Discard changes** resets Working Copy ← Published Copy (whole content). Available only in the
  Published + dirty state; light confirm; audited mutation.
- **Two timestamps.** **first-published-at** (frozen on first publish; drives News order and the
  slug freeze) and **last-published-at** (moves on every promotion; "updated on" display).
  Publishing a correction does not bump the Article to the top of News.

## Consequences

- Schema gains parallel published-copy fields (title, body, image) plus the two timestamps.
- Multi-admin is a planned direction. A single mutable Working Copy per Article then becomes a
  concurrent-edit hazard (lost updates when two admins edit the same Article). Not addressed now;
  will need optimistic concurrency or locking when multiple admins land. (The Audit Log already
  records `actor`, so attribution is already multi-admin-ready.)
