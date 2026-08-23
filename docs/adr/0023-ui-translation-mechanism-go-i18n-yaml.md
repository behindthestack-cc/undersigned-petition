# UI translation mechanism: go-i18n + per-locale YAML snippet catalog

> **Sharpened by ADR-0036.** "No locale threads into domain/service/store" means **no translated
> prose** below the web edge. Locale as a *data / dispatch axis* was never the target — ADR-0022
> already put `locale` on `email_jobs`, and `content_documents` is keyed by locale by construction,
> so content-document resolution happens in the store.

How app-authored strings actually get translated, given the routing and scope fixed in ADR-0022.
The design constraint that shaped every choice below: **missing translations must fail loudly**, and
the domain must not learn what a "language" is.

## Decision

**A per-locale YAML catalog, rendered through `github.com/nicksnyder/go-i18n/v2`, reached from
templates by a per-request `$.T` helper — with loudness enforced at our seams, not the library's
defaults.**

### The catalog

- **One embedded YAML file per locale** — `en.yaml`, `de.yaml`, `fr.yaml` (at `internal/web/i18n/`,
  `//go:embed`-ed into the single binary, consistent with templates/static). One big multi-locale
  file was rejected: worse diffs, and a translator can't be handed a single self-contained file.
- **Dotted, area-namespaced message IDs** — `nav.news`, `sign.submit`, `admin.*`, `email.*`. Plural
  strings use go-i18n's `one`/`other` maps; interpolation uses go-i18n's `{{.var}}` template syntax:
  ```yaml
  count.bare:
    one:   "{{.count}} person has signed"
    other: "{{.count}} people have signed"
  ```
  Any message ID whose call site passes a `count` kv pair drives CLDR plural selection (see `Loc.T`),
  so it must define every plural form its locale's CLDR rules require (e.g. English/German need
  `one`+`other`) even when the visible wording barely changes — a flat scalar string only has an
  implicit `other` form and panics at request time for a `count` value that resolves to another
  category.
- **One ordered locale registry in Go** — `{en (default), de, fr}` — is the *single source of truth*,
  consumed by the routing middleware (ADR-0022), the switch's href builder, the hreflang/sitemap
  emitters, and the coverage check. **Adding a locale = add the tag + its YAML file, nothing else.**

### The library, and why it stays

- **go-i18n** is YAML-native (matches the "YAML snippet system" ask) and gets its **plural rules from
  `golang.org/x/text` (CLDR)** — correct for every language automatically. That CLDR correctness is
  the entire reason to take the dependency: plurals are the one genuinely language-specific hazard
  (English/German: singular iff n==1; French: singular iff n≤1; some languages have 3–6 forms). The
  lower-level `golang.org/x/text/message` was rejected as JSON/`gotext`-oriented — wrong tool for a
  YAML system. Hand-rolling plurals was rejected as error-prone as locales grow.

### Loud on missing — enforced by *our* seams, not the library

go-i18n's *default* is a silent fallback; we override it. Two distinct "missing" cases, both loud:

- **Untranslated key** (in `en.yaml`, absent from `de.yaml`): caught at **startup** by a coverage
  check asserting every locale carries every key in the canonical set. **The app refuses to start**,
  and a CI test fails. Loudest, earliest possible failure — you cannot deploy with a missing German
  string. This check is *our* code; go-i18n gives correct plurals, not coverage guarantees.
- **Unknown / typo'd key** (`$.T "nav.newz"`, in no file): the `$.T` wrapper calls go-i18n's
  error-returning `Localize` (not the silent variant) and **escalates — panic in dev, 500 + log in
  prod.** It never renders the raw ID or a blank.

### Reaching it from templates

- Templates are pre-parsed **once** (the `FuncMap` is fixed at parse time), so the translator is
  **bound per request via a `Loc` value embedded in every page-data struct**. `Loc` holds the
  request's `Lang`, a `*i18n.Localizer`, and the per-locale number printer (below). Its `T`, `Lang`,
  `Date`, `Num` are promoted methods:
  ```
  <html lang="{{$.Lang}}">
  {{$.T "nav.news"}}
  {{$.T "count.bare" "count" .ConfirmedCount}}
  ```
