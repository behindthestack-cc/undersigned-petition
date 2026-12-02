# One Content Document module owns the Working and Published Copies; each entity keeps its dirty rule

`content_documents` is one table with one shape, `(entity, stage, Locale) → document, rev,
last saved` (ADR-0030). Every operation on it was nevertheless hand-written per entity, about
twenty statements across `article.go`, `petition.go` and `review.go`, with `'en'` hard-coded
throughout. The Fallback Chain walk and its staleness check, the rev read, the optimistic save, the
upsert and the insert at rev 1 each existed two to seven times.

We decided that one unexported module in `internal/store` (`content_document.go`) owns every
runtime read and write of a **Content Document**. It can load one Content Document or a pair, save
the Working Copy against a rev, promote Working → Published, reset Published → Working, report the
rev, and resolve the public document through the **Fallback Chain** with staleness. The Article and
Petition stores keep only what is theirs: the slug, the hero image, Version minting, the count,
goal and open state, the Source Locale column, and which Version is the latest.

This is a pure refactor. Nothing a reader or the Admin sees changes.

## Decisions bundled here

- **It is inside `store`: not a package of its own, and not called by services.**
  - ADR-0041 already decided that store keeps its SQL.
  - Promote, reset and Version minting must run inside the unexported `audited` transaction.
  - The service layer fails the deletion test. Article Publish generates and freezes the slug, the
    clock is injected there, and Petition save computes the hash. ADR-0011's narrowing store
    interfaces stay as they are.
  - The exported store surface is unchanged, so service and web are untouched.
- **Every operation takes its querier explicitly** (`*sql.DB` or `*sql.Tx`). The pool has one
  connection, so an operation that reaches for the store's own handle inside `audited` deadlocks
  rather than failing.
- **It deals in stored bytes, not re-encoded documents.** Writes take the encoded string and reads
  return it. Three callers depend on this:
  - the admin editor embeds the stored JSON verbatim;
  - the Petition's dirty rule compares it;
  - minting a Petition Version copies it.

  Re-encoding would run the Canonicalizer (ADR-0032) and change the bytes. Decoding is a helper
  that callers choose to call.
- **The module holds no Unpublished changes rule, and the two rules are deliberately not unified.**
  - Article: published, and the title, rendered body or hero image path differ. The hero image is
    the Article's own, outside the document.
  - Petition: the stored document differs at all.

  The two rules give different answers to an invisible change, such as a block id or a translation
  record. Choosing one is a behaviour decision to make on its own, not as a side effect of a
  refactor. Discard's inline copy of the Article rule collapses onto the Article's own rule.
- **There is one Fallback Chain walk.**
  - The Petition's walk also appended the Source Locale. That append was unreachable: the query
    fetches only chain Locales, and the normalised chain already holds every registered Locale.
    ADR-0036's totality comes from that normalisation, not from the append.
  - When no Locale has a document, the outcome stays per entity: an Article gets a 404 (and a blank
    entry in the News list), the Petition gets a 500.
- **Locales are passed exactly as today.**
  - Editor paths use one named constant, `en`.
  - Public and signature-detail reads use the Source Locale.
  - Moving editor paths to the Source Locale changes behaviour on a non-`en` source, so it belongs
    to per-Locale editing (the translation review spec).
- **Ownership is enforced by a test.** No non-test file in `store` may name the table except:
  - the module;
  - `db.go`, whose migrations and seed are frozen history (ADR-0033);
  - the Uploads reference reader, which scans every row for Image sources, a different job owned
    by ADR-0041.

## Considered options

- **Its own package, `internal/content`.** Rejected. It would need `audited`'s transaction and
  store internals, and ADR-0041 kept SQL in store.
- **An exported module that services call.** Rejected. It widens every service interface, touches
  web, and the service layer earns its place.
- **The module hosts both dirty rules.** The owner allowed it. Rejected because the Article's rule
  needs the hero image path, which the module must not know about.

## Consequences

- **Today's rev arithmetic and stamps are reproduced exactly**, defects included, and pinned by a
  golden captured before the refactor. The defects are filed: rev on Discard (#219), the save hash
  computed three ways (#220), missing `last_saved_*` stamps (#221). Each is now a fix in one place.
- **Decode-error policy stays per call site.** The module returns errors. The admin Article reads
  and signature detail keep swallowing them, and public resolution keeps returning them.
- **Admin pages that joined `articles` to `content_documents` now run an entity query plus a module
  load:** one or two extra queries per page. Accepted.
- **The Petition publish read of the Working Copy moves inside the minting transaction.** It was
  outside, and no oracle can observe the difference.
