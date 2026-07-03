package web

import (
	"net/http"

	"petition/internal/service"
)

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
	h.mux.HandleFunc("POST /withdraw", h.csrfPost(h.withdrawSubmit))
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
