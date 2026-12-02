# Extract / Fill is the one text seam, document-level and total

Every consumer that needs "the words out of a Block Document" — the translator, the emptiness
check, the meta-description builder, and anything later like search indexing or a word count —
goes through one pair of functions in `internal/blocks`:

```go
func Extract(doc Document) []Slot
func Fill(doc Document, slots []Slot) (Document, []SlotPath)
```

A **Text Slot** is `{Path, Text, Policy}`: a stable address, a replaceable string, and the
**Slot Policy** declared by the block type. `Extract` returns slots in document reading order —
envelope `title` first, then blocks in array order, fields in registry order. One seam, one
ordering guarantee, one round-trip property.

## Decisions bundled here

- **Document-level, not block-level.** The obvious shape, `Extract(block)`, cannot reach `$.title`
  — which lives on the envelope, in no block — and cannot own a document-wide reading order.
  Every real consumer holds a whole document anyway. The block-type registry stays block-level as
  a package-private `slotsOf(block)`.
- **`Fill` knows nothing about policy, and is total.** It writes the text it is given at the paths
  it is given, leaves every other slot alone, and returns the paths it could not place. There is
  no error return. The tempting alternative — `Fill` consults policy and merges from a source
  document — puts translation-workflow semantics inside a format primitive and makes it a
  three-argument fallible merge.
- **Inheritance falls out of composition, not out of `Fill`.** The translation write path is two
  pure calls: fill the *source* document with the translated slots (so unset `manual` slots are
  already correct, because `Fill` never touched them), then fill the result with this locale's
  human-set overrides. The three-way merge is two total functions.
- **The Slot Path is one identifier with three consumers**: `Fill`'s write address, the key the
  translation sidecar hangs provenance off (ADR-0034), and the wire id in the translator call
  (ADR-0035). Path uniqueness within a document is a *precondition*, which is why decode rejects
  duplicate block ids.
- **A Text Slot carries no provenance.** Provenance is dynamic per-locale state in the sidecar;
  putting it on `Slot` would couple this seam to workflow.
- **Link `href`s are not slots.** They were briefly both — a `machine` slot holding the whole HTML
  string *and* `shared` slots holding substrings of it. Overlapping slots make `Fill`'s write
  order significant and force a parse → re-serialize that breaks the round trip on any
  non-canonical document. The tokenizer owns hrefs and re-injects them from source (ADR-0035),
  which *is* "shared" semantics achieved structurally rather than declared.
- **One private walker drives both directions**, so the round trip is structural rather than a
  matter of discipline: there is no second traversal that can drift from the first.
- **`internal/blocks` is a leaf package.** No dependency on `store`, `service` or `web`, so every
  layer may import it. It owns the envelope type, the block-type registry, the walker,
  `Extract`/`Fill`, the canonicalizer (ADR-0032), and the tokenizer and hash (ADR-0035).

## Consequences

- Two properties are tested, not one, by **Go's native fuzzing over the document JSON** (the repo
  has zero test dependencies and this keeps it that way):
  `Fill(d, Extract(d)) == d`, and `Extract(Fill(d, vs)) == vs` for a marker-substituted slot set.
  The first alone passes if a registry field is emitted by `Extract` but silently unwritable by
  `Fill`; the second is what catches that.
- The same fuzz target later carries canonicalizer idempotence (ADR-0032) and byte-level
  preservation of unknown blocks — four properties on one target.
- Later properties may live on their own fuzz targets in their own files, seeded from the same
  corpus (`FuzzSummary`, `FuzzStaleSlots`): one corpus, several targets, so parallel work does not
  collide in one function.
