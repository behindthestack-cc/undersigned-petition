# Legacy bodies move to Block Documents in a clean cut, with no converter

The migration to Block Documents (ADR-0030) **seeds** one document per entity by wrapping the
existing body verbatim, then **drops** `petition_versions.body` and all four Article title/body
columns **in the same release** as the read-site rewrites. There is no HTML→blocks converter, no
dual-shape renderer, and no transitional period in which both representations are readable.

A future reader will not guess why, so: **the entire corpus at migration time was dev seed** —
one Petition Version of 48 characters, two test Articles of 59 and 7 bytes, and no production
usage whatsoever. A converter that parses arbitrary legacy HTML into typed blocks is a real piece
of work, and it would have been written to convert three test rows. The premise is what justifies
the decision; if it were false, the decision would be wrong.

## Decisions bundled here

- **Seeding is a pure, frozen transformation.** The Petition Body is plain text in a `<textarea>`
  (only Articles are `contenteditable` HTML), so it is HTML-escaped and split on blank lines into
  `<p>` runs inside one Rich Text block. Article HTML is written **unsanitized** — the
  canonicalizer runs on *decode* (ADR-0032), so the row stays as the migration wrote it and the
  document read back from it is clean. This is why the sanitizer is not a prerequisite of the
  migration.
- **Representation is not content.** A Petition Version's immutability (ADR-0005) and the "what
  did this person sign?" promise constrain the **words**, not their encoding, so converting a
  signature-bearing Version is not an edit.
- **Any *future* conversion must freeze the pre-conversion string** as `legacy_source` in the
  envelope. The rule above holds only while the transformation is lossless and mechanical; a
  future conversion over real content must keep the evidence.
- **The Petition seeds two rows**, `working` and `published`, not one — it has a Working Copy now
  (ADR-0038), and without both the first autosave has nothing to fork from.
- **The rollback net is Litestream restore**, not a dual-shape renderer. A permanent fallback path
  that reads the old columns would outlive its usefulness by years and would quietly become a
  second source of truth.

## Consequences

- Staging stops being column-copy SQL and becomes a **row copy** across `content_documents`, with
  block ids preserved so the translation sidecar's keys still resolve. Which locales are eligible
  to be promoted is ADR-0034's.
- The seven read sites that touch legacy body columns are rewritten in the same release. There is
  no window in which one of them still reads a dropped column.
