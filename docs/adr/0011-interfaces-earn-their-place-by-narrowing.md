# An interface earns its place by narrowing, not by being a hypothetical test seam

A consumer-defined interface over a single concrete type is kept only when it
**narrows a wide dependency** (many methods → the few this consumer uses) or has
**≥2 real implementations**. An interface that restates ~all of one concrete type
is deleted, and callers depend on the concrete type. "It's a plausible mock point"
is *not* a justification: this codebase's service and web tests are integration-style
(`testhelper.NewApp` wires real services over a real DB), so no boundary interface is
actually mocked — plausibility alone keeps nothing alive.

Applied to the admin boundary:

- **Web → service interfaces are deleted.** `web.moderationService`, `web.petitionService`
  (and, as pure duplicates, the follow-up set: `adminService`, `confirmationService`,
  `signingService`, `withdrawalService`, `purgeService`, `articleService`, `bypassService`)
  each restate their whole small concrete service. `web.Handler` stores the concrete
  `*service.X`. `reviewService` is the one hold-out — left until [ADR 0009]-adjacent
  Handoff 5 removes its raw `store.*` return types.
- **Service → store interfaces are kept.** `moderationStore` (5), `petitionStore` (4),
  `signingStore` (6), `bypassStoreIface` (2) each narrow the concrete `*store.PetitionStore`
  — **47 exported methods** — to the slice one service uses. That capped coupling is
  present-tense value independent of any mock.

## Considered Options

- **Keep web-side interfaces "for testing" (rejected).** The stated reason in the original
  handoff — a "plausible focused test seam" — is false symmetrically: neither web-side nor
  store-side interfaces are mocked anywhere. Keeping the web ones on that basis would preserve
  a triple method-list restatement (web → service → store) that must be edited in lockstep.
- **Delete all boundary interfaces including store-side (rejected).** Would re-widen each
  service's declared dependency from ~5 methods to the full 47-method store, erasing the
  interface-segregation value the store-side interfaces genuinely provide.
- **Keep `bypassService` because it narrows (rejected in favor of deleting dead code).** It
  looked like a narrowing interface — it hid `BypassService.Toggle` from the handler — but
  `Toggle` was dead (no prod or test caller). Deleting `Toggle` collapses the interface to a
  pure duplicate, so the narrowing was illusory.

## Consequences

- `web.Handler` and `NewHandler` take `*service.ModerationService` / `*service.PetitionService`
  directly; the web package already imports `service`, so no new coupling direction.
- Dead surface removed alongside: `signingStore.CurrentPetitionIDs` (never called by
  `SigningService`; the concrete store keeps its internal helper) and `BypassService.Toggle`.
- Pure refactor otherwise — existing integration tests are the regression net; no behavior
  changes, in particular the deliberately different error semantics between single-signature
  moderation methods (surface `ErrNoConsent`) and `Bulk*` (skip it) are untouched.
- Six remaining pure-duplicate web interfaces are a mechanical follow-up under this same rule.
