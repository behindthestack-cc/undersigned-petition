package web

import (
	"errors"
	"fmt"
	"net/http"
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

	action := r.FormValue("action")
	rawIDs := r.Form["sig_ids"]
	if len(rawIDs) == 0 {
		http.Redirect(w, r, "/admin/signatures", http.StatusSeeOther)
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
		f2 := store.SignatureFilter{PerPage: 20}
		rows2, total2, err := h.review.ListSignatures(f2)
		if err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		stats2, err := h.review.GetSignatureStats()
		if err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		sigRows := make([]sigRowData, len(rows2))
		for i, row := range rows2 {
			sigRows[i] = sigRowData{SignatureRow: row, CSRFToken: csrfToken}
		}
		totalPages := (total2 + 20 - 1) / 20
		if totalPages < 1 {
			totalPages = 1
		}
		nextPage := 2
		if nextPage > totalPages {
			nextPage = 0
		}
		h.renderFragment(w, "admin_signatures.html", "sig_table_fragment", signaturesPageData{
			AdminEmail:   adminEmail,
			CSRFToken:    csrfToken,
			BypassActive: h.bypassActive(),
			Stats:        stats2,
			Rows:         sigRows,
			Total:        total2,
			Page:         1,
			PrevPage:     0,
			NextPage:     nextPage,
			PerPage:      20,
			TotalPages:   totalPages,
		})
		return
	}

	http.Redirect(w, r, "/admin/signatures", http.StatusSeeOther)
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
