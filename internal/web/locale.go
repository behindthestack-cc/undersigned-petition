package web

import (
	"net/http"
	"strings"

	"petition/internal/web/i18n"
)

const langCookieName = "lang"

// isUnprefixedPath reports whether path is locale-agnostic infrastructure
// that never carries a /{lang} prefix: static assets, uploads, robots.txt,
// sitemap.xml, and all of /admin/... (ADR-0022).
func isUnprefixedPath(path string) bool {
	if path == "/robots.txt" || path == "/sitemap.xml" || path == "/admin" {
		return true
	}
	return strings.HasPrefix(path, "/static/") ||
		strings.HasPrefix(path, "/uploads/") ||
		strings.HasPrefix(path, "/admin/")
}

// splitLocalePrefix splits path into its leading segment (the candidate
// locale code) and the remainder, which always starts with "/".
func splitLocalePrefix(path string) (code, rest string) {
	trimmed := strings.TrimPrefix(path, "/")
	code, rest, found := strings.Cut(trimmed, "/")
	if !found {
		return code, "/"
	}
	return code, "/" + rest
}

// resolveLocaleFromCookie returns the locale code from the lang cookie if it
// is a valid registered locale, or empty string otherwise.
func resolveLocaleFromCookie(r *http.Request) string {
	c, err := r.Cookie(langCookieName)
	if err != nil {
		return ""
	}
	if _, ok := i18n.Lookup(c.Value); ok {
		return c.Value
	}
	return ""
}

// setLangCookie sets the lang cookie on the response for an explicit locale
// choice, but only when the cookie is absent or has a different value.
func setLangCookie(w http.ResponseWriter, code string, r *http.Request) {
	if c, err := r.Cookie(langCookieName); err == nil && c.Value == code {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     langCookieName,
		Value:    code,
		Path:     "/",
		MaxAge:   31536000, // 1 year
		SameSite: http.SameSiteLaxMode,
		HttpOnly: true,
	})
}

// withLocale wraps next with the locale-resolution middleware (ADR-0022):
// it matches the leading path segment against the locale registry, strips
// it, stashes the resolved Locale in the request context, and dispatches.
// Handlers read the locale from context — never from the URL. Infrastructure
// routes bypass resolution entirely; "/" 302s to the resolved locale; any
// other bad or missing prefix is a 404, not a redirect.
//
// Locale resolution for "/" follows: cookie → Accept-Language → default.
func withLocale(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if isUnprefixedPath(path) {
			next.ServeHTTP(w, r)
			return
		}
		if path == "/" {
			code := resolveLocaleFromCookie(r)
			if code == "" {
				code = i18n.ResolveAcceptLanguage(r.Header.Get("Accept-Language"))
			}
			target := "/" + code + "/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		code, rest := splitLocalePrefix(path)
		// /healthz must never carry a locale prefix (issue #159).
		if rest == "/healthz" {
			http.NotFound(w, r)
			return
		}
		loc, ok := i18n.Lookup(code)
		if !ok {
			http.NotFound(w, r)
			return
		}
		setLangCookie(w, code, r)
		ctx := i18n.WithLocale(r.Context(), loc)
		ctx = i18n.WithCleanPath(ctx, rest)
		r2 := r.WithContext(ctx)
		u := *r2.URL
		u.Path = rest
		r2.URL = &u
		next.ServeHTTP(w, r2)
	})
}
