package web

import "net/http"

type contactPageData struct {
	AdminEmail   string
	AdminPage    bool
	ActiveNav    string
	SiteURL      string
	BypassActive bool
}

func (h *Handler) handleContact(w http.ResponseWriter, r *http.Request) {
	h.renderBoostedOrFull(w, r, "contact.html", contactPageData{
		ActiveNav: "contact",
		SiteURL:   h.siteURL,
	})
}
