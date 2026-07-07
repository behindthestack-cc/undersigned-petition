// Package i18n is the UI translation spine: the locale registry, the
// per-locale Snippet Catalog, and the per-request Loc value templates use to
// reach it. See ADR-0022 (routing) and ADR-0023 (mechanism).
package i18n

import (
	"fmt"
	"strings"
	"sync"

	"golang.org/x/text/language"
)

// Locale is one entry in the locale registry — a supported UI language and
// its URL path prefix.
type Locale struct {
	// Code is the BCP-47 language tag and the URL path-prefix segment
	// (e.g. "en" for /en/...).
	Code string
	// Endonym is the locale's name in its own language, used in the
	// language-switch links (e.g. "English", "Deutsch", "Français").
	Endonym string
	// Default marks the locale used for "/" and as the coverage baseline.
	// Exactly one locale in Registry must set this.
	Default bool
}

// Registry is the ordered, single source of truth for supported locales.
// Consumed by the routing middleware and the Catalog loader. Adding a locale
// means adding an entry here plus its catalog YAML file — nothing else.
var Registry = []Locale{
	{Code: "en", Endonym: "English", Default: true},
	{Code: "de", Endonym: "Deutsch"},
	{Code: "fr", Endonym: "Français"},
}

// Lookup finds a registered locale by its path-prefix code.
func Lookup(code string) (Locale, bool) {
	for _, l := range Registry {
		if l.Code == code {
			return l, true
		}
	}
	return Locale{}, false
}

var ogLocaleMap = map[string]string{
	"en": "en_US",
	"de": "de_DE",
	"fr": "fr_FR",
}

// OGLocale returns the OpenGraph locale value for a BCP-47 language code
// (e.g. "en" → "en_US", "de" → "de_DE", "fr" → "fr_FR").
func OGLocale(code string) string {
	if loc, ok := ogLocaleMap[code]; ok {
		return loc
	}
	return code + "_" + strings.ToUpper(code)
}

// DefaultLocale returns the registry's default locale. Panics if the
// registry has none — a programming error, not a runtime condition.
func DefaultLocale() Locale {
	for _, l := range Registry {
		if l.Default {
			return l
		}
	}
	panic(fmt.Sprintf("i18n: locale registry %v has no default", Registry))
}

var (
	localeMatcher     language.Matcher
	localeMatcherOnce sync.Once
)

func supportedLocaleTags() []language.Tag {
	tags := make([]language.Tag, len(Registry))
	for i, l := range Registry {
		tags[i] = language.Make(l.Code)
	}
	return tags
}

// ResolveAcceptLanguage parses an Accept-Language header and returns the
// best matching locale code from the registry, falling back to the default
// locale when nothing matches or the header is empty/invalid.
func ResolveAcceptLanguage(acceptLanguage string) string {
	tags, _, err := language.ParseAcceptLanguage(acceptLanguage)
	if err != nil || len(tags) == 0 {
		return DefaultLocale().Code
	}

	localeMatcherOnce.Do(func() {
		localeMatcher = language.NewMatcher(supportedLocaleTags())
	})

	_, index, _ := localeMatcher.Match(tags...)
	return Registry[index].Code
}
