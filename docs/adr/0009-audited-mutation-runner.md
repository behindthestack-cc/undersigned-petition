# Audit is owned by a transaction runner, not a copied convention

Every **audited mutation** goes through one unexported runner in package `store` —
`s.audited(func(tx *sql.Tx) (AuditEntry, error) ) error` — which owns `Begin/Rollback/Commit`,
writes the returned entry via a single shared `insertAudit` helper, and commits atomically. This
replaces a hand-copied `Begin/…/writeAuditTx/Commit` dance duplicated across ~13 store methods,
plus two inline `INSERT INTO audit_log` copies in the login paths and a tx-free `WriteAuditLog`
escape hatch. The invariant — *no state change without an audit entry in the same transaction* —
is now enforced by the seam instead of by memory.

## Considered Options

- **Mutation-anchored runner (chosen).** The module guarantees atomicity+audit for state changes.
  **Export** is an *audited read* (it mutates nothing), so it does not fit the runner; it keeps a
  dedicated, honestly-named public method `RecordReadOnlyAudit` that shares the same `insertAudit`
  helper. Strongest guarantee where mutations happen; one INSERT implementation; one clearly
  labelled exception.
- **Audit-anchored superset.** One door for *all* audit writes, tx optional. Rejected: to include
  Export it would have to accept "no mutation" as normal, softening the "state change ⇒ log"
  guarantee that motivated the work.
- **Shape: work-returns-entry vs entry-up-front vs guarded `AuditedTx` type.** Chose
  work-returns-entry because entries sometimes need a value produced *inside* the tx (e.g. a
  freshly-inserted signature's id as `TargetID`), which an entry-up-front runner cannot express.
  The guarded-tx type was rejected as more surface area than needed: bulk actions loop one
  self-contained transaction per row, so the module only ever writes **one entry per tx**.

## Consequences

- Closes a real gap: `CreateSignatureBypassed` now writes a `sig_bypassed` audit entry (CONTEXT.md
  required it; the old code wrote none).
- The runner rejects a blank entry (empty `Action`/`Actor`, zero `Timestamp`) by rolling back, so
  the "you must return an entry" signature can't be satisfied with `AuditEntry{}`.
- Public behaviour is otherwise unchanged, so existing `internal/web` / `internal/service` tests
  are the regression net; the runner's own rollback/guard semantics are pinned by new
  `internal/store/audit_test.go` tests.
- `Export` audit remains outside any transaction by design — the one audited action with nothing
  to be atomic with.
