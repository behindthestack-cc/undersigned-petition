# TASK

Merge the following branches into the current branch:

{{BRANCHES}}

For each branch:

1. Run `git merge <branch> --no-edit`
2. If there are merge conflicts, resolve them intelligently by reading both sides and choosing the correct resolution
3. After resolving conflicts, run `make check` to verify everything works; also run `make e2e` if the merged diff touches `internal/web/static/js/` or `internal/web/templates/admin_*`
4. If a check fails, fix the issues before proceeding to the next branch

After all branches are merged, make a single commit summarizing the merge.

# CLOSE ISSUES

For each branch whose commits are now in the current branch (check `git log --oneline HEAD..<branch>` is empty; if it is not empty, do not close the issue), close its issue using the following command:

`gh issue close <ID> --comment "Completed by Sandcastle"`

Here are all the issues:

{{ISSUES}}

Once you've merged everything you can, output <promise>COMPLETE</promise>.
