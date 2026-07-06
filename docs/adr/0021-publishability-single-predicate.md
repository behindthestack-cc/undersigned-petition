# Publishability is one shared predicate, surfaced not hidden

Builds on ADR-0003 (two-gate publication) and ADR-0017 (rejection is a separate axis). Those
fixed *when* a Signature may be published — `publish_consent AND status='confirmed' AND
rejected_at IS NULL` — and made `PublishSignature` refuse otherwise with a typed error.

But that truth was written **twice**: once in SQL inside the guard, and again as ad-hoc
conditions in the admin templates deciding whether to render a Publish button. The two
**drifted**: the row template gated on consent and not-rejected but **forgot the `confirmed`
check**, so a `pending`+consent Signature rendered a live, doomed Publish button. Clicking it
POSTed, hit the guard, and returned a naked 422 error page. Three "can't publish" causes
(no-consent, pending, rejected) were also handled three inconsistent ways: button hidden,
hidden-with-a-text-note, and enabled-but-doomed.

## Decision

**Define Publishability once and surface it, don't hide it.**

- **One shared predicate.** A single helper — `Publishable(consent, status, rejectedAt) →
  (bool, reason)` — is the sole definition of "can this be published." Both the server guard and
  the templates derive from it. The render decision (live vs. faux-disabled, and *which* reason)
  and the enforce decision (allow vs. refuse) are provably the same and cannot drift again. The
  drift *was* the bug; removing the second definition removes the bug class.
- **`reason` is a small closed vocabulary:** `no-consent | pending | rejected` (and the
  publishable case). It carries *why*, so every surface can explain itself instead of failing.
- **Surface the block, don't render a doomed control.** When not publishable, render a
  **faux-disabled** Publish button — styled gray, `aria-disabled="true"`, **no `<form>`** around
  it so it structurally cannot submit — with the reason as a **tooltip on hover, keyboard focus,
  and click**. Native `disabled` is rejected: browsers suppress all pointer events on it, so
  "grayed" and "explains why on interaction" are mutually exclusive with the real attribute.
  `aria-disabled` keeps it focusable and hoverable so the tooltip is keyboard-accessible.
- **Rejected stays frozen (ADR-0017), no Publish button at all.** The predicate still *computes*
  the `rejected` reason, but a rejected row's correct next action is **Un-reject**, not publish.
  Rendering a grayed "Publish (rejected)" beside "Un-reject" would imply publish is the blocked
  goal. So the faux-disabled treatment renders only for the two **non-frozen** reasons
  (`no-consent`, `pending`); rejected keeps its Un-reject-only action area.
- **Reason copy is user-facing, not engineer-speak.** `pending` → "Not confirmed yet — the
  supporter must confirm their email first"; `no-consent` → "No publish consent — the supporter
  didn't agree to be shown publicly." The old combined string ("signature must be confirmed and
  not rejected to publish") is **retired** as user-facing copy. The detail page's former
  "(No publish consent — cannot publish)" text note is replaced by this same treatment, so list
  and detail finally match.
- **Single-publish refusal is one clear error.** With the button grayed and form-less, the
  endpoint is never reached for an ineligible Signature in normal use. If it *is* hit, that means
  the UI was circumvented (button re-enabled in dev tools, request replayed). The correct response
  is a **single clear error stating the reason** — same for every caller, no UI-vs-API special
  casing, no silent "correct the view" re-render. The grayed button is what makes this error a
  genuine "you shouldn't be here" signal.
- **Bulk publish is lenient and reports.** Selecting a mixed batch is *legitimate* admin
  behaviour (tick 20 rows, some happen to be pending). Failing the whole batch over one ineligible
  row would be hostile. So bulk publish **skips ineligible rows, publishes the rest, and reports
  published/skipped counts** — same predicate, different violation policy justified by the
  surface. The counts, silently discarded today, are now surfaced ("Published 5, skipped 2") so
  the admin understands why some selected rows didn't turn green.

## Considered options

- **Just gray out the pending button, leave no-consent and rejected as-is — rejected.** Patches
  the one reported case but keeps the predicate duplicated in the templates, so the next branch
  can re-introduce the same doomed-button drift. The discipline of "compute it carefully in the
  template" is exactly what already failed.
- **Native `<button disabled>` — rejected.** Can't show a tooltip on interaction (pointer events
  suppressed), and a click-only tooltip would exclude keyboard users. Fails the stated intent.
- **Silently re-render true state on refusal instead of erroring — rejected.** Masks
  circumvention. Because the correct UI never triggers the endpoint for an ineligible row, a
  refusal is exceptional and deserves a loud, clear error.
- **Fail the whole bulk batch if any row is ineligible — rejected.** Hostile to the normal
  mixed-selection workflow; skip-and-report is the sane default.

## Consequences

- **The predicate helper is the new single source of truth.** The store guard in
  `PublishSignature` and the admin templates (`sig_row_fragment`, `admin_signature_detail`) both
  consume it. A future publish surface must go through it, not re-derive the conditions.
- **`Publishable`/`reason` join the ubiquitous language** (CONTEXT glossary) alongside the derived
  axes Rejected (ADR-0017) and Unpublished changes (ADR-0019).
- **A small Alpine tooltip component** is introduced for the reason (hover/focus/click). It is the
  only new client behaviour; the predicate and copy are server-computed.
- **The bulk handler stops discarding `BulkPublish`'s (published, skipped) return** and renders
  the counts.
