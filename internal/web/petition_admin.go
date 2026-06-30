package web

import (
	"net/http"
)

type adminPetitionData struct {
	AdminEmail   string
	CSRFToken    string
	BypassActive bool
	CurrentBody  string
	Saved        bool
}

func (h *Handler) registerPetitionAdminRoutes() {
	h.mux.HandleFunc("GET /admin/petition", h.adminPetitionPage)
	h.mux.HandleFunc("POST /admin/petition", h.adminPetitionSubmit)
}

func (h *Handler) adminPetitionPage(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}

	view, err := h.svc.GetPublicView()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_petition.html", adminPetitionData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		CurrentBody:  view.Body,
	})
}

func (h *Handler) adminPetitionSubmit(w http.ResponseWriter, r *http.Request) {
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

	body := r.FormValue("body")
	if body == "" {
		http.Error(w, "body is required", http.StatusUnprocessableEntity)
		return
	}

	if err := h.svc.EditBody(body, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_petition.html", adminPetitionData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		CurrentBody:  body,
		Saved:        true,
	})
}
