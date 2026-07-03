package web

import (
	"net/http"
)

func (h *Handler) registerBypassRoutes() {
	h.mux.HandleFunc("POST /admin/bypass/enable", h.adminPost(h.adminBypassEnable))
	h.mux.HandleFunc("POST /admin/bypass/disable", h.adminPost(h.adminBypassDisable))
}

func (h *Handler) adminBypassEnable(w http.ResponseWriter, r *http.Request, adminEmail string) {
	_ = h.bypass.Enable(adminEmail)
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (h *Handler) adminBypassDisable(w http.ResponseWriter, r *http.Request, adminEmail string) {
	_ = h.bypass.Disable(adminEmail)
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// bypassActive is a convenience method that returns false on error (default to disabled).
func (h *Handler) bypassActive() bool {
	active, _ := h.bypass.GetBypassVerification()
	return active
}
