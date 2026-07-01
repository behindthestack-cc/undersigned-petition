# Handoff 3 — Collapse the shallow admin pass-through & triple interfaces (Worth exploring)

**Narrow the interfaces and remove pure one-line forwards; keep depth where behaviour actually lives.**

## Problem (shallow modules + interface restatement)

The moderation/petition services are pass-through — their only universal contribution is injecting `clock.Now()`
and `actor`. The same method set is then declared at **three seams** that must be edited in lockstep.

- `ModerationService.Publish/Unpublish/Reject/Unreject` (`internal/service/moderation.go:29-43`) — each is exactly
  `return s.store.XSignature(sigID, actor, s.clock.Now())`.
- `PetitionService.EditBody/SetGoal/ClearGoal/ClosePetition/OpenPetition` (`internal/service/petition.go:53-76`) —
  forwards; only logic is `&goal` vs `nil`, `false` vs `true`.
- `ReviewService.ListSignatures/GetSignatureStats/GetSignatureDetail` (`internal/service/review.go`) — literal
  forwards returning raw `store.*` types (see Handoff 5).
- **Triple interface restatement** for moderation: `web.moderationService` (9 methods, `web/moderation.go:32-42`) →
  `service.ModerationService` → `store.moderationStore` (5 methods, `service/moderation.go:11-17`).

**Genuinely deep — keep these:** `ModerationService.Bulk*` (`moderation.go:51-112`, real skip/error-classification
logic), `SigningService.Sign`/`handleDuplicate`, `ConfirmationService.Confirm/Resend`, `WithdrawalService.Withdraw`,
`UpdateService.Publish/generateSlug`, `AdminService.Login`.

**Bonus dead surface:** `signingStore.CurrentPetitionIDs` (`internal/service/signing.go:15`) is declared but never
called by `SigningService` (the store resolves IDs internally). Pure interface bloat — delete from the interface.

## Tension (why "Worth exploring", not "Strong")

The service is also the test seam (clock is injected there). Deleting it outright would **move** complexity into
handlers, not concentrate it — the store interfaces already provide a mockable seam. So the win is **narrowing the
interfaces** and removing pure forwards, letting the store's audited mutation runner
([ADR 0009](../adr/0009-audited-mutation-runner.md)) be the honest home of depth — not deleting the module. Grill
this one hard.

## Solution direction

Keep the deep methods (Bulk*, clock injection). Fold the trivial forwards and collapse one of the parallel
interfaces so callers depend on a single interface. Drop the dead `CurrentPetitionIDs`.

## Wins

One interface to keep in sync, not three · depth sits where behaviour is · fewer shallow forwards to read.
