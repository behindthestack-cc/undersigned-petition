package domain

import (
	"regexp"
	"strings"
)

var (
	sanitizeScriptRe  = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	sanitizeStyleRe   = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	sanitizeEventRe   = regexp.MustCompile(`(?i)\s+on[a-zA-Z]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]*)`)
	sanitizeDangerRe  = regexp.MustCompile(`(?is)<(iframe|object|embed|applet|meta|link|base)[^>]*>`)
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
