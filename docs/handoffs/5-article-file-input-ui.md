# Handoff: New Article "Choose file" is unstyled text, confusing UI

## Reported symptom
On the New Article form, the featured-image picker doesn't look like a button — it reads as plain
text ("choose file"), so users don't realize it's clickable / an upload control.

## Root cause
Raw, unstyled native file inputs:
- `internal/web/templates/admin_article_edit.html:43` (new-article featured image)
- `internal/web/templates/admin_article_edit.html:67` (edit-page image upload form)

`<input type="file">` renders with the browser-default control, which in this design system (no
styling applied) reads as faint text rather than a button.

## Fix direction
Style the file input like the rest of the design system (see `docs/adr/0008` and
`docs/adr/0015` for the utility-first/apply-core approach). Typical pattern: visually hide the raw
input and drive it from a styled `<label>` button, and/or show the selected filename. Apply to both
occurrences (new + edit). Keep it consistent with existing `.btn` styling.

## Verify
- Manual: the control looks like a button; clicking opens the file dialog; selected filename is
  visible. Check both New Article and the edit-page image upload form.

## Files
- `internal/web/templates/admin_article_edit.html:43` and `:67`
- CSS: `src/app.css` → rebuild via `npm run build:css` (never hand-edit the generated
  `internal/web/static/css/app.css`).
