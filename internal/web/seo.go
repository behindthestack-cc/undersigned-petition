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

type sitemapLink struct {
	Rel      string `xml:"rel,attr"`
	HrefLang string `xml:"hreflang,attr"`
	Href     string `xml:"href,attr"`
}

type sitemapLoc struct {
	Loc        string        `xml:"loc"`
	ChangeFreq string        `xml:"changefreq,omitempty"`
	Priority   string        `xml:"priority,omitempty"`
	Links      []sitemapLink `xml:"http://www.w3.org/1999/xhtml link"`
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	XMLNS   string       `xml:"xmlns,attr"`
	XHTMLNS string       `xml:"xmlns:xhtml,attr"`
	URLs    []sitemapLoc `xml:"url"`
}

type pageRoute struct {
	Path       string
	ChangeFreq string
	Priority   string
}

var sitemapPageRoutes = []pageRoute{
	{"/", "daily", "1.0"},
	{"/news", "weekly", "0.8"},
	{"/privacy", "monthly", "0.4"},
	{"/contact", "monthly", "0.4"},
}

func (h *Handler) handleSitemap(w http.ResponseWriter, r *http.Request) {
	articles, _, err := h.articles.ListPublic(1, 10000)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	routes := make([]pageRoute, len(sitemapPageRoutes), len(sitemapPageRoutes)+len(articles))
	copy(routes, sitemapPageRoutes)
	for _, a := range articles {
		if a.Slug != "" {
			routes = append(routes, pageRoute{"/news/" + a.Slug, "monthly", "0.6"})
		}
	}

	var urls []sitemapLoc
	for _, rt := range routes {
		links := buildAlternateLinks(h.siteURL, rt.Path)
		for _, loc := range i18n.Registry {
			urls = append(urls, sitemapLoc{
				Loc:        h.siteURL + "/" + loc.Code + rt.Path,
				ChangeFreq: rt.ChangeFreq,
				Priority:   rt.Priority,
				Links:      links,
			})
		}
	}

	urlset := sitemapURLSet{
		XMLNS:   "http://www.sitemaps.org/schemas/sitemap/0.9",
		XHTMLNS: "http://www.w3.org/1999/xhtml",
		URLs:    urls,
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write([]byte(xml.Header)) //nolint:errcheck
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	enc.Encode(urlset) //nolint:errcheck
}

func buildAlternateLinks(siteURL, path string) []sitemapLink {
	var links []sitemapLink
	for _, alt := range i18n.Registry {
		links = append(links, sitemapLink{
			Rel:      "alternate",
			HrefLang: alt.Code,
			Href:     siteURL + "/" + alt.Code + path,
		})
	}
	links = append(links, sitemapLink{
		Rel:      "alternate",
		HrefLang: "x-default",
		Href:     siteURL + "/" + i18n.DefaultLocale().Code + path,
	})
	return links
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
