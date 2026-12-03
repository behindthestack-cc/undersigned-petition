#!/usr/bin/env bash
# One-command Spec Run: worktree + branch + .env + npm ci + sandcastle launch.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: scripts/sandcastle-spec.sh <runner> <spec> <branch> [base]

  runner  claude | opencode
  spec    parent issue number (SPEC=<spec>)
  branch  integration branch for the Spec Run (created from [base] if missing)
  base    start point for a new branch (default: main)

Creates ../petition-spec-<spec> (next to the main checkout), links the
Runner's .env from the main checkout, runs npm ci, then
SPEC=<spec> npm run sandcastle_<runner>. Prints teardown commands at the end.
USAGE
}

if [ $# -eq 0 ] || [ "$1" = "-h" ] || [ "$1" = "--help" ]; then
  usage
  exit 0
fi
if [ $# -lt 3 ] || [ $# -gt 4 ]; then
  usage >&2
  exit 2
fi

runner=$1 spec=$2 branch=$3 base=${4:-main}

# 1. validate the runner
case "$runner" in
  claude | opencode) ;;
  *) echo "unknown runner: $runner (claude | opencode)" >&2; exit 2 ;;
esac
case "$spec" in
  '' | *[!0-9]*) echo "spec must be an issue number: $spec" >&2; exit 2 ;;
esac

# main checkout = first entry of the worktree list, whatever worktree we run from
main=$(git worktree list --porcelain | sed -n '1s/^worktree //p')
wt="$(dirname "$main")/petition-spec-$spec"

# 2. branch
if ! git show-ref --verify --quiet "refs/heads/$branch"; then
  git branch "$branch" "$base"
fi

# 3. worktree
if [ -d "$wt" ]; then
  echo "reusing worktree $wt"
else
  git worktree add "$wt" "$branch"
fi

# 4. .env from the main checkout
envsrc="$main/.sandcastle_$runner/.env"
if [ ! -e "$envsrc" ]; then
  echo "missing $envsrc" >&2
  exit 1
fi
mkdir -p "$wt/.sandcastle_$runner"
ln -sfn "$envsrc" "$wt/.sandcastle_$runner/.env"

# 5 + 6. install and launch
cd "$wt"
npm ci
SPEC=$spec npm run "sandcastle_$runner"

# 7. teardown
cat <<TEARDOWN

Teardown (not run):
  git -C "$main" worktree remove --force "$wt"
  git -C "$main" branch -D "$branch"
TEARDOWN
