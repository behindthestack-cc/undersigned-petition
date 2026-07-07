package web

import (
	"errors"
	"net/http"

	"petition/internal/service"
	"petition/internal/web/i18n"
)

type purgePageData struct {
	i18n.Loc
	AdminEmail      string
	CSRFToken       string
	ConfirmPhrase   string
	Error           string
	BypassActive    bool
	ActiveAdminNav  string
}

func (h *Handler) registerPurgeRoutes() {
	h.mux.HandleFunc("GET /admin/purge", h.adminPurgePage)
	h.mux.HandleFunc("POST /admin/purge", h.adminPost(h.adminPurgeSubmit))
}

func (h *Handler) adminPurgePage(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	loc := h.adminLoc(r)
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_purge.html", purgePageData{Loc: loc, AdminEmail: adminEmail, CSRFToken: csrfToken, ConfirmPhrase: service.PurgeConfirmPhrase, ActiveAdminNav: "purge"})
}

func (h *Handler) adminPurgeSubmit(w http.ResponseWriter, r *http.Request, adminEmail string) {
	loc := h.adminLoc(r)
	phrase := r.FormValue("confirm_phrase")
	_, purgeErr := h.purge.Purge(adminEmail, phrase)
	if purgeErr != nil {
		if errors.Is(purgeErr, service.ErrWrongConfirmPhrase) {
			csrfToken := h.ensureCSRFCookie(w, r)
			w.WriteHeader(http.StatusUnprocessableEntity)
			h.renderTemplate(w, "admin_purge.html", purgePageData{
				Loc:           loc,
				AdminEmail:    adminEmail,
				CSRFToken:     csrfToken,
				ConfirmPhrase: service.PurgeConfirmPhrase,
				Error:         loc.T("admin.purge.error_wrong_phrase"),
				ActiveAdminNav: "purge",
			})
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}
