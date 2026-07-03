package domain

import (
	"regexp"
	"strings"
)

var (
	sanitizeScriptRe = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	sanitizeStyleRe  = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	sanitizeEventRe  = regexp.MustCompile(`(?i)\s+on[a-zA-Z]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]*)`)
	sanitizeDangerRe = regexp.MustCompile(`(?is)<(iframe|object|embed|applet|meta|link|base)[^>]*>`)
	htmlTagRe        = regexp.MustCompile(`<[^>]+>`)
	nbspEntityRe     = regexp.MustCompile(`&(?:#0*160|#x0*A0|nbsp);`)
)

// SanitizeHTML removes script tags, event handlers, javascript: protocols,
// and dangerous elements from HTML content to prevent XSS.
func SanitizeHTML(raw string) string {
	s := sanitizeScriptRe.ReplaceAllString(raw, "")
	s = sanitizeStyleRe.ReplaceAllString(s, "")
	s = sanitizeEventRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "javascript:", "")
	s = sanitizeDangerRe.ReplaceAllString(s, "")
	return s
}

// BodyHasVisibleText returns false when the body is empty after sanitization,
// tag stripping, entity removal, and whitespace trimming. It is the server-side
// guard against silently persisting empty article bodies.
func BodyHasVisibleText(body string) bool {
	s := SanitizeHTML(body)
	s = htmlTagRe.ReplaceAllString(s, "")
	s = nbspEntityRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	return s != ""
}
