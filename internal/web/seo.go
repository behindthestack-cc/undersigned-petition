package web

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"regexp"

	"petition/internal/web/i18n"
)

var htmlTagRE = regexp.MustCompile(`<[^>]+>`)

// stripHTMLTags removes HTML tags from s (used for meta description generation).
func stripHTMLTags(s string) string {
	return htmlTagRE.ReplaceAllString(s, "")
}

func (h *Handler) handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nSitemap: %s/sitemap.xml\n", h.siteURL)
}

type sitemapLoc struct {
	Loc        string `xml:"loc"`
	ChangeFreq string `xml:"changefreq,omitempty"`
	Priority   string `xml:"priority,omitempty"`
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	XMLNS   string       `xml:"xmlns,attr"`
	URLs    []sitemapLoc `xml:"url"`
}

func (h *Handler) handleSitemap(w http.ResponseWriter, r *http.Request) {
	articles, _, err := h.articles.ListPublic(1, 10000)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	// URLs are prefixed with the default locale for now — the full per-locale
	// sitemap (one <url> per locale with hreflang annotations) lands in
	// ADR-0022's SEO follow-up once German and French exist to list.
	prefix := "/" + i18n.DefaultLocale().Code
	locs := []sitemapLoc{
		{Loc: h.siteURL + prefix + "/", ChangeFreq: "daily", Priority: "1.0"},
		{Loc: h.siteURL + prefix + "/news", ChangeFreq: "weekly", Priority: "0.8"},
	}
	for _, a := range articles {
		if a.Slug != "" {
			locs = append(locs, sitemapLoc{
				Loc:        h.siteURL + prefix + "/news/" + a.Slug,
				ChangeFreq: "monthly",
				Priority:   "0.6",
			})
		}
	}

	urlset := sitemapURLSet{
		XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  locs,
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write([]byte(xml.Header)) //nolint:errcheck
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	enc.Encode(urlset) //nolint:errcheck
}

type privacyPageData struct {
	i18n.Loc
	AdminEmail    string
	AdminPage     bool
	ActiveNav     string
	BypassActive  bool
	SiteURL       string
	CanonicalPath string
}

func (h *Handler) handlePrivacy(w http.ResponseWriter, r *http.Request) {
	h.renderTemplate(w, "privacy.html", privacyPageData{Loc: h.loc(r), SiteURL: h.siteURL, CanonicalPath: "/privacy"})
}
