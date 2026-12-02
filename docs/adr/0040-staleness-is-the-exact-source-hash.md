# Staleness is the exact source hash, so a typo fix is stale

A translated **Text Slot** is **Stale** when the stored hash no longer matches `SourceHash` of the
source slot. `SourceHash` is computed over the slot's tokenized bytes, which are exactly what the
translator receives (ADR-0035). It replaces a word-token hash that lowercased its input, dropped
everything outside `[a-z0-9]`, and ran over raw HTML.

## Why not a normalized hash

A hash that ignores case and punctuation looks kinder: fewer stale notices after small fixes. It
was the old behaviour, and the brief for this change assumed it would carry over. It is rejected
for three reasons:

- **The job re-translates only stale slots.** If a fix does not change the hash, it never reaches
  the translation. The German page keeps the typo indefinitely.
- **In German, case carries meaning.** *Sie* and *sie* are different words.
- **The old hash could not see accents.** Treating every non-ASCII letter as a separator made
  *für* → *för* invisible. On a German and French site, that is the edit most likely to matter.

The glossary already expected this: a stale document still renders with a notice, so a typo fix
costs a notice, not a page in another language.

## Verdicts

- Stale: a word, case, punctuation, whitespace or accent change; adding or removing markup (the
  translation lacks that Token).
- Not stale: swapping one tag for another, or editing a link target. Tokens are positional and
  carry neither; both are re-injected from the source.
- Stale: a source slot that was deleted or emptied. The old code used `""` to mean "could not
  resolve" and skipped those slots, so a block deleted from the source never marked its
  translation stale.

## Consequences

- Changing this hash once translation records exist marks every stored translation stale, so it
  is hard to reverse. At this decision no production code wrote them, so there was nothing to
  migrate.
- Source slots a translation does not cover (a block added after translation) are **not** decided
  here; see Open Questions in `CONTEXT.md`.
