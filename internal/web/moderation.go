package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"petition/internal/store"
)

type moderationService interface {
	Publish(sigID int64, actor string) error
	Unpublish(sigID int64, actor string) error
	Reject(sigID int64, actor string) error
	Unreject(sigID int64, actor string) error
	ListPublishedNames(page, perPage int) ([]store.PublishedName, int, error)
}

func (h *Handler) registerModerationRoutes() {
	h.mux.HandleFunc("POST /admin/signatures/{id}/publish", h.adminPublish)
	h.mux.HandleFunc("POST /admin/signatures/{id}/unpublish", h.adminUnpublish)
	h.mux.HandleFunc("POST /admin/signatures/{id}/reject", h.adminReject)
	h.mux.HandleFunc("POST /admin/signatures/{id}/unreject", h.adminUnreject)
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

	http.Redirect(w, r, fmt.Sprintf("/admin/signatures/%d", sigID), http.StatusSeeOther)
}
