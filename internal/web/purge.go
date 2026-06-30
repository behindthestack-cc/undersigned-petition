package web

import (
	"bytes"
	"errors"
	"net/http"

	"petition/internal/service"
)

type purgeService interface {
	Purge(actor, confirmPhrase string) (int, error)
}

type purgePageData struct {
	CSRFToken     string
	ConfirmPhrase string
	Error         string
}

func (h *Handler) registerPurgeRoutes() {
	h.mux.HandleFunc("GET /admin/purge", h.adminPurgePage)
	h.mux.HandleFunc("POST /admin/purge", h.adminPurgeSubmit)
}

func (h *Handler) adminPurgePage(w http.ResponseWriter, r *http.Request) {
	_, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderPurgePage(w, purgePageData{CSRFToken: csrfToken, ConfirmPhrase: service.PurgeConfirmPhrase})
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
			h.renderPurgePage(w, purgePageData{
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

func (h *Handler) renderPurgePage(w http.ResponseWriter, data purgePageData) {
	var buf bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&buf, "admin_purge.html", data); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes()) //nolint:errcheck
}
