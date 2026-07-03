# Handoff: article "Save draft" → invalid CSRF token (multipart vs ParseForm)

## Reported symptom
`/admin/articles/1/edit`: after publish → "Save draft" → **invalid CSRF token** (HTTP 403).
Reported after a publish, but the cause is not publish-specific — see below.

## Root cause (confirmed by code)
The edit Save form is multipart, but the handler only parses urlencoded bodies.

- Template `internal/web/templates/admin_article_edit.html:19`:
  `<form method="POST" action="/admin/articles/{id}" enctype="multipart/form-data">`.
  The browser always sends this as `multipart/form-data` (the enctype is fixed on the form element,
  regardless of whether a file input is present — and on the edit page there is none).
- Handler `adminArticleSave` (`internal/web/updates.go:181`) is wrapped by `adminPost`
  (`internal/web/csrf.go:21`), which calls **`r.ParseForm()`**, not `ParseMultipartForm`.
- `ParseForm` reads the POST body only when `Content-Type` is
  `application/x-www-form-urlencoded`. For `multipart/form-data` it sets `r.Form` (non-nil) from the
  query string only and **does not read the multipart body**.
- `checkCSRF` (csrf.go:9) then calls `r.FormValue("csrf_token")`. Because `r.Form` is already
  non-nil, `FormValue` does **not** trigger `ParseMultipartForm`, so `csrf_token` (a multipart part)
  is `""` → mismatch → `403 invalid CSRF token`. Title/body would be empty too, but CSRF fails first.

### Why "after publish"?
It is not actually publish-dependent — any save of an **existing** article hits this. It's invisible
because:
- The *create* path (`adminArticleCreate`, updates.go:110) parses multipart explicitly before
  `checkCSRF`, so New Article works.
- Tests use `postForm` = `application/x-www-form-urlencoded` (see `internal/web/articles_test.go`,
  e.g. L140 `POST /admin/articles/{id}`), so `ParseForm` reads the body and CSRF passes. No test
  submits the edit Save form as multipart, so the browser-only failure is never exercised.

## Fix direction
Make the edit save path parse multipart before CSRF, consistent with create/image handlers. Either:
- give `adminArticleSave` its own content-type-aware parse (mirror `adminArticleCreate` L115–125)
  and don't route it through the plain `adminPost`; or
- drop `enctype="multipart/form-data"` from the edit Save form (it has no file input — the image
  upload is a separate form at L63), so the body is urlencoded and `adminPost` works as-is.

The second option is smallest; confirm no file input is ever added to that form.

## Verify
- Add a test that POSTs the edit save as `multipart/form-data` (with csrf_token, title, body) and
  asserts 303 + persisted edit — reproduces the bug, then passes after the fix.
- Manual: edit an existing article, Save draft, confirm "Saved." and no 403.

## Files
- `internal/web/templates/admin_article_edit.html:19` (Save form enctype)
- `internal/web/updates.go:181` (`adminArticleSave`) / `internal/web/csrf.go` (`adminPost`)
