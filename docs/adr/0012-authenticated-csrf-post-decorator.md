# An authenticated, CSRF-checked POST is enforced by a registration-time decorator

Every admin/CSRF POST is registered behind one of two decorators in package `web` instead of
opening with a hand-copied preamble. `csrfPost(next)` runs `ParseForm` + CSRF compare;
`adminPost(next)` adds `requireAdmin` first and hands the handler the actor email
(`func(w, r, adminEmail string)`). Both call one compare-only primitive, `checkCSRF(w, r) bool`.
This replaces the 4-step `ParseForm → read form token → read cookie token → compare/403` dance
(plus `requireAdmin`) copy-pasted across ~9 POST handlers. The invariant — *a POST handler cannot
run without its ParseForm+CSRF (+auth) check* — is now carried by the wiring, because a handler is
only reachable through the decorator it was registered behind.

The decorator owns exactly three failure exits and nothing else:

- no/invalid session → `303` to `/admin/login` (`adminPost` only)
- `ParseForm` error → `400`
- CSRF mismatch → `403`

Business validation stays in the handler (wrong purge phrase → 422 + rendered page, bad login
credentials → login page + error, missing name/email on `/sign`, `ErrNoConsent` on publish). The
line is: **the seam decides whether the request may run; the handler decides whether its content is
valid.**

## Considered Options

- **Registration-time decorator (chosen).** The check lives in the wiring
  (`h.mux.HandleFunc("POST /admin/…", h.adminPost(h.handler))`), so a handler is structurally
  unreachable without it. This is the only shape that delivers the security property the work is
  about: a forgotten check is a missing decorator at a route, not a silent hole buried in a handler
  body.
- **Guard helper at top of handler (rejected).** `adminEmail, ok := h.beginAdminPost(w, r)` would
  dedup the preamble but not enforce it — a handler that forgets to call it is exactly the
  copy-paste-omission failure mode being eliminated. Dedup, not a seam.
- **Compare-only primitive vs. parse-and-compare primitive.** `checkCSRF` deliberately assumes the
  form is already parsed and only compares form token against cookie token. A combined
  parse+compare primitive cannot serve `/sign`, which must `ParseForm` *before* the honeypot check
  and run CSRF *after* it (see below). The decorators call `ParseForm` then `checkCSRF`; the
  excluded handlers call their own `ParseForm`/`ParseMultipartForm` then `checkCSRF`. One compare
  implementation, reused by every POST path.
- **Fold `{id}` / path-param parsing into a decorator variant (rejected).** Would spawn
  "admin-with-id" / "admin-without-id" / "public-with-id" variants — surface the seam does not need
  ([ADR-0011]). Path-param parsing stays a one-line handler-local helper; the decorator owns only
  the security preamble.

## The three deliberate exclusions

These POSTs are **not** registered behind the decorators and must not be moved behind them. Each
would break something if folded in:

- **`/sign` (`handleSign`).** Ordering is load-bearing for the **Uniform Sign Response**
  (CONTEXT.md, [ADR-0007]): `ParseForm → open-check → honeypot(→ uniform 200) → CSRF(→ 403) →
  validate → rate-limit(→ uniform 200) → sign`. The honeypot runs *before* CSRF so a naive bot
  receives the friendly uniform 200 rather than a 403 that signals detection. A CSRF-first
  decorator would invert this and leak that signal.
- **`adminLoginSubmit`.** It *is* the authentication step, so it cannot require an existing session
  (`requireAdmin`), and it renders its own rate-limit / bad-credential HTML error pages.
- **`adminArticleImage`.** Uses `ParseMultipartForm(10 MB)` for the image upload, not `ParseForm`.
  *(Revised by [ADR-0018]: the admin decorator is now Content-Type-aware, so `adminArticleImage`
  and the multipart create path fold back onto `adminPost`. This exclusion no longer holds; the
  other two below do.)*

All three still call the shared `checkCSRF` primitive, so CSRF logic lives in one place even for the
handlers that sit outside the decorator.

## Consequences

- Handler signatures for admin POSTs become `func(w, r, adminEmail string)`; the
  `adminEmail, ok := h.requireAdmin(...)` opening and the inline CSRF block are deleted from each.
- `adminModerationAction` sheds its preamble (auth/parse/CSRF) and keeps its real work — `{id}`
  parse, action callback, `ErrNoConsent`/`ErrSigNotFound` mapping, fragment/redirect render.
- CSRF/auth is tested once, in a table-driven seam test enumerating every POST route and its class
  (admin: no-session → 303, bad CSRF → 403; public-CSRF: bad CSRF → 403). The table doubles as a
  registration checklist — Go's `ServeMux` cannot be enumerated reflectively, so a new admin POST
  added without `adminPost` shows up as a missing/failing row. Existing per-handler happy-path and
  business-error tests are retained as the behavioral net; redundant per-handler CSRF-negatives are
  trimmed.
- Pure security/refactor otherwise; no public behavior change. The excluded handlers' bespoke
  ordering (especially `/sign`) is unchanged.
