package web

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"petition/internal/web/i18n"
)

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
	defaultLocale := i18n.DefaultLocale().Code
	chain := h.normalisedChain()
	articles, _, err := h.articles.ListPublic(1, 10000, defaultLocale, i18n.RegistryCodes())
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	var urls []sitemapLoc

	// Static pages — unchanged, all locales
	sitePresence := i18n.SitePresence(chain)
	for _, rt := range sitemapPageRoutes {
		urls = append(urls, sitemapURLsForRoute(h.siteURL, rt.Path, rt.ChangeFreq, rt.Priority, sitePresence)...)
	}

	// Article pages — narrowed by available locales, one bulk query
	articleIDs := make([]int64, 0, len(articles))
	for _, a := range articles {
		if a.Slug != "" {
			articleIDs = append(articleIDs, a.ID)
		}
	}
	availMap, err := h.articles.BulkAvailableLocales(articleIDs)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	for _, a := range articles {
		if a.Slug == "" {
			continue
		}
		presence := i18n.NewPresence(availMap[a.ID], chain)
		path := "/news/" + a.Slug
		urls = append(urls, sitemapURLsForRoute(h.siteURL, path, "monthly", "0.6", presence)...)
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

// sitemapURLsForRoute builds a route's sitemap entries from a Locale
// Presence: one <url> per present Locale, each carrying the presence's
// alternates and its x-default. An empty presence emits nothing.
func sitemapURLsForRoute(siteURL, path, changeFreq, priority string, presence i18n.Presence) []sitemapLoc {
	present := presence.PresentLocales()
	if len(present) == 0 {
		return nil
	}

	links := buildAlternateLinks(siteURL, path, presence)
	urls := make([]sitemapLoc, 0, len(present))
	for _, loc := range present {
		urls = append(urls, sitemapLoc{
			Loc:        siteURL + "/" + loc.Code + path,
			ChangeFreq: changeFreq,
			Priority:   priority,
			Links:      links,
		})
	}
	return urls
}

func buildAlternateLinks(siteURL, path string, presence i18n.Presence) []sitemapLink {
	var links []sitemapLink
	for _, loc := range presence.PresentLocales() {
		links = append(links, sitemapLink{
			Rel:      "alternate",
			HrefLang: loc.Code,
			Href:     siteURL + "/" + loc.Code + path,
		})
	}

	links = append(links, sitemapLink{
		Rel:      "alternate",
		HrefLang: "x-default",
		Href:     siteURL + "/" + presence.XDefault() + path,
	})
	return links
}

type privacyPageData struct {
	i18n.Loc
	AdminEmail      string
	AdminPage       bool
	ActiveNav       string
	BypassActive    bool
	SiteURL         string
	CanonicalPath   string
	HrefLangLocales []i18n.Locale
	CanonicalLocale string
	XDefaultLocale  string
}

func (h *Handler) handlePrivacy(w http.ResponseWriter, r *http.Request) {
	h.renderTemplate(w, "privacy.html", privacyPageData{Loc: h.loc(r), SiteURL: h.siteURL, CanonicalPath: "/privacy"})
}
