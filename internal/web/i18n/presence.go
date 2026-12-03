package i18n

// Presence is the set of Locales a page declares to search engines — the
// hreflang alternates — plus the x-default those alternates resolve to. See
// ADR-0044. A document page's Presence is built from the Locales with a
// Published Copy; a site page's Presence (SitePresence) is every registered
// Locale.
type Presence struct {
	locales  []Locale
	xDefault string
}

// NewPresence builds a Presence from a list of Locale codes and an
// already-normalised Fallback Chain. Codes not in the registry are dropped;
// the given order is kept, since that order is what keeps a page's bytes
// unchanged by this type's introduction.
//
// x-default is the Default Locale if it is present, otherwise the first
// chain Locale that is present. With nothing present, it is the Default
// Locale — today's Article-page behaviour for a 404'd document, never
// rendered.
func NewPresence(codes []string, chain []string) Presence {
	var locales []Locale
	for _, code := range codes {
		if l, ok := Lookup(code); ok {
			locales = append(locales, l)
		}
	}

	xDefault := DefaultLocale().Code
	if !presenceHas(locales, xDefault) {
		for _, code := range chain {
			if presenceHas(locales, code) {
				xDefault = code
				break
			}
		}
	}

	return Presence{locales: locales, xDefault: xDefault}
}

// SitePresence is the Presence of every registered Locale — the site page
// case (Petition, News list, and the rest). Its x-default is always the
// Default Locale, since the Default Locale is always registered.
func SitePresence(chain []string) Presence {
	return NewPresence(RegistryCodes(), chain)
}

// PresentLocales returns the Presence's Locales, in the order they were
// given at construction.
func (p Presence) PresentLocales() []Locale {
	return p.locales
}

// XDefault returns the Locale code the Presence resolves "x-default" to.
func (p Presence) XDefault() string {
	return p.xDefault
}

func presenceHas(locales []Locale, code string) bool {
	for _, l := range locales {
		if l.Code == code {
			return true
		}
	}
	return false
}
