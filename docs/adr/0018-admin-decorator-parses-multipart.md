# The admin POST decorator parses multipart; the public decorator stays urlencoded-only

`adminPost` previously parsed only `application/x-www-form-urlencoded` bodies (`ParseForm`), so a
multipart admin form 403'd: the article edit **Save draft** form carries
`enctype="multipart/form-data"`, its `csrf_token` rode in an unparsed multipart part, and
`checkCSRF` compared against an empty value. We decided `adminPost` sniffs `Content-Type` and calls
`ParseMultipartForm` for `multipart/form-data`, else `ParseForm`, **before** `checkCSRF`. The public
decorator `csrfPost` deliberately stays urlencoded-only.

## The asymmetry is the decision

Making both decorators multipart-aware is the obvious "symmetric" move; we rejected it. No public
form is multipart, and letting **unauthenticated** routes buffer and parse ~10 MB multipart bodies is
an avoidable DoS-amplification surface. Everyone reaching a multipart route is an authenticated
admin, so the parsing capability lives only on the admin side. If a public upload is ever needed,
that is the moment to revisit — deliberately, with its own size/rate-limit story — not a gap to
"fix" by symmetrizing the decorators.

## Relationship to ADR-0012

This revises the third deliberate exclusion in [ADR-0012]. That ADR kept `adminArticleImage` (and
the multipart create path) *outside* the decorators specifically because they used
`ParseMultipartForm` rather than `ParseForm`. With the admin decorator now Content-Type-aware, that
reason is gone: both handlers fold back onto `adminPost` and shed their hand-rolled
`requireAdmin`/parse/`checkCSRF` preamble. The other two ADR-0012 exclusions stand unchanged —
`/sign` (honeypot must run before CSRF, per [ADR-0007]) and `adminLoginSubmit` (it *is* the auth
step). `checkCSRF` remains the single compare-only primitive.

## Consequences

- All admin article POSTs (create, save, publish, image) run through one audited decorator path.
- A non-multipart POST to the image endpoint now parses as urlencoded and then fails the
  "image file required" check (422) instead of failing at parse (400) — acceptable, arguably clearer.
- Implementation tracked in #99 (decorator + regression test) and #100 (fold create/image in).
