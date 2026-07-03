# Handoff: `update` → `article` filename drift

## What

The canonical domain term is **Article** (see `CONTEXT.md` → Content (CMS)). The glossary
explicitly rejects "Update" as a name because it collides with the software sense of updating a
record / an audited mutation's "content edit."

Two source files still use the old "update" name, contradicting the canonical term:

- `internal/service/update.go` — defines `ArticleService`
- `internal/store/update.go` — defines `Article` store methods

Everything *inside* these files already uses `Article` (types, methods, comments). Only the
**filenames** are stale.

## Proposed action (deferred)

Rename to match the canonical term:

- `internal/service/update.go` → `internal/service/article.go`
- `internal/store/update.go` → `internal/store/article.go`

Pure `git mv`, no code changes required (same package). Check for stale references in comments,
docs, and any tooling that greps by filename.

## Why deferred

Not blocking the article-publishing bug fix. Bundled here so it isn't lost; do it as an isolated
rename commit to keep the diff reviewable.
