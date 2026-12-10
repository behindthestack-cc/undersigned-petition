# Undersigned

**Undersigned** is a self-hosted platform for running one public petition, built for European
data-protection standards. A signature reveals a political opinion, which the GDPR treats as
special-category data, so privacy is designed in, not added on: every signature is confirmed by
email, the sign form never reveals whether an address has already signed, names appear publicly
only with the supporter's consent *and* the organiser's approval, supporters can withdraw and be
erased, and every administrative action is written to an audit log. Organisers write the petition
and news articles in a block editor and publish them in several languages; translations can
optionally be machine-made and are reviewed by a person before they go live. It ships as a single
Go binary with SQLite and runs on one small, inexpensive server, which makes it practical for
grassroots organisations and small initiatives. Each deployment runs one petition with its own look.

Server-rendered Go + SQLite + Alpine.js. Run `make` for every target.

```
make dev          # build CSS, run the server on :8080
make check        # the gate before every commit: fmt, vet, JS + Go tests, stale CSS, Playwright pin
make e2e          # browser smoke test of the editors (once: npx playwright install chromium)
```

npm is the package manager (not pnpm). Domain terms: `CONTEXT.md`. Decisions: `docs/adr/`.
Delivery terms (spec, ticket, oracle, ...): `docs/agents/delivery.md`.

## Implementing a spec with Sandcastle

Work is tracked as GitHub issues: a **spec** (label `spec`) with **tickets** as its sub-issues
(label `ready-for-agent`, blockers as native "blocked by" links). Sandcastle implements one spec's
tickets in Docker: per round, a planner picks the unblocked tickets, one agent per ticket implements
it on its own branch, a reviewer refines it, and a merger merges the branches into the spec branch.
Nothing is pushed, and nothing touches `main`.

```
make sandcastle SPEC=246 [BRANCH=spec/246] [BASE=main] [RUNNER=claude|opencode]
make sandcastle-list
make sandcastle-clean SPEC=246 [BRANCH=spec/246]
```

- `SPEC`: the spec issue number. Only its open sub-issues are worked.
- `BRANCH`: the spec's integration branch; it collects all of the spec's tickets. Default `spec/<n>`;
  name it freely, e.g. `BRANCH=delivery/1-guardrails`.
- `BASE`: the branch a new `BRANCH` is created from (ignored if `BRANCH` exists). Default `main`.
  Use another spec's branch when this spec builds on unmerged work, e.g. `BASE=spec/230`.
- `RUNNER`: `claude` (Claude Code) or `opencode` (OpenRouter models). Default `claude`.
- The run happens in its own worktree `../petition-spec-<n>`, so several specs can run in parallel
  (one terminal each). Rerunning reuses the worktree and works only the still-open tickets.
- `sandcastle-list`: which spec worktrees exist, i.e. what is in flight or still to clean up.
- `sandcastle-clean`: after the spec is merged into `main`. It removes the worktree and deletes the
  branch only if git sees it merged (after a squash merge it keeps it and prints `git branch -D`).

Never run `npm run sandcastle_*` in the main checkout: it works all specs at once, merges into
whatever branch is checked out, and leaves Linux `node_modules` behind.

Setup, once: copy `.sandcastle_claude/.env.example` to `.env` (same for opencode). `GH_TOKEN` may
stay empty: the host's `gh auth token` is injected.

## Reviewing a finished spec

Work in `../petition-spec-<n>`. Steps 1–3 and 9 always; the rest when they apply.

1. **Finished?** The run ends with "All done." Every sub-issue is closed:
   `gh api repos/behindthestack-cc/undersigned-petition/issues/<n>/sub_issues --jq '.[]|"\(.number) \(.state)"'`.
   An open one failed or was blocked: read `.sandcastle/logs/`.
2. **Really landed?** The merger closes a ticket once its branch is merged, without checking the
   content. `git log --oneline main..HEAD` shows one commit per ticket; check each against its
   ticket's acceptance criteria.
3. **Green?** `git merge main`, then `make check` (+ `make e2e` if editor JS or admin templates changed).
4. **Unintended changes?** `scripts/behaviour-diff.sh main HEAD` captures every route and the CLI of
   both commits; every difference must be one the spec asked for (none for a pure refactor).
5. **Pinned behaviour respected?** If the first ticket recorded today's behaviour as tests, only the
   tickets meant to change it may touch them: `git log <first-ticket-sha>..HEAD -- <those tests>`.
6. **Looks right?** `make run` there and click through every changed screen, phone and desktop.
7. **Diff sane?** `git diff --stat main...HEAD`: a size no ticket explains is a defect until explained.
8. **Problem found?** File a fix ticket as a sub-issue of the spec (`ready-for-agent`, cause +
   acceptance criteria), run `make sandcastle SPEC=<n> BRANCH=<same>` again, back to step 3.
9. **Merge:** `git checkout main && git merge --no-ff <branch> -m "Merge spec #<n>: ... Closes #<n>"`
   and push, or push the branch and open a PR (CI runs `make check` + `make e2e`). Then pull `main`
   and `make sandcastle-clean SPEC=<n>`.
