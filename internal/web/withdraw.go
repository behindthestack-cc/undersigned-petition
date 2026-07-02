package web

import (
	"net/http"

	"petition/internal/service"
)

type withdrawalService interface {
	Withdraw(plainToken string) (service.WithdrawOutcome, error)
}

type withdrawPageData struct {
	AdminEmail   string
	AdminPage    bool
	ActiveNav    string
	Outcome      string // "confirm", "success", "already", "invalid"
	Token        string
	CSRFToken    string
	BypassActive bool
}

func (h *Handler) registerWithdrawRoutes() {
	h.mux.HandleFunc("GET /withdraw", h.withdrawPage)
	h.mux.HandleFunc("POST /withdraw", h.withdrawSubmit)
}

func (h *Handler) withdrawPage(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	csrfToken := h.ensureCSRFCookie(w, r)
	if token == "" {
		h.renderTemplate(w, "withdraw.html", withdrawPageData{Outcome: "invalid", CSRFToken: csrfToken})
		return
	}
	h.renderTemplate(w, "withdraw.html", withdrawPageData{Outcome: "confirm", Token: token, CSRFToken: csrfToken})
}

func (h *Handler) withdrawSubmit(w http.ResponseWriter, r *http.Request) {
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

	plainToken := r.FormValue("token")
	csrfToken := h.ensureCSRFCookie(w, r)

	outcome, err := h.withdrawal.Withdraw(plainToken)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	var outcomeStr string
	switch outcome {
	case service.WithdrawOutcomeSuccess:
		outcomeStr = "success"
	case service.WithdrawOutcomeAlready:
		outcomeStr = "already"
	default:
		outcomeStr = "invalid"
	}
	h.renderTemplate(w, "withdraw.html", withdrawPageData{Outcome: outcomeStr, CSRFToken: csrfToken})
}
