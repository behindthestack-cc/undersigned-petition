package i18n

import (
	"embed"
	"errors"
	"fmt"
	"sort"
	"strings"

	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
	"gopkg.in/yaml.v3"
)

//go:embed *.yaml
var catalogFS embed.FS

// Catalog holds the parsed Snippet Catalog for every registered locale.
type Catalog struct {
	bundle *goi18n.Bundle
	// locs caches one Loc per registered locale code, built once at startup.
	// A Localizer/Printer pair is read-only after construction and safe to
	// share across concurrent requests, so there's no reason to rebuild them
	// on every NewLoc call.
	locs map[string]Loc
}

// NewCatalog loads the embedded per-locale YAML catalog files for every
// registry entry and runs the startup coverage check. It panics on any load
// error or coverage gap — the app must refuse to start rather than serve a
// partial catalog.
func NewCatalog() *Catalog {
	bundle := goi18n.NewBundle(language.English)
	bundle.RegisterUnmarshalFunc("yaml", yaml.Unmarshal)

	keysByLocale := make(map[string]map[string]bool, len(Registry))
	for _, loc := range Registry {
		path := loc.Code + ".yaml"
		data, err := catalogFS.ReadFile(path)
		if err != nil {
			panic(fmt.Sprintf("i18n: load catalog %s: %v", path, err))
		}
		mf, err := bundle.ParseMessageFileBytes(data, path)
		if err != nil {
			panic(fmt.Sprintf("i18n: parse catalog %s: %v", path, err))
		}
		keys := make(map[string]bool, len(mf.Messages))
		for _, m := range mf.Messages {
			keys[m.ID] = true
		}
		keysByLocale[loc.Code] = keys
	}
	if err := checkCoverageForRegistry(Registry, keysByLocale); err != nil {
		panic("i18n: " + err.Error())
	}

	locs := make(map[string]Loc, len(Registry))
	for _, loc := range Registry {
		locs[loc.Code] = Loc{
			lang:      loc.Code,
			localizer: goi18n.NewLocalizer(bundle, loc.Code),
			printer:   messagePrinter(loc.Code),
		}
	}
	return &Catalog{bundle: bundle, locs: locs}
}

// checkCoverageForRegistry asserts every locale in registry carries every
// message key used by any locale. The canonical key set is the union across
// all locales, so an untranslated key in any single file is loud and named.
func checkCoverageForRegistry(registry []Locale, keysByLocale map[string]map[string]bool) error {
	canonical := map[string]bool{}
	for _, keys := range keysByLocale {
		for k := range keys {
			canonical[k] = true
		}
	}

	var problems []string
	for _, loc := range registry {
		keys := keysByLocale[loc.Code]
		var missing []string
		for k := range canonical {
			if !keys[k] {
				missing = append(missing, k)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			problems = append(problems, fmt.Sprintf("locale %q missing keys: %s", loc.Code, strings.Join(missing, ", ")))
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// NewLoc returns the Loc bound to langCode, cached at catalog-build time for
// every registered locale. A langCode outside the registry (shouldn't happen
// in production — the routing middleware only ever resolves registered
// codes) still gets a working, uncached Loc.
func (c *Catalog) NewLoc(langCode string) Loc {
	if loc, ok := c.locs[langCode]; ok {
		return loc
	}
	return Loc{
		lang:      langCode,
		localizer: goi18n.NewLocalizer(c.bundle, langCode),
		printer:   messagePrinter(langCode),
	}
}
