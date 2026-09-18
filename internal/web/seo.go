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
	articles, _, err := h.articles.ListPublic(1, 10000, defaultLocale, i18n.RegistryCodes())
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	var urls []sitemapLoc

	// Static pages — unchanged, all locales
	for _, rt := range sitemapPageRoutes {
		links := buildAlternateLinks(h.siteURL, rt.Path, nil)
		for _, loc := range i18n.Registry {
			urls = append(urls, sitemapLoc{
				Loc:        h.siteURL + "/" + loc.Code + rt.Path,
				ChangeFreq: rt.ChangeFreq,
				Priority:   rt.Priority,
				Links:      links,
			})
		}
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
		availCodes := availMap[a.ID]
		if len(availCodes) == 0 {
			continue
		}
		path := "/news/" + a.Slug
		links := buildAlternateLinks(h.siteURL, path, availCodes)
		for _, code := range availCodes {
			loc, ok := i18n.Lookup(code)
			if !ok {
				continue
			}
			urls = append(urls, sitemapLoc{
				Loc:        h.siteURL + "/" + loc.Code + path,
				ChangeFreq: "monthly",
				Priority:   "0.6",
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

func buildAlternateLinks(siteURL, path string, availCodes []string) []sitemapLink {
	var codes []string
	if len(availCodes) > 0 {
		codes = availCodes
	} else {
		for _, l := range i18n.Registry {
			codes = append(codes, l.Code)
		}
	}

	var links []sitemapLink
	for _, code := range codes {
		links = append(links, sitemapLink{
			Rel:      "alternate",
			HrefLang: code,
			Href:     siteURL + "/" + code + path,
		})
	}

	xDefaultCode := i18n.DefaultLocale().Code
	if len(availCodes) > 0 && !localeInList(xDefaultCode, availCodes) {
		xDefaultCode = availCodes[0]
	}
	links = append(links, sitemapLink{
		Rel:      "alternate",
		HrefLang: "x-default",
		Href:     siteURL + "/" + xDefaultCode + path,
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
