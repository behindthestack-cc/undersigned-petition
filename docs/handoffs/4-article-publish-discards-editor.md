# Handoff: publish / re-publish reloads editor with former (last-saved) state

## Reported symptom
`/admin/articles/1/edit`: after publish → re-publish reloads the page showing the "former state" —
i.e. any content typed in the editor since the last save is gone / reverted.

## Root cause (confirmed by code)
Publish is a separate form from Save, and it reloads the page from the DB without persisting the
in-progress editor content.

- The editor is a `contenteditable` div; the real value lives in a hidden `<textarea id="body">`,
  synced only on the **Save form's** submit/blur (`admin_article_edit.html:78–93`).
- The Publish form (`admin_article_edit.html:53`) POSTs to `/admin/articles/{id}/publish` with only
  `csrf_token` — no title/body.
- `adminArticlePublish` (`internal/web/updates.go:210`) reads the article from the DB, publishes,
  then `http.Redirect` back to `/edit` (updates.go:234). The GET re-renders `.Article.Body` from the
  DB (template L36/L38), so whatever was unsaved in the editor is replaced by the last-saved body.

So: type edits → click Publish/Re-publish (without Save first) → reload shows the last **saved**
body, not what was on screen. Feels like data loss.

## Fix direction (decide during grill)
- Simplest expectation-fix: require/encourage Save before Publish, or have Publish also submit the
  current body (merge Save+Publish, or JS-sync the textarea and include body in the publish POST).
- Consider whether Publish should imply a Save of current content at all, or stay a pure state
  transition on the already-saved body (then the UI should make "unsaved edits won't publish"
  obvious, e.g. disable Publish while dirty).

Related: fixing this together with the multipart/CSRF save bug
([article-save-multipart-csrf.md](article-save-multipart-csrf.md)) makes sense — same page/editor.

## Verify
- Manual: type in editor, click Re-publish, confirm expected content survives per chosen behavior.

## Files
- `internal/web/templates/admin_article_edit.html` (editor sync script, Publish form)
- `internal/web/updates.go:210` (`adminArticlePublish`)
