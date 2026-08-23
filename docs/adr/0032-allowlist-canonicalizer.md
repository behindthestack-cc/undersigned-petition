# Rich text is canonicalized against an allowlist, replacing the regex denylist

`internal/domain/sanitize.go` was four regular expressions removing known-bad substrings. It is
**deleted**, and replaced by a hand-rolled walker over `golang.org/x/net/html` in
`internal/blocks` that parses the input and rebuilds it from an allowlist of eight elements and
one attribute: `p strong em s br a[href] ul ol li`.

The decisive fault in the old code is not any single pattern but that **it never parses**.
`strings.ReplaceAll(s, "javascript:", "")` is defeated by `java&#x09;script:`, `JaVaScRiPt&#58;`
and `jav&#x0A;ascript:` — all of which a browser executes and none of which the regex sees. A
denylist fails open on everything it did not enumerate; an allowlist fails closed.

## The sanitizer is a canonicalizer that happens to be safe

This is the part a future reader will not guess. Two other decisions depend on canonical form far
more than they depend on XSS safety: the translation `source_hash` (ADR-0034) is stable only if
`<b>`→`<strong>` and stray whitespace cannot move it, and the `Extract`/`Fill` round trip
(ADR-0031) holds only if decode's rewrite is a fixpoint. So the pass **rewrites** rather than
merely filtering — `b`→`strong`, `i`→`em`, `strike`/`del`→`s`, `div`→`p`, `span` unwrapped,
`&nbsp;`→space, whitespace runs collapsed, NFC normalization — and it runs at **both ends of the
codec**, on decode and on encode.

Encode catches the translator's output. Decode catches legacy rows, hand-edited JSON and restored
backups. The invariant bought is unconditional and is the point of the whole design:

> **A `Document` value in memory is canonical, whatever the row said.**

## Decisions bundled here

- **Hand-rolled over `bluemonday`.** `golang.org/x/net` is already a direct dependency, and
  `html.ParseFragment` does the genuinely hard part — spec-correct HTML5 tokenization and tree
  repair. bluemonday is battle-tested but is a *filter*, not a canonicalizer, and its surface area
  protects features run one does not use. Our policy is eight elements and one attribute; a
  ~120-line walker is auditable in full by one person.
- **Unwrap is the default disposition**, because the loss mode is cosmetic (`<div>foo</div>` →
  `foo`) rather than destructive. Full removal is reserved for elements whose text content *is*
  the payload: `script`, `style`, `iframe`, `object`, `embed`, `applet`, `template`, comments.
- **Never rejected at save.** Sanitization is normalization, not validation. A 422 reading "your
  paste contained a `<span>`" is a bad experience for something the system can silently fix
  correctly. Feedback belongs in the editor at paste time (ADR-0038).
- **`href` policy is decided by parsing, never by substring matching** — decode entities, parse
  with `net/url`, compare `u.Scheme` case-insensitively against `http`/`https`/`mailto`/relative.
  Substring matching is the exact fault this ADR removes; reintroducing it in the new code would
  be the worst possible outcome. A failing link has its `href` dropped and the `<a>` unwrapped, so
  a bad link degrades to plain words.
- **`rel` and `target` are the renderer's**, not the sanitizer's. Storing them pollutes the hash
  and bakes in a policy that is a lie the moment it changes.
- **`br` is in the allowlist**, which the original block-format list omitted. Without it,
  `<div>a</div><div>b</div>` collapses to `ab` under the unwrap rule.
- **Empty `<p>` is kept** (a blank line the author typed); **empty inline elements are pruned**
  (invisible, but they move the hash).
- **Three regexes collapse to zero.** `SanitizeHTML` becomes the canonicalizer;
  `BodyHasVisibleText` becomes a walk over `Extract`; and `stripHTMLTags` in `internal/web/seo.go`
  becomes `blocks.PlainText`. No second parser is introduced.

## Consequences

- **The read path pays one HTML parse per request**, because decode-side canonicalization is on
  it. Accepted and measured later rather than designed around; the alternative (encode-only plus a
  one-time backfill) buys a weaker invariant, where anything writing the table outside the codec
  renders unsanitized.
- **Deliberate double spaces do not survive.** This is the one rewrite that can destroy authorial
  intent, accepted for hash stability and recorded rather than buried.
- Moving the emptiness rule to `Extract` **fixes a latent bug**: an Article whose only content is
  a Heading or a Quote is non-empty, but the old HTML-string check had no `rich_text` to see and
  would have called it empty.
- **Idempotence is a tested property**, not an assumption: it lands as a third property on the
  `internal/blocks` fuzz target, with every historical denylist bypass pinned by name in the seed
  corpus.
- A `Content-Security-Policy` is the second layer behind this one and is deliberately **not**
  bundled here — the site vendors the standard Alpine build and uses inline `x-` attributes
  throughout (ADR-0002, ADR-0008), so a meaningful policy needs its own decision.
