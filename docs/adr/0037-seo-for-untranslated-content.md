# Search engines see only the locales an entity really has

Today every page advertises itself in all three languages unconditionally. That is true for
chrome-only URLs and false for an untranslated Article: `/en/news/x`, `/de/news/x` and
`/fr/news/x` serving byte-identical English prose is a hand-built duplicate-content cluster, and
each URL additionally *claims* to be the version for a language it is not in.

The fix is not "articles are special". It is a **test**, recorded so there is an answer when a new
page type appears:

> **Is the page mostly the document, or mostly the site?**

| page | verdict | treatment |
|---|---|---|
| `/{lang}/news/{slug}` | the document **is** the page | **narrows** to locales with their own `published` row |
| `/{lang}/` (petition) | mostly the site — nav, form, labels, count, with one body inside | unchanged, all locales |
| `/news`, `/privacy`, `/contact`, `/confirm`, `/withdraw` | no content document at all | unchanged, all locales |

Dropping `/de/` from the cluster is the tempting symmetry and is wrong: it would remove the German
front door of the entire site from search on the strength of one fallen-back block.

## Decisions bundled here

- **A fallen-back article URL canonicalises to the resolved locale's URL.** If `/de/news/x` is
  excluded from the cluster but still declares itself canonical it becomes an orphan — an English
  page in the German section, belonging to no cluster, competing with the page it duplicates.
  Worst of both. Cost, named: that article stops appearing in German search results; it was
  English anyway. **Self-healing** — publish the German translation and the canonical flips back
  to self with no cleanup.
- **The sitemap follows the same rule.** Handing search a URL that the canonical just disowned is
  self-contradictory, so `/news/{slug}` emits only self-resolving locale URLs and its alternates
  become **per-article** rather than one block stapled to every entry. Shape matters: one bulk
  "which (entity, locale) pairs have a published row" query, never N probes.
- **x-default is anchored to the Default Locale, never the Fallback Chain head.** x-default answers
  *"we don't speak your language"*, which is the same question the `/` redirect answers, and that
  is Default Locale's job (ADR-0036 separated the two). Tying it to the chain would silently move
  it every time an operator reorders preferences. **Backup**: because source locale is per-entity,
  an article can be German-authored and never translated, so if the Default Locale has no
  `published` row, x-default falls to the first chain locale that does. Total, because the
  normalised chain contains every registered locale.
- **`og:locale:alternate` deliberately does *not* narrow.** Open Graph describes what language
  *the page* is in, and on a fallen-back page the nav, buttons and form genuinely are in that
  language. Recorded explicitly so nobody "fixes" it later for symmetry.
- **`<html lang>` stays the chrome's language; the rendered document is wrapped in its own `lang`.**
  Two attributes, which is what lets a screen reader switch pronunciation mid-page instead of
  reading English prose with German phonetics.
- **The News index lists everything, with a language label.** Omitting untranslated articles is
  consistent with the rule above and was the live alternative. Three things outweigh it: **the
  robot has an alternative and the reader does not** (search still has `/en/news/x`; a reader
  browsing `/de/news` has no such route); omitting risks a near-empty index on a live campaign;
  and omitting **leaks the review queue by difference**. The label is what makes listing work — it
  removes the thing that made omitting attractive, a German list silently pretending to be German.
- **The language switcher stays content-unaware** — every locale always enabled, always linked.
  Making it content-aware costs N document probes per render *and* leaks the review queue: a
  greyed-out DE reads as "German is pending approval".

## Consequences

- The store grows **`AvailableLocales(entity, stage)`** beside `Resolve`. It is not derivable from
  a resolution — the head tags need the whole set, not the one that won — and both need bulk forms
  so the news index and sitemap stay at one query per page.
- **Nothing per-block ever reaches a reader.** Staleness is one document-level banner in public
  (the OR over the document's slots) and per-block only in the admin editor. Slot-level precision
  is actionable for a reviewer and noise for a reader, who only needs to know whether to trust the
  page.
- The notice component carries **up to two independent lines** — not in your language, and out of
  date — **never a reason**, and **never a language name inside a sentence** (that would need every
  language declined into every language, N² catalog rows). The resolved language appears only as a
  label carrying its own endonym.
- **Signing is unchanged** when the petition body falls back or is stale. A Supporter signs the
  **Version** (ADR-0005) and the rendered locale is presentation, not identity; blocking until
  translated would kill German and French signups in exactly the window they matter most.
- A live defect is fixed on the way: x-default was hardcoded in the layout and computed in the SEO
  builder, two sources of truth agreeing only because the default happened to be `en`.
