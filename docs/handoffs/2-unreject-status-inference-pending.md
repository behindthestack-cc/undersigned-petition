# Handoff: un-rejected + published signature stays `pending`, missing from public page

## Reported symptom
An un-rejected and published signature does not appear on the public names list. Its status is
`pending` — but it should be `confirmed`. "Why is the status pending?"

## Root cause (confirmed by code)
`internal/store/moderation.go`:

- `RejectSignature` (L52) overwrites `status` with `'rejected'` and **does not remember** the
  pre-rejection status.
- `UnrejectSignature` (L88) therefore has to *guess* the prior status. It infers it from
  confirmation history (L105–116):
  ```
  usedTokens = COUNT(confirmation_tokens WHERE signature_id = ? AND used_at IS NOT NULL)
  restoreStatus = usedTokens > 0 ? "confirmed" : "pending"
  ```
- **Bypassed** signatures (`verification_method = 'bypassed'`, admin-created / bypass flow) were
  confirmed *without* a used confirmation token → `usedTokens = 0` → restored to `pending`.

The public list requires `status = 'confirmed'`:
`ListPublishedNames` (moderation.go:145) → `WHERE publish_consent = 1 AND published = 1 AND
status = 'confirmed'`. So a `pending` (but published) signature is filtered out — the reported
disappearance.

Note: `PublishSignature` (moderation.go:16) only checks `publish_consent`, not status — so you can
publish a `pending` row, which then silently never shows publicly. That mismatch compounds the bug.

## Fix direction (decide during grill)
Two candidate approaches:
1. **Remember prior status across reject** — store the pre-rejection status (new column or audit
   lookup) and restore it verbatim on unreject. Removes the guess entirely. Cleanest.
2. **Fix the inference** to also treat bypassed/confirmed signatures as `confirmed` (e.g. infer from
   `verification_method` in addition to used tokens). Narrower, but keeps a heuristic.

Also decide whether `PublishSignature` should refuse (or the UI should hide "Publish" for)
non-`confirmed` rows, so publish and public-visibility stay consistent.

## Verify
- Repro: create a bypassed (confirmed) signature → reject → unreject → status must be `confirmed`,
  and with consent+published it appears in `ListPublishedNames`.
- Add store tests covering unreject of a bypassed-confirmed signature and of an email-confirmed one.

## Files
- `internal/store/moderation.go` (`RejectSignature`, `UnrejectSignature`, `ListPublishedNames`,
  possibly `PublishSignature`)
- `internal/service/moderation.go` (thin wrappers; likely unchanged)
