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

	seen := make(map[string]bool, len(Registry))
	var result []string

	for _, part := range strings.Split(raw, ",") {
		code := strings.TrimSpace(part)
		if code == "" {
			continue
		}
		if !isRegistered(code) {
			continue
		}
		if seen[code] {
			continue
		}
		seen[code] = true
		result = append(result, code)
	}

	for _, code := range codes {
		if !seen[code] {
			result = append(result, code)
		}
	}

	return result
}

func isRegistered(code string) bool {
	for _, l := range Registry {
		if l.Code == code {
			return true
		}
	}
	return false
}

func registryCodes() []string {
	codes := make([]string, len(Registry))
	for i, l := range Registry {
		codes[i] = l.Code
	}
	return codes
}