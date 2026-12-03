# Triage Labels

The skills speak in terms of five canonical triage roles. This file maps those roles to the actual label strings used in this repo's issue tracker.

| Label in mattpocock/skills | Label in our tracker | Meaning                                  |
| -------------------------- | -------------------- | ---------------------------------------- |
| `needs-triage`             | `needs-triage`       | Maintainer needs to evaluate this issue  |
| `needs-info`               | `needs-info`         | Waiting on reporter for more information |
| `ready-for-agent`          | `ready-for-agent`    | Fully specified, ready for an AFK agent  |
| `ready-for-human`          | `ready-for-human`    | Requires human implementation            |
| `wontfix`                  | `wontfix`            | Will not be actioned                     |

When a skill mentions a role (e.g. "apply the AFK-ready triage label"), use the corresponding label string from this table.

## `spec`

Beyond the five triage roles, this repo uses one extra label: `spec`, applied by `/to-spec` to the
spec issue it publishes. It marks the issue as a planning doc rather than implementable work — the
sandcastle planner (`.sandcastle_shared/plan-prompt.md`) filters `spec`-labelled issues out of its
candidate list, so a spec can carry `ready-for-agent` without an agent trying to implement it.
Tickets broken out of a spec by `/to-tickets` get `ready-for-agent` and no `spec` label.

Edit the right-hand column to match whatever vocabulary you actually use.
