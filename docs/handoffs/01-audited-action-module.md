# Handoff 1 — The audited-action transaction module (TOP RECOMMENDATION · Strong)

**Deepen the audit-log-in-transaction invariant into a single owning module.**

## The invariant (load-bearing)

CONTEXT.md, "Audit Log": *"append-only, tamper-evident record of every state-changing admin action …
**Written in the same transaction as the action.**"* Covers Reject/Publish, settings (Verification Bypass, Goal),
open/close, content edits, CSV Export, login + failed logins.

## Problem (shallow / missing deep module)

There is **no module that owns this invariant**. It's a hand-copied convention. Every mutating store method does:

```
tx, _ := s.db.Begin()
defer tx.Rollback()
    ...the state change...
    writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: "...", TargetID: ...})
return tx.Commit()
```

Nothing in the type system requires a mutating tx to write an audit entry. `writeAuditTx` is a shallow 1-INSERT
helper. Deletion test **passes** — remove the convention and the same complexity reappears across ~13 methods.

## Key locations

- `AuditEntry` struct: `internal/store/admin.go:18`
- `writeAuditTx(tx *sql.Tx, e AuditEntry)` helper (unexported, tx-coupled — the safe path): `internal/store/moderation.go:202`
- **11 `writeAuditTx` call sites:** `petition.go:50,99,127` · `moderation.go:44,65,105,158` · `update.go:41,68,91` ·
  `bypass.go:45` · `purge.go:80`

## Three pieces of live evidence the convention already broke

1. **Missing audit entry (real gap):** `internal/store/bypass.go:54` `CreateSignatureBypassed` creates a
   `confirmed`/`bypassed` signature and bumps `confirmed_count` but writes **no audit entry** — yet CONTEXT.md
   ("Verification Bypass") says bypassed signing *"is audit-logged."* Only the toggle `SetBypassVerification`
   (`bypass.go:21`) is audited. **Re-read `bypass.go:54-97` first to confirm.**
2. **Divergent second implementation:** the login path does not use `writeAuditTx`; it inlines its own
   `INSERT INTO audit_log` at `admin.go:109` (login_failed, via `RecordFailedLoginWithAudit` @94) and `admin.go:141`
   (login_success, via `CreateSessionWithAudit` @119). Two tx-coupled implementations free to drift.
3. **Tx-free escape hatch:** `admin.go:179` `WriteAuditLog(entry)` runs a bare `s.db.Exec` **outside any
   transaction**; used by `ReviewService.ExportSignatures` (`internal/service/review.go`).

→ Three ways to write audit rows exist today: `writeAuditTx` (tx, unexported), inline admin.go SQL (tx),
`WriteAuditLog` (no tx, exported).

## Solution direction (grill first, don't build)

One deep module owning atomicity + audit so "state change without audit" is unrepresentable. Design-it-twice shapes:

- **Transaction runner:** `store.audited(entry AuditEntry, fn func(*sql.Tx) error) error` owning
  Begin/Rollback/Commit and writing the entry in the same tx.
- **`AuditedTx` type** whose `Commit()` refuses unless an entry was recorded.

Grilling questions:
- Scope: which are *admin state changes* (must audit) vs *supporter actions* (Sign/Confirm/Withdraw — currently
  unaudited, likely correct)? The module must serve the former without forcing the latter.
- Keep or delete tx-free `WriteAuditLog`? Export *is* on the audited-actions list but has no mutation to be atomic with.
- Fold the two admin.go login INSERTs (they run inside larger txns).
- Where does the seam live, and what becomes the test surface?

## Wins

Locality (fix once) · invariant enforced by interface not memory · closes the bypass gap + collapses the divergent
copy & tx-free hatch · ~13 dances absorbed; one runner, N call sites.

No ADR currently governs this pattern (0001–0008 exist).
