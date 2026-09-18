# Issue tracker: GitHub

Issues and specs for this repo live as GitHub issues. Use the `gh` CLI for all operations.

## Conventions

- **Create an issue**: `gh issue create --title "..." --body "..."`. Use a heredoc for multi-line bodies.
- **Read an issue**: `gh issue view <number> --comments`, filtering comments by `jq` and also fetching labels.
- **List issues**: `gh issue list --state open --json number,title,body,labels,comments --jq '[.[] | {number, title, body, labels: [.labels[].name], comments: [.comments[].body]}]'` with appropriate `--label` and `--state` filters.
- **Comment on an issue**: `gh issue comment <number> --body "..."`
- **Apply / remove labels**: `gh issue edit <number> --add-label "..."` / `--remove-label "..."`
- **Close**: `gh issue close <number> --comment "..."`

Infer the repo from `git remote -v` — `gh` does this automatically when run inside a clone.

## Pull requests as a triage surface

**PRs as a request surface: no.** _(Set to `yes` if this repo treats external PRs as feature requests; `/triage` reads this flag.)_

When set to `yes`, PRs run through the same labels and states as issues, using the `gh pr` equivalents:

- **Read a PR**: `gh pr view <number> --comments` and `gh pr diff <number>` for the diff.
- **List external PRs for triage**: `gh pr list --state open --json number,title,body,labels,author,authorAssociation,comments` then keep only `authorAssociation` of `CONTRIBUTOR`, `FIRST_TIME_CONTRIBUTOR`, or `NONE` (drop `OWNER`/`MEMBER`/`COLLABORATOR`).
- **Comment / label / close**: `gh pr comment`, `gh pr edit --add-label`/`--remove-label`, `gh pr close`.

GitHub shares one number space across issues and PRs, so a bare `#42` may be either — resolve with `gh pr view 42` and fall back to `gh issue view 42`.

## When a skill says "publish to the issue tracker"

Create a GitHub issue.

## When a skill says "fetch the relevant ticket"

Run `gh issue view <number> --comments`.

## Wayfinding operations

GitHub natively supports both relationships the `wayfinder` skill needs. Both REST endpoints take the
issue's **database id** (`gh api repos/{owner}/{repo}/issues/{n} --jq .id`), not its number, and the id
must be sent typed — `gh api -F` (integer), never `-f` (string), which 422s.

- **The map**: an issue labelled `wayfinder:map`. Tickets carry `wayfinder:research` / `:prototype` /
  `:grilling` / `:task`.
- **Make a ticket a child of the map**:
  `gh api --method POST repos/{owner}/{repo}/issues/{map}/sub_issues -F sub_issue_id={ticket_db_id}`
- **Wire a blocking edge** (native dependencies, so the frontier renders in GitHub's own UI):
  `gh api --method POST repos/{owner}/{repo}/issues/{blocked}/dependencies/blocked_by -F issue_id={blocker_db_id}`
- **List the map's children**: `gh api repos/{owner}/{repo}/issues/{map}/sub_issues --jq '.[] | "\(.number) \(.state) \(.title)"'`
- **Read a ticket's blockers**: `gh api repos/{owner}/{repo}/issues/{n}/dependencies/blocked_by --jq '.[].number'`
- **The frontier**: open children with every blocker closed and no assignee. A session **claims** a ticket
  by assigning it to the driving dev *before* any work: `gh issue edit {n} --add-assignee @me`.

### Conversion tracking (`/mark-converted`)

A closed decision ticket says *decided*, never *built*. The edge from a decision to the spec that
consumed it is carried by two labels, applied to the decision ticket:

- `wayfinder:converted` — a spec carries all of this decision.
- `wayfinder:converted-partial` — a spec took a slice; a remainder is still owed.

A decision with neither label is awaiting a spec.

- **Label a converted decision**: `gh issue edit {n} --add-label "wayfinder:converted"`, swapping
  `--remove-label "wayfinder:converted-partial"` in when a later spec finishes a partial.
- **Audit the map** — closed children carrying neither label:
  ```
  gh api repos/{owner}/{repo}/issues/{map}/sub_issues \
    --jq '.[] | select(.state=="closed")
          | select([.labels[].name] | (index("wayfinder:converted") // index("wayfinder:converted-partial")) | not)
          | "\(.number)\t\(.title)"'
  ```
- **The map's ledger**: a `## Handed off` section below **Decisions so far**, one line per spec,
  naming the decisions it consumed and, for a partial, the slice taken.
