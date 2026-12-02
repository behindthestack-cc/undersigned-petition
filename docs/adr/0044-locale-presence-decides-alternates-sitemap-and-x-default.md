# Locale Presence decides alternates, sitemap and x-default; canonical stays resolution's

ADR-0037 decided that search engines see only the Locales an entity really has. The code applied
that rule in three places, and they drifted apart:

- **The Article page** computed x-default by walking the **Fallback Chain**.
- **The sitemap** fell back to the first code the store returned. Rows come back in primary-key
  order, which is alphabetical. So for a German-sourced Article published in de and fr, with chain
  `fr,de,en`, the page said fr and the sitemap said de.
- **The layout** hard-coded `"en"` as the x-default of every site page. ADR-0037's closing note
  says this was fixed, but the hard-coded value survived.

There was a second drift as well. The page dropped codes that are not in the registry; the sitemap
advertised them as alternates.

We decided that one value, **Locale Presence**, is the only input to all three. For a document page
it is the Locales with a Published Copy; for a site page it is every registered Locale. It lives in
`internal/web/i18n` beside the registry and the chain normalisation. It exposes:

- the present Locales: registry-filtered, in the order it was given;
- x-default.

The Article page, the sitemap's Article entries and the sitemap's static routes all build their
links from it.

## Decisions bundled here

- **x-default is the Default Locale resolved over the presence.** If the Default Locale is present,
  x-default is the Default Locale. Otherwise it is the first chain Locale that is present. This is
  ADR-0037's rule, restated as the question the `/` redirect answers. The sitemap now reads the
  chain, once per request.
- **Canonical is not computed here.** It stays the resolved Locale that the store's walk returns.
  That is the same walk that chose the document being rendered, so the canonical cannot name a
  Locale other than the one on the page.
  - Rejected: a function of (requested, resolved, available, chain) that also returns canonical.
    It would encode the resolution walk a second time, beside the store's.
- **Alternate order follows the order it is given.** For a document page that is the store's
  primary-key order (`de, en, fr`). For a site page it is registry order (`en, de, fr`). Search
  engines ignore the order. It is kept so that every page stays byte-identical. Sorting it is a
  separate, deliberate golden flip, not a cleanup.
- **The sitemap no longer advertises unregistered codes.** This makes the sitemap conform to
  ADR-0037 rather than change it. Only a Locale removed from the registry while its rows remain can
  reach this case.
- **Site pages keep the layout's defaults.** Their x-default now comes from the registry's Default
  Locale instead of a literal `"en"`, which produces identical bytes. No site handler computes a
  presence.
- **`og:locale:alternate` stays outside the presence**, as ADR-0037 decided.

## Considered options

- **Patch only the sitemap and the literal — rejected.** That is about five lines, but the rule
  would stay in two code paths that had already drifted twice. The deletion test passes only
  narrowly: the value is small, but it is the one place the rule can live.
