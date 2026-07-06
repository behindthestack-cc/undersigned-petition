# Bug triage — ordering & dependency map

Ordered by (structural root cause → priority). Each row links a handoff doc.

| # | Bug (reported) | Handoff | Priority | Notes |
|---|---|---|---|---|
| ~~1~~ | ~~Row publish/reject/unreject broken in listing~~ | ~~signatures-row-actions-nested-forms.md~~ | **DONE** | Fixed #92 (un-nest row forms). |
| 2 | Unrejected+published sig missing from public page (status is `pending`) | [2-unreject-status-inference-pending.md](2-unreject-status-inference-pending.md) | **P0** | Data correctness. Same admin/signatures surface. |
| 3 | Edit article → publish → save draft → invalid CSRF token | [3-article-save-multipart-csrf.md](3-article-save-multipart-csrf.md) | **P0** | Breaks all edits of existing articles, not just post-publish. Tests miss it. |
| 4 | Publish/re-publish reloads editor with former (last-saved) state | [4-article-publish-discards-editor.md](4-article-publish-discards-editor.md) | **P1** | Data-loss-feel; depends on editor/save model. Consider fixing with #3. |
| 5 | "Choose file" is unstyled text, confusing UI | [5-article-file-input-ui.md](5-article-file-input-ui.md) | **P2** | Cosmetic. Independent. |

## Dependencies
- #3 and #4 both live in the article edit page/editor; fix together.
- #2 and #5 are independent.

Also open (pre-existing): [6-article-update-filename-drift.md](6-article-update-filename-drift.md).