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
	data := contactPageData{
		ActiveNav: "contact",
		SiteURL:   h.siteURL,
	}
	targets := parseTargets(r)
	if hasTarget(targets, "main-content") {
		h.renderBoostedFragment(w, "contact.html", []string{"site_nav", "content"}, data)
		return
	}
	h.renderTemplate(w, "contact.html", data)
}
