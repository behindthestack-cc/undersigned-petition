package web

import (
	"net/http"

	"petition/internal/web/i18n"
)

type contactPageData struct {
	i18n.Loc
	AdminEmail      string
	AdminPage       bool
	ActiveNav       string
	SiteURL         string
	BypassActive    bool
	CanonicalPath   string
	HrefLangLocales []i18n.Locale
	CanonicalLocale string
	XDefaultLocale  string
}

func (h *Handler) handleContact(w http.ResponseWriter, r *http.Request) {
	h.renderBoostedOrFull(w, r, "contact.html", contactPageData{
		Loc:           h.loc(r),
		ActiveNav:     "contact",
		SiteURL:       h.siteURL,
		CanonicalPath: "/contact",
	})
}
