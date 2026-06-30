package web

import (
	"net/http"
)

type bypassService interface {
	GetBypassVerification() (bool, error)
	Enable(actor string) error
	Disable(actor string) error
}

func (h *Handler) registerBypassRoutes() {
	h.mux.HandleFunc("POST /admin/bypass/enable", h.adminBypassEnable)
	h.mux.HandleFunc("POST /admin/bypass/disable", h.adminBypassDisable)
}

func (h *Handler) adminBypassEnable(w http.ResponseWriter, r *http.Request) {
	h.adminBypassAction(w, r, true)
}

func (h *Handler) adminBypassDisable(w http.ResponseWriter, r *http.Request) {
	h.adminBypassAction(w, r, false)
}

func (h *Handler) adminBypassAction(w http.ResponseWriter, r *http.Request, enable bool) {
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

	if enable {
		_ = h.bypass.Enable(adminEmail)
	} else {
		_ = h.bypass.Disable(adminEmail)
	}

	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// bypassActive is a convenience method that returns false on error (default to disabled).
func (h *Handler) bypassActive() bool {
	active, _ := h.bypass.GetBypassVerification()
	return active
}
