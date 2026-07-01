package web

import (
	"errors"
	"net/http"

	"petition/internal/service"
)

type purgeService interface {
	Purge(actor, confirmPhrase string) (int, error)
}

type purgePageData struct {
	AdminEmail    string
	CSRFToken     string
	ConfirmPhrase string
	Error         string
	BypassActive  bool
}

func (h *Handler) registerPurgeRoutes() {
	h.mux.HandleFunc("GET /admin/purge", h.adminPurgePage)
	h.mux.HandleFunc("POST /admin/purge", h.adminPurgeSubmit)
}

func (h *Handler) adminPurgePage(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_purge.html", purgePageData{AdminEmail: adminEmail, CSRFToken: csrfToken, ConfirmPhrase: service.PurgeConfirmPhrase})
}

func (h *Handler) adminPurgeSubmit(w http.ResponseWriter, r *http.Request) {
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

	phrase := r.FormValue("confirm_phrase")
	_, purgeErr := h.purge.Purge(adminEmail, phrase)
	if purgeErr != nil {
		if errors.Is(purgeErr, service.ErrWrongConfirmPhrase) {
			csrfToken := h.ensureCSRFCookie(w, r)
			w.WriteHeader(http.StatusUnprocessableEntity)
			h.renderTemplate(w, "admin_purge.html", purgePageData{
				AdminEmail:    adminEmail,
				CSRFToken:     csrfToken,
				ConfirmPhrase: service.PurgeConfirmPhrase,
				Error:         "Confirmation phrase does not match. No data was deleted.",
			})
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}
