## Agent skills

### Issue tracker

Issues are tracked in this repo's GitHub Issues via the `gh` CLI. External PRs are not a triage surface. See `docs/agents/issue-tracker.md`.

### Triage labels

The five canonical triage roles use their default label strings (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `CONTEXT.md` + `docs/adr/` at the repo root. See `docs/agents/domain.md`.

### Delivery

npm is the package manager (never pnpm). Run `make check` (the Guardrail) before every commit.
Run `make e2e` (the Smoke Suite) when a change touches editor JS or admin templates.
Implement a spec with Sandcastle: `make sandcastle SPEC=<n>` (never by hand in the main checkout); the full workflow and review steps are in `docs/agents/sandcastle.md`.
See `docs/agents/delivery.md`.
