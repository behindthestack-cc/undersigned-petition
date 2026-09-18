package web

import (
	"net/http"

	"petition/internal/service"
	"petition/internal/web/i18n"
)

type withdrawPageData struct {
	i18n.Loc
	AdminEmail      string
	AdminPage       bool
	ActiveNav       string
	Outcome         string // "confirm", "success", "already", "invalid"
	Token           string
	CSRFToken       string
	BypassActive    bool
	SiteURL         string
	CanonicalPath   string
	HrefLangLocales []i18n.Locale
	CanonicalLocale string
	XDefaultLocale  string
}

func (h *Handler) registerWithdrawRoutes() {
	h.mux.HandleFunc("GET /withdraw", h.withdrawPage)
	h.mux.HandleFunc("POST /withdraw", csrfPost(h.withdrawSubmit))
}

func (h *Handler) withdrawPage(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	csrfToken := h.ensureCSRFCookie(w, r)
	loc := h.loc(r)
	if token == "" {
		h.renderTemplate(w, "withdraw.html", withdrawPageData{Loc: loc, Outcome: "invalid", CSRFToken: csrfToken, SiteURL: h.siteURL, CanonicalPath: canonicalPathWithdraw})
		return
	}
	h.renderTemplate(w, "withdraw.html", withdrawPageData{Loc: loc, Outcome: "confirm", Token: token, CSRFToken: csrfToken, SiteURL: h.siteURL, CanonicalPath: canonicalPathWithdraw})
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
	h.renderTemplate(w, "withdraw.html", withdrawPageData{Loc: h.loc(r), Outcome: outcomeStr, CSRFToken: csrfToken, SiteURL: h.siteURL, CanonicalPath: canonicalPathWithdraw})
}
