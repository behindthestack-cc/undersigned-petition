# Content is a Block Document: one JSON document per (entity, stage, locale)

Both the **Petition Body** and an **Article** body stop being an HTML string in a column and become
a **Block Document** — a JSON envelope holding an ordered array of typed **Blocks** — stored as a
row in one shared `content_documents` table keyed by `(entity_type, entity_id, stage, locale)`.
Adding a language therefore adds **rows**, never columns, and the two entities share one content
*format* while keeping their different lifecycles (a Petition Version is immutable evidence;
an Article stages Working Copy vs Published Copy, ADR-0019).

The alternative was a `blocks` table — one row per block, with an order column. Rejected: every
read becomes a join plus a sort, reordering becomes an `UPDATE` over N rows, and a per-locale
block set has no natural key. A JSON document makes order *array position*, makes a document
atomic to read and write, and makes "the same document in another language" a sibling row.

## Decisions bundled here

- **Rows, not columns per locale.** The rejected shape — `body_en` / `body_de` / `body_fr` — would
  make adding Polish a hand-written `ALTER TABLE` plus a locale→column mapping at every read and
  write site, falsifying this repo's standing promise that *adding a locale = add the tag + its
  YAML file*. The decisive case is the admin's "show me every stale or unapproved translation"
  screen: one query here, effectively unwritable against columns.
- **The envelope is `{schema, title, blocks[], translation{}}`.** `schema` is an integer bumped
  only on a breaking format change. `title` is present on Articles, absent on Petition Versions.
  `translation` is the per-locale sidecar (ADR-0034).
- **Array position is the order.** No order column, no fractional or LexoRank ranks. Reorder is a
  splice. Fractional ordering solves a rows-in-a-table problem this choice removes.
- **Block ids are UUIDv4, minted in the editor, immutable for the block's life**, unique within a
  document, and **shared between a block and its translations** — that *is* the linkage, so there
  is no join table. Ids are opaque; nothing parses one.
- **Four block types in run one**: Rich Text, Heading, Image, Quote. No video embed, no CTA block,
  no columns, no tables.
- **Heading is a block type and `<h*>` is banned from Rich Text.** Two representations of one
  concept would leave the translator, any outline, and the styling disagreeing, and would give a
  heading no stable anchor id inside a blob. One concept, one representation.
- **`source_locale` is a column on the parent entity**, so exactly one source per entity is
  structural rather than a maintained `is_source` flag. **Any** supported locale may be the source
  — a German-first Article is authored in German and English is its translation — and it is
  **changeable**, which re-baselines the other locales as stale. For the Petition it is per
  **Version**, since each Version is independently authored.
- **Unknown top-level keys and unknown block types survive decode → encode**, so a rollback after
  a schema bump never destroys content.
- **The hero image stays out of the document.** `articles.image_path` remains a column: it is one
  per Article, not per locale, and the News index and OG tags read it without parsing JSON. Inline
  **Image** blocks are a different thing.

## Consequences

- `articles.title` / `body` / `published_title` / `published_body` and `petition_versions.body`
  become legacy and are dropped (ADR-0033). The `articles` row is metadata; the words live next
  door, and the News index reads the title through a generated column over `json_extract`.
- Blocks are shape-identical across every locale of an entity, which is what lets `Fill`
  (ADR-0031) stay a pure function.
