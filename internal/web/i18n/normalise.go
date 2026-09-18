package i18n

import "strings"

// NormaliseFallbackChain normalises a raw comma-separated fallback chain
// string into a total ordering over Registry. It drops unknown codes,
// deduplicates keeping first occurrence, and appends every registered
// locale not already listed in registry order. An empty string produces
// registry order. The output is always a permutation of Registry codes.
func NormaliseFallbackChain(raw string) []string {
	codes := registryCodes()
	if raw == "" {
		return codes
	}

	seen := make(map[string]struct{}, len(Registry))
	var result []string

	for _, part := range strings.Split(raw, ",") {
		code := strings.TrimSpace(part)
		if code == "" {
			continue
		}
		if _, ok := Lookup(code); !ok {
			continue
		}
		if _, ok := seen[code]; ok {
			continue
		}
		seen[code] = struct{}{}
		result = append(result, code)
	}

	for _, code := range codes {
		if _, ok := seen[code]; !ok {
			result = append(result, code)
		}
	}

	return result
}

// RegistryCodes returns the ordered list of all registered locale codes.
func RegistryCodes() []string {
	return registryCodes()
}

func registryCodes() []string {
	codes := make([]string, len(Registry))
	for i, l := range Registry {
		codes[i] = l.Code
	}
	return codes
}
