# ISSUES

Here are the open issues in the repo:

<issues-json>

!`if [ -n "{{SPEC}}" ]; then gh api "repos/{owner}/{repo}/issues/{{SPEC}}/sub_issues?per_page=100" --jq '[.[] | select(.state=="open") | {number, title, body, labels: [.labels[].name]}]'; else gh issue list --state open --label ready-for-agent --limit 100 --json number,title,body,labels,comments --jq '[.[] | select([.labels[].name] | index("spec") | not) | {number, title, body, labels: [.labels[].name], comments: [.comments[].body]}]'; fi`

</issues-json>

The list above has already been filtered to issues ready for work: only
issues labeled `ready-for-agent`, and issues labeled `spec` are excluded
since specs are planning docs, not implementable work. When a spec number is
set ("{{SPEC}}" is not empty), the list is instead the open sub-issues of spec
#{{SPEC}} only: plan nothing outside it.

# TASK

Analyze the open issues and build a dependency graph. For each issue, determine whether it **blocks** or **is blocked by** any other open issue.

An issue B is **blocked by** issue A if:

- B requires code or infrastructure that A introduces
- B and A modify overlapping files or modules, making concurrent work likely to produce merge conflicts
- B's requirements depend on a decision or API shape that A will establish

Also read GitHub's native blocking links: for each issue run
`gh api repos/{owner}/{repo}/issues/<number>/dependencies/blocked_by --jq '[.[] | select(.state=="open") | .number]'`.
An issue with an open blocker there is blocked.

An issue is **unblocked** if it has zero blocking dependencies on other open issues.

For each unblocked issue, assign a branch name using the exact format `sandcastle/issue-{id}` (no slug or other suffix). This must be deterministic so that re-planning the same issue always produces the same branch name and accumulated progress is preserved.

# OUTPUT

Output your plan as a JSON object wrapped in `<plan>` tags:

<plan>
{"issues": [{"id": "42", "title": "Fix auth bug", "branch": "sandcastle/issue-42"}]}
</plan>

Include only unblocked issues. If every issue is blocked, include the single highest-priority candidate (the one with the fewest or weakest dependencies).

Always emit the `<plan>` tags, even when there is nothing to do. If there are no issues to work on at all, output `<plan>{"issues": []}</plan>` so the run can exit cleanly.
