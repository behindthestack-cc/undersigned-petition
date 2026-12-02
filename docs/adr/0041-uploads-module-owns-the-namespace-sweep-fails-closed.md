# One Uploads module owns `/uploads/`, and the sweep fails closed

The `/uploads/` contract was spread over three packages, which shared it only as the string
`"/uploads/"`: web wrote files and served them, the locale router skipped the path, store parsed
references for garbage collection, and the CLI repeated the directory default. We decided that a
leaf package, `internal/uploads` (stdlib only), owns the whole contract:

- the directory default and the URL prefix;
- the type allowlist and the name derived from the file's bytes;
- the size cap;
- serving;
- the **Orphan** sweep.

Store keeps its SQL. `ImageReferences` returns every raw Image Block source and hero path, and
uploads decides which of them are its own.

## The sweep refuses instead of guessing

When any Block Document cannot be decoded, `gc-uploads` refuses. It names the document, exits
non-zero and deletes nothing, in dry-run as well as with `--apply`.

Before this change, the walk skipped an undecodable document without a word. The images that
only that document referenced therefore counted as Orphans and were deleted after a week. The
deletion hit the one document that was already broken, and it cannot be undone: Litestream backs
up SQLite, not the upload directory. A refused sweep costs one manual look. A wrong deletion
costs the image.

## The cap is checked at the request edge, not in `Store`

`uploads.LimitBody` wraps the request body in `MaxBytesReader(MaxBytes)` before anything parses it.
`adminPost` turns that overflow into 422 *file too large: maximum 10MB*. `Store` does not check the
size again: `MaxBytes` is a precondition of calling it. A check inside `Store` would look tidier
but loses three things:

- **The decorator spills the whole body to disk first.** `adminPost` parses multipart before the
  handler runs, and files above its memory limit go to temp files with no bound.
- **Article create treats its image as best-effort.** A `Store` error there is only logged, so an
  oversized image would still create the Article and return 303.
- **The cap has always counted the whole request**, multipart overhead included.

The cap had silently stopped applying on `POST /admin/uploads` and on Article create. Moving
those routes onto `adminPost` (ADR-0018) left the decorator parsing the body before the handler
set its limit. The test that guarded the cap kept passing for the wrong reason: its two-byte JPEG
header sniffs as `application/octet-stream`, so the type check rejected it first. Restoring the
cap is a deliberate change of behaviour, because `CONTEXT.md` promises 10MB.

## Consequences

- `POST /admin/articles/{id}/image` goes back onto `adminPost`. ADR-0018 says this fold was done,
  but on main the route had been registered without the decorator again, and its own preamble
  was the only place the cap still held. The fold depends on the golden test for that route
  staying identical apart from the cap change. If it does not, the registration stays as it is,
  and this ADR records the drift.
- The sweep reads Image sources by walking the Blocks directly, not through `Extract`. A source is
  a reference, not words, so ADR-0031 does not apply to it.
- Not decided here: the hero upload form re-saves the Article body and collapses it into one Rich
  Text Block. That bug belongs to the later "Publish is one act" work under ADR-0038.
