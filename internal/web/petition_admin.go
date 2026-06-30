package web

import (
	"net/http"
	"strconv"
)

type adminPetitionData struct {
	AdminEmail   string
	CSRFToken    string
	BypassActive bool
	CurrentBody  string
	CurrentGoal  *int64
	PetitionOpen bool
	Saved        bool
}

func (h *Handler) registerPetitionAdminRoutes() {
	h.mux.HandleFunc("GET /admin/petition", h.adminPetitionPage)
	h.mux.HandleFunc("POST /admin/petition", h.adminPetitionSubmit)
	h.mux.HandleFunc("POST /admin/petition/goal", h.adminPetitionGoal)
	h.mux.HandleFunc("POST /admin/petition/open", h.adminPetitionOpen)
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
		CurrentGoal:  view.Goal,
		PetitionOpen: view.Open,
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

	view, _ := h.svc.GetPublicView()
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_petition.html", adminPetitionData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		CurrentBody:  body,
		CurrentGoal:  view.Goal,
		PetitionOpen: view.Open,
		Saved:        true,
	})
}

func (h *Handler) adminPetitionGoal(w http.ResponseWriter, r *http.Request) {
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

	goalStr := r.FormValue("goal")
	if goalStr == "" {
		if err := h.svc.ClearGoal(adminEmail); err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	} else {
		goal, err := strconv.ParseInt(goalStr, 10, 64)
		if err != nil || goal <= 0 {
			http.Error(w, "goal must be a positive integer", http.StatusUnprocessableEntity)
			return
		}
		if err := h.svc.SetGoal(goal, adminEmail); err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	}
	http.Redirect(w, r, "/admin/petition", http.StatusSeeOther)
}

func (h *Handler) adminPetitionOpen(w http.ResponseWriter, r *http.Request) {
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
	switch action {
	case "close":
		_ = h.svc.ClosePetition(adminEmail)
	case "open":
		_ = h.svc.OpenPetition(adminEmail)
	}
	http.Redirect(w, r, "/admin/petition", http.StatusSeeOther)
}
