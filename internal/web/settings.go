package web

import (
	"net/http"

	"petition/internal/service"
	"petition/internal/web/i18n"
)

type adminSettingsData struct {
	i18n.Loc
	AdminEmail     string
	CSRFToken      string
	ActiveAdminNav string
	BypassActive   bool
	Chain          []service.ChainEntry
}

func (h *Handler) registerSettingsRoutes() {
	h.mux.HandleFunc("GET /admin/settings", h.adminSettingsPage)
	h.mux.HandleFunc("POST /admin/settings", h.adminPost(h.adminSettingsReorder))
}

func (h *Handler) adminSettingsPage(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	loc := h.adminLoc(r)
	csrfToken := h.ensureCSRFCookie(w, r)

	entries, err := h.settings.GetSettingsView()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	h.renderTemplate(w, "admin_settings.html", adminSettingsData{
		Loc:            loc,
		AdminEmail:     adminEmail,
		CSRFToken:      csrfToken,
		ActiveAdminNav: "settings",
		BypassActive:   h.bypassActive(),
		Chain:          entries,
	})
}

func (h *Handler) adminSettingsReorder(w http.ResponseWriter, r *http.Request, adminEmail string) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	locale := r.FormValue("locale")
	direction := r.FormValue("direction")

	if locale == "" || (direction != "up" && direction != "down") {
		http.Redirect(w, r, "/admin/settings", http.StatusSeeOther)
		return
	}

	if err := h.settings.MoveInChain(locale, direction, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/settings", http.StatusSeeOther)
}
