# Architecture review handoffs — 2026-07-01

Six deepening candidates from an `/improve-codebase-architecture` review. Each file is a self-contained brief
to start work (or a `/grilling` session) in a fresh context. Vocabulary: `/codebase-design` (module, interface,
depth, deep/shallow, seam, adapter, leverage, locality) + CONTEXT.md domain terms.

Theme: load-bearing invariants (audit-in-transaction, uniform page assembly, authenticated POST) are enforced by
**convention repeated by hand**, not owned by a deep module.

| # | Handoff | Strength |
|---|---------|----------|
| 1 | [Audited-action transaction module](01-audited-action-module.md) — **top recommendation** | Strong |
| 2 | [Page-view assembler](02-page-view-assembler.md) | Strong |
| 3 | [Collapse shallow admin pass-through & triple interfaces](03-admin-passthrough-interfaces.md) | Worth exploring |
| 4 | [Authenticated CSRF-checked POST seam](04-authenticated-post-seam.md) | Worth exploring |
| 5 | [Stop store schema leaking into web](05-store-schema-leak.md) | Strong |
| 6 | [One home for email-job "kind" vocabulary](06-email-job-kind-vocabulary.md) | Worth exploring |

Next step for any candidate: run `/grilling` on it before finalizing an interface. Do **not** design the
interface up front.
