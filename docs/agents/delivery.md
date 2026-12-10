# Delivery

How work moves from a spec to `main`. Product vocabulary lives in `CONTEXT.md`; this file holds
only the delivery-process terms. Use these exact terms in specs, tickets and agent prompts.

## Glossary

- **Spec** — a GitHub issue labelled `spec` that describes one shippable change. Its tickets are
  native sub-issues. A spec is a planning doc, never implemented directly.
- **Ticket** — one sub-issue of a Spec, small enough for one agent, naming the files it touches and
  its **Oracle**. Ordering between tickets is native `blocked_by`, mirrored as "Blocked by #n" in
  the body.
- **Integration Branch** — the branch a Spec's tickets merge into, cut from `main`. Only a finished,
  green Integration Branch merges to `main`.
- **Oracle** — the command whose output decides whether a ticket is done (e.g. "`make check` green",
  "Behaviour Diff shows only the `app.css` line"). Every ticket names its own.
- **Guardrail** — `make check`: formatting, vet, JS unit tests, Go tests and the stale-CSS check.
  Every agent runs it before committing; CI runs it on every push.
- **Smoke Suite** — `make e2e`: a small browser suite driving the admin editors against a real
  server on a throwaway database. Separate from the Guardrail; run when a change touches editor JS
  or admin templates, and by CI.
- **Behaviour Diff** — `scripts/behaviour-diff.sh <a> <b>`: captures every route, the CLI output and
  the schema of two commits on the same fixture database and prints the difference. The Oracle for
  "byte-identical" refactors; empty output means no observable change.
- **Runner** — one Sandcastle configuration (`claude` or `opencode`): an agent/model choice plus a
  container image. Both Runners share one orchestration and one set of prompts; they differ only
  in which agents they call.
- **Spec Run** — one Runner working one Spec's tickets in its own worktree, checked out on that
  Spec's Integration Branch. Several Spec Runs can proceed in parallel. Start one with
  `make sandcastle SPEC=<n>` (never `npm run sandcastle_*` in the main checkout); `make sandcastle-list`,
  `make sandcastle-clean SPEC=<n>` to tidy up. Full workflow and review steps:
  [sandcastle.md](sandcastle.md).
- **Stub Run** — a Spec Run on a throwaway Spec, used to prove the Runner machinery end to end and
  then rolled back: stub issues closed as not planned, branches and worktrees removed, nothing
  landed.
