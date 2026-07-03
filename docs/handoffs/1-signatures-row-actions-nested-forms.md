# Handoff: per-row moderation actions broken (nested forms)

## Reported symptoms (3, one root cause)
- **Publish**: per-row Publish button in the listing doesn't work; publishing only works by
  checking a row + using the bulk "Apply to selected" button.
- **Reject**: per-row Reject does a full navigation and redirects to the signature detail page,
  instead of staying on the list and swapping the row's status in place.
- **Unreject**: per-row Un-reject does nothing.
- Bulk actions (publish/unpublish/reject/unreject via the bulk `<select>` + Apply) all work.

## Root cause (hypothesis, high confidence)
`internal/web/templates/admin_signatures.html`: the per-row action `<form>`s live **inside** the
bulk `<form>`.

- Bulk form opens L13 `<form ... action="/admin/signatures/bulk" x-target="sig-table-area">`,
  wraps the whole `<table>`, closes L58 `</form>`.
- Each row (`sig_row_fragment`, L82–104) renders its own `<form ... x-target="sig-row-{id}">` for
  publish / reject / unreject — **nested inside** the bulk form.

Nested `<form>` is invalid HTML. The parser drops/ignores the inner form start tags, so alpine-ajax
never binds the row forms' `x-target`. The buttons then either submit the outer bulk form or fire a
native full-page POST with no `X-Alpine-Request` header. Because the handler only swaps the row on a
fragment request (`internal/web/moderation.go:181` `isFragmentRequest`) and otherwise
`http.Redirect` to `/admin/signatures/{id}` (moderation.go:192), a native reject POST lands on the
detail page — exactly the reject symptom.

> The exact per-button divergence (why publish "acts bulk" but reject "redirects") is
> browser-parser-dependent; confirm in a real browser during the fix. The structural defect
> (nested forms → no alpine binding) is the thing to fix regardless.

## Fix direction
Un-nest. The row forms and the bulk form must be **siblings**, not nested. Options:
- Move the bulk-action bar into its own form and associate the row checkboxes to it via the HTML
  `form="<bulk-form-id>"` attribute, leaving the table (and its row forms) outside the bulk form; or
- Keep the table free of any wrapping form and give each control an explicit `form=` association.

Then verify each row action issues an alpine-ajax request (`X-Alpine-Request`) and swaps only its
`sig-row-{id}` in place — no navigation to the detail page.

## Verify
- Manual: in a browser, publish / reject / unreject a single row from the list; row status badge
  updates in place, URL stays `/admin/signatures`.
- Existing AJAX tests (`internal/web/admin_ajax_test.go`) POST directly with `X-Alpine-Request` and
  already pass — they do **not** exercise the nesting, so they can't catch this. Add a test asserting
  the rendered list does not nest row forms inside the bulk form, or a browser/dom-level check.

## Files
- `internal/web/templates/admin_signatures.html` (structure)
- `internal/web/moderation.go` (handler; redirect vs fragment behavior — no change likely needed)
