# Bug triage — ordering & dependency map

Ordered by (structural root cause → priority). Each row links a handoff doc.

| # | Bug (reported) | Handoff | Priority | Notes |
|---|---|---|---|---|
| 1 | Row publish/reject/unreject broken in listing (bugs "publish only via bulk", "reject redirects to detail", "unreject not working") | [signatures-row-actions-nested-forms.md](signatures-row-actions-nested-forms.md) | **P0** | One structural defect (nested forms) = 3 reported symptoms. Fix once. |
| 2 | Unrejected+published sig missing from public page (status is `pending`) | [unreject-status-inference-pending.md](unreject-status-inference-pending.md) | **P0** | Data correctness. Independent of #1 but same admin/signatures surface. |
| 3 | Edit article → publish → save draft → invalid CSRF token | [article-save-multipart-csrf.md](article-save-multipart-csrf.md) | **P0** | Breaks all edits of existing articles, not just post-publish. Tests miss it. |
| 4 | Publish/re-publish reloads editor with former (last-saved) state | [article-publish-discards-editor.md](article-publish-discards-editor.md) | **P1** | Data-loss-feel; depends on editor/save model. Consider fixing with #3. |
| 5 | "Choose file" is unstyled text, confusing UI | [article-file-input-ui.md](article-file-input-ui.md) | **P2** | Cosmetic. Independent. |

## Dependencies
- #1 is self-contained (one template restructure).
- #3 and #4 both live in the article edit page/editor; fix together.
- #2 and #5 are independent.

Also open (pre-existing): [article-update-filename-drift.md](article-update-filename-drift.md).
co