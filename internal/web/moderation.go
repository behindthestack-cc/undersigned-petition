package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"petition/internal/store"
)

// sigRowFromDetail converts a FullSignatureDetail to a sigRowData for row-fragment rendering.
func sigRowFromDetail(d *store.FullSignatureDetail, csrfToken string) sigRowData {
	return sigRowData{
		SignatureRow: store.SignatureRow{
			ID:                 d.ID,
			Name:               d.Name,
			Email:              d.Email,
			Country:            d.Country,
			Profession:         d.Profession,
			Comment:            d.Comment,
			PublishConsent:     d.PublishConsent,
			Published:          d.Published,
			Status:             d.Status,
			VerificationMethod: d.VerificationMethod,
			CreatedAt:          d.CreatedAt,
		},
		CSRFToken: csrfToken,
	}
}

type moderationService interface {
	Publish(sigID int64, actor string) error
	Unpublish(sigID int64, actor string) error
	Reject(sigID int64, actor string) error
	Unreject(sigID int64, actor string) error
	ListPublishedNames(page, perPage int) ([]store.PublishedName, int, error)
	BulkPublish(ids []int64, actor string) (int, int, error)
	BulkUnpublish(ids []int64, actor string) (int, int, error)
	BulkReject(ids []int64, actor string) (int, int, error)
	BulkUnreject(ids []int64, actor string) (int, int, error)
}

func (h *Handler) registerModerationRoutes() {
	h.mux.HandleFunc("POST /admin/signatures/{id}/publish", h.adminPublish)
	h.mux.HandleFunc("POST /admin/signatures/{id}/unpublish", h.adminUnpublish)
	h.mux.HandleFunc("POST /admin/signatures/{id}/reject", h.adminReject)
	h.mux.HandleFunc("POST /admin/signatures/{id}/unreject", h.adminUnreject)
	h.mux.HandleFunc("POST /admin/signatures/bulk", h.adminBulkAction)
}

func (h *Handler) adminPublish(w http.ResponseWriter, r *http.Request) {
	h.adminModerationAction(w, r, func(sigID int64, actor string) error {
		return h.moderation.Publish(sigID, actor)
	})
}

func (h *Handler) adminUnpublish(w http.ResponseWriter, r *http.Request) {
	h.adminModerationAction(w, r, func(sigID int64, actor string) error {
		return h.moderation.Unpublish(sigID, actor)
	})
}

func (h *Handler) adminReject(w http.ResponseWriter, r *http.Request) {
	h.adminModerationAction(w, r, func(sigID int64, actor string) error {
		return h.moderation.Reject(sigID, actor)
	})
}

func (h *Handler) adminUnreject(w http.ResponseWriter, r *http.Request) {
	h.adminModerationAction(w, r, func(sigID int64, actor string) error {
		return h.moderation.Unreject(sigID, actor)
	})
}

func (h *Handler) adminBulkAction(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	formToken := r.FormValue("csrf_token")
	cookie, err := r.Cookie("csrf_token")
	if err != nil || cookie.Value == "" || cookie.Value != formToken {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return
	}

	f := bulkActionFilter(r)

	action := r.FormValue("action")
	rawIDs := r.Form["sig_ids"]
	if len(rawIDs) == 0 {
		http.Redirect(w, r, "/admin/signatures"+filterRedirectQuery(f), http.StatusSeeOther)
		return
	}

	ids := make([]int64, 0, len(rawIDs))
	for _, s := range rawIDs {
		id, err := strconv.ParseInt(s, 10, 64)
		if err == nil && id > 0 {
			ids = append(ids, id)
		}
	}

	var bulkErr error
	switch action {
	case "publish":
		_, _, bulkErr = h.moderation.BulkPublish(ids, adminEmail)
	case "unpublish":
		_, _, bulkErr = h.moderation.BulkUnpublish(ids, adminEmail)
	case "reject":
		_, _, bulkErr = h.moderation.BulkReject(ids, adminEmail)
	case "unreject":
		_, _, bulkErr = h.moderation.BulkUnreject(ids, adminEmail)
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}
	if bulkErr != nil {
		http.Error(w, fmt.Sprintf("bulk action failed: %v", bulkErr), http.StatusInternalServerError)
		return
	}

	if isFragmentRequest(r) {
		csrfToken := h.ensureCSRFCookie(w, r)
		data, err := h.assembleSignaturesPage(f, csrfToken)
		if err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		data.AdminEmail = adminEmail
		data.BypassActive = h.bypassActive()
		h.renderFragment(w, "admin_signatures.html", "sig_table_fragment", data)
		return
	}

	http.Redirect(w, r, "/admin/signatures"+filterRedirectQuery(f), http.StatusSeeOther)
}

// bulkActionFilter reads the signature filter/page fields carried on a bulk-action
// POST body (sourced from the hidden inputs in sig_table_fragment's bulk form).
func bulkActionFilter(r *http.Request) store.SignatureFilter {
	f := store.SignatureFilter{
		Status:             r.FormValue("status"),
		VerificationMethod: r.FormValue("verification_method"),
		Search:             r.FormValue("q"),
		PublishQueue:       r.FormValue("publish_queue") == "1",
		PerPage:            20,
	}
	if p, err := strconv.Atoi(r.FormValue("page")); err == nil && p > 0 {
		f.Page = p
	}
	return f
}

// filterRedirectQuery renders f as a "?..." query string for redirecting back to
// /admin/signatures, or "" if the filter is empty. Keeps the JS-off redirect path
// in sync with the fragment path's filter/page.
func filterRedirectQuery(f store.SignatureFilter) string {
	q := url.Values{}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	if f.VerificationMethod != "" {
		q.Set("verification_method", f.VerificationMethod)
	}
	if f.Search != "" {
		q.Set("q", f.Search)
	}
	if f.PublishQueue {
		q.Set("publish_queue", "1")
	}
	if f.Page > 0 {
		q.Set("page", strconv.Itoa(f.Page))
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// adminModerationAction is the shared body for all single-signature moderation POSTs.
func (h *Handler) adminModerationAction(w http.ResponseWriter, r *http.Request, action func(int64, string) error) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	formToken := r.FormValue("csrf_token")
	cookie, err := r.Cookie("csrf_token")
	if err != nil || cookie.Value == "" || cookie.Value != formToken {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return
	}

	idStr := r.PathValue("id")
	sigID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || sigID <= 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	if err := action(sigID, adminEmail); err != nil {
		if errors.Is(err, store.ErrNoConsent) {
			http.Error(w, "signature lacks publish consent", http.StatusUnprocessableEntity)
			return
		}
		if errors.Is(err, store.ErrSigNotFound) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		http.Error(w, fmt.Sprintf("internal server error: %v", err), http.StatusInternalServerError)
		return
	}

	if isFragmentRequest(r) {
		csrfToken := h.ensureCSRFCookie(w, r)
		detail, err := h.review.GetSignatureDetail(sigID)
		if err != nil || detail == nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		h.renderFragment(w, "admin_signatures.html", "sig_row_fragment", sigRowFromDetail(detail, csrfToken))
		return
	}

	http.Redirect(w, r, fmt.Sprintf("/admin/signatures/%d", sigID), http.StatusSeeOther)
}
