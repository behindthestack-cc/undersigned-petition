// Package i18n is the UI translation spine: the locale registry, the
// per-locale Snippet Catalog, and the per-request Loc value templates use to
// reach it. See ADR-0022 (routing) and ADR-0023 (mechanism).
package i18n

import "fmt"

// Locale is one entry in the locale registry — a supported UI language and
// its path prefix.
type Locale struct {
	// Code is the BCP-47 language tag and the URL path-prefix segment
	// (e.g. "en" for /en/...).
	Code string
	// Default marks the locale used for "/" and as the coverage baseline.
	// Exactly one locale in Registry must set this.
	Default bool
}

// Registry is the ordered, single source of truth for supported locales.
// Consumed by the routing middleware, the Catalog loader, and (once the
// switch lands) its href builder. Adding a locale means adding an entry here
// plus its catalog YAML file — nothing else.
var Registry = []Locale{
	{Code: "en", Default: true},
	{Code: "de"},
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
