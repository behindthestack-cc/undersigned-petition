# Rejection is a separate axis from Signature Status

Extends ADR-0004 (Reject vs Withdrawal are distinct). ADR-0004 fixed the *semantics* of Reject
(reversible soft-delete, retains PII, undoable) but left it modelled as a **value of
`Signature Status`** (`status ∈ {pending, confirmed, rejected}`). That fusion is the root of a
real bug: rejecting **overwrites** the verification-lifecycle state, so un-rejecting has to *guess*
what it was. The guess (count used confirmation tokens → `confirmed`, else `pending`) is wrong for
**bypassed** Signatures, which are `confirmed` without ever using a token — they un-reject to
`pending` and silently vanish from the public list.

The lifecycle question ("has this Signature been verified?" — `pending` → `confirmed`) and the
moderation question ("has an admin hidden it?" — rejected) are **orthogonal**: a Signature can be
rejected while `pending` *or* while `confirmed`. One column cannot carry both without destroying
information on every Reject.

## Decision

**Split the two concepts into two columns.** `Signature Status` reverts to the pure lifecycle
`{pending, confirmed}`. Rejection becomes a separate axis: a nullable **`rejected_at`** timestamp
(`NULL` = not rejected). Reject sets `rejected_at` and leaves `status` untouched; Un-reject clears
`rejected_at`. **There is no inference, ever** — the pre-rejection state was never lost.

- **`rejected_at`, not a boolean.** `NULL` / non-null carries *when*, for free, matching the
  existing nullable-timestamp idiom (`confirmation_tokens.used_at`, `email_jobs.done_at`). The
  audit log still records actor/action; `rejected_at` is the fast per-row fact.
- **Rejection gates behaviour, `status` records lifecycle.** Everywhere that used to mean
  "confirmed and not hidden" as `status='confirmed'` must now say **`status='confirmed' AND
  rejected_at IS NULL`**. The two are only equal by accident today.
- **The Confirmed Count invariant is explicit:**
  `confirmed_count == COUNT(status='confirmed' AND rejected_at IS NULL)`.
  *Every* count-mutating path must respect both axes, not just `status`.
- **Freeze / thaw semantics.** A rejected Signature is **inert**, not erased:
  - `ConfirmSignature` is a **no-op** while `rejected_at` is set — no status flip, no count
    increment. A confirmation link clicked on a rejected row silently does nothing.
  - `handleDuplicate` checks rejected **first** → the neutral *already-on-file* notice (ADR-0004,
    CONTEXT "never resurrect"), never a resend.
  - Confirmation tokens are **left intact**. Un-reject restores `pending`/`confirmed` and the
    normal confirm/resend path thaws — Un-reject is a clean inverse of Reject.
- **Publish is guarded, not silently inert.** `PublishSignature` refuses unless
  `status='confirmed' AND rejected_at IS NULL` (typed error, sibling of `ErrNoConsent`, mapped to
  422 by the web layer). Publishing a `pending` or rejected row used to "succeed" while showing
  nothing publicly; now publish-success ⇔ will-be-visible.
- **Presentation keeps one status badge, derived honestly.** The read model carries a truthful
  `Status` plus `RejectedAt`; a `DisplayStatus()` method returns `"rejected"` when `rejected_at`
  is set, else the lifecycle status. Templates render `.DisplayStatus`; the admin filter maps its
  `"rejected"` option to `rejected_at IS NOT NULL`. The moderator's one-status mental model is
  intact; the stored model does not lie.
- **`domain.StatusRejected` is removed** from the persisted enum (`status` never holds
  `"rejected"`); `"rejected"` survives only as the display string in `DisplayStatus()`.

## Considered options

- **Remember prior status across Reject (a `prev_status` column, or reconstruct from the audit
  log) — rejected.** Removes the guess but keeps the two concepts fused in one lifecycle column and
  leaves a heuristic/lookup. Narrower blast radius, but every consumer still has to special-case
  `rejected` as a pseudo-status forever.
- **Fix only the inference (treat `verification_method='bypassed'` as confirmed too) — rejected.**
  Patches the reported symptom, keeps guessing for everything else, and does nothing for the
  publish/visibility mismatch. A heuristic defending a heuristic.
- **Invalidate confirmation tokens on Reject (terminal, not freeze) — rejected.** Cleaner "reject
  is final" story, but Un-reject-to-`pending` would then strand the Supporter with no valid token,
  and Reject would mutate lifecycle state — re-coupling the very axes we are separating.
- **Expose both axes in the admin UI (separate "rejected" badge/column) — rejected.** More honest
  but a real UX change; the derived single badge preserves today's moderator workflow.

## Consequences

- **Blast radius is the whole Signature lifecycle, not just moderation.** Because a rejected row
  now *retains* `status='confirmed'`, every path that assumed `status='rejected'` was mutually
  exclusive with confirmed/pending must add `rejected_at IS NULL`:
  - `ListPublishedNames`, `ExportSignatures`, `GetSignatureStats` (Confirmed/Pending exclude
    rejected; Rejected becomes `rejected_at IS NOT NULL`), `buildSignatureWhere` (publish-queue
    clause + the `Status="rejected"` filter option).
  - `withdrawal.go` and `purge.go` decrement the count only for `status='confirmed' AND
    rejected_at IS NULL` — otherwise a rejected row (already decremented at Reject) is
    **double-decremented**, drifting the public tally low.
  - `SignatureSummary`, `WithdrawalLookup`, and the confirmation lookup carry `rejected_at`.
- **No migration.** The dev database is disposable; the `rejected_at` column is added directly to
  the `CREATE TABLE` in the schema blob. There is no ALTER/backfill path and no historical
  rejected rows to reinterpret. (If a persistent DB is ever introduced, this needs a real
  versioned migration + a one-time backfill that *will* face the lost-prior-status guess for
  legacy `status='rejected'` rows — that guess dies only for rows created after this change.)
- **A never-un-rejected `pending` Signature stays `pending` forever** (frozen, hidden). Harmless
  and truthful — it never confirmed; `rejected_at` is what gates visibility and counting.
- **Tested as sequences, not per-method.** The count-drift class of bug only appears across
  Reject→Un-reject, Reject→Withdraw, Reject→Purge, and Confirm-on-rejected. Tests assert the
  Confirmed Count invariant after each step (TDD, against the real SQLite store).