- **Always `$.` (root), never `.`** — inside `{{range}}` the dot rebinds; `$` always reaches the page
  where `Loc` lives. `$.T` takes variadic key/value pairs and maps them into go-i18n's `TemplateData`
  (and hands the count to its plural selector), so **named** interpolation works and translators can
  reorder variables within a sentence freely — positional `%s` would break on reorder.

### Numbers and dates are localized too

- **Numbers** via `golang.org/x/text/message.Printer` (already pulled in by go-i18n) — one printer per
  request locale on `Loc`. `12,345` / `12.345` / `12 345`. The count is the headline figure.
- **Dates** through the *catalog*, not a CLDR date library — month/day names are ordinary catalog
  entries plus a per-locale format string, wrapped in `Loc.Date(t)`. Keeps dates inside the same
  loud-on-missing system instead of dragging in date-pattern machinery for the handful of dates shown.

### The domain stays language-blind

- **Locale lives only at the web edge** (handlers + templates). The service and store layers already
  speak in typed outcomes and log-only errors (`ConfirmOutcomeExpired`, wrapped `error`), never
  user-facing prose — that stays. **No `Loc`, no locale, no English copy threads into
  domain/service/store**, keeping them pure and testable. Strings currently hardcoded in handlers
  (`"Name and email are required"`, confirm-outcome text) move into the catalog.
- **One deliberate exception: the generic `"internal server error"` (500) stays bare English.** It
  appears only when something has already failed — and the machinery needed to pick a locale may be
  the very thing that failed. Not worth localizing a message that should rarely appear.

### The language switch

- **Inline endonym links** (`Deutsch · English · Français`) in the site header, current marked
  `aria-current`. A dropdown was rejected — needs Alpine for no benefit at three options.
- **A full-page navigation, deliberately NOT boosted.** Changing language changes chrome *outside*
  the alpine-ajax swappable fragments — `<html lang>`, `<title>`, `<meta>`, the bypass banner (all in
  `<head>`/the shell). A fragment swap would flip visible words but leave `lang`/title/meta stale — a
  correctness *and* accessibility bug (a screen reader announcing German as English). Language changes
  are rare; one full reload guarantees everything re-renders. The rest of the nav stays boosted; only
  the language links opt out (plain `<a href>`, no `x-target`).
- **Each option points to the current path under that locale's prefix** — on `/de/news/my-slug` the
  switch renders `/en/news/my-slug`, `/fr/news/my-slug`. The handler knows path-minus-prefix.
- **Clicking refreshes the `lang` cookie server-side** (the explicit-choice signal for the `/`
  redirect, ADR-0022) — no separate POST, no JS.
- **Admin gets an analogous inline switch** in its topbar, but cookie-set-then-reload (admin isn't
  URL-prefixed, ADR-0022).

## Considered options

- **`golang.org/x/text/message` directly — rejected.** JSON/`gotext`-oriented, clunky plurals; not a
  YAML snippet system.
- **Hand-rolled plurals (`one`/`other` + a per-locale rule) — rejected.** Fine for en/de/fr, but
  error-prone as locales grow; the library's CLDR rules are exactly the future-proofing wanted.
- **Reverting the library to get loud errors — rejected.** Silent fallback is go-i18n's *default*, not
  a constraint; loudness is our coverage-check's and wrapper's job. Reverting would also throw away the
  CLDR plurals — trading the thing we wanted for a problem the library doesn't impose.
- **A pure `{{t $.Lang "key"}}` func instead of embedded `Loc` — rejected.** Same `$.` requirement
  but redundantly re-passes locale at every call site.
- **Boosting the language switch like the rest of the nav — rejected.** Can't swap `<html lang>` /
  `<head>` via alpine-ajax; leaves the page half-translated and mislabelled for assistive tech.

## Consequences

- **New dependency:** `github.com/nicksnyder/go-i18n/v2` (+ transitive `golang.org/x/text` and a YAML
  parser).
- **A startup coverage check** (and its CI test) becomes a build gate: unbalanced locale key sets fail
  the build.
- **Every page-data struct embeds `Loc`**, built once per request from the context locale (ADR-0022).
- **`Locale registry`, `Snippet Catalog`, `$.T` join the ubiquitous language** (CONTEXT glossary).
- **Entity translation (roadmap)** reuses this catalog machinery for *chrome*; translated *entities*
  are a separate store-level concern, not catalog keys.
