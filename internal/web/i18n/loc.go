package i18n

import (
	"fmt"
	"html/template"
	"reflect"
	"time"

	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// MissingKeyError is panicked by Loc.T when a catalog key is unknown (a
// typo, or a key never added to any locale file). It is never recovered
// into a raw ID or blank string — see the render-layer recover in the web
// package, which turns it into a panic (dev) or a logged 500 (prod).
type MissingKeyError struct {
	Key string
	Err error
}

func (e MissingKeyError) Error() string {
	return fmt.Sprintf("i18n: missing catalog key %q: %v", e.Key, e.Err)
}

func messagePrinter(langCode string) *message.Printer {
	return message.NewPrinter(language.Make(langCode))
}

// Loc is bound to one request's resolved locale and embedded (anonymously)
// in every public page-data struct, built once per request from the context
// locale. Its T, Lang, Num, and Date methods are promoted onto the
// embedding struct, reachable from templates as $.T, $.Lang, $.Num, $.Date.
type Loc struct {
	lang      string
	localizer *goi18n.Localizer
	printer   *message.Printer
	// CleanPath is the current request path without the locale prefix,
	// used by the language-switch template to construct links to other
	// locales under the same resource (e.g. /de/news/{slug}).
	CleanPath string
}

// Lang returns the BCP-47 language tag, e.g. for <html lang="{{$.Lang}}">.
func (l Loc) Lang() string {
	return l.lang
}

// numericDisplayKeys are the kv keys that, when passed to T, are rendered
// with this locale's digit grouping (Num) in the displayed message while
// the raw numeric value still drives CLDR plural selection.
var numericDisplayKeys = [...]string{"count", "goal"}

// T looks up key in the Snippet Catalog and renders it with the given
// key/value pairs as named template data (a "count" pair also selects the
// CLDR plural form). An unknown key panics with MissingKeyError — it never
// renders a raw ID or a blank string.
func (l Loc) T(key string, kvs ...interface{}) string {
	data, count := kvsToTemplateData(kvs)
	for _, k := range numericDisplayKeys {
		if v, ok := data[k]; ok {
			data[k] = l.Num(v)
		}
	}
	msg, err := l.localizer.Localize(&goi18n.LocalizeConfig{
		MessageID:    key,
		TemplateData: data,
		PluralCount:  count,
	})
	if err != nil {
		panic(MissingKeyError{Key: key, Err: err})
	}
	return msg
}

// HTML is like T but marks the result as trusted HTML instead of letting
// html/template escape it — for the handful of catalog entries that embed
// inline emphasis (<strong>/<em>) around a phrase, the same way
// store.Article.Body is marked trusted (see publicArticleData.Body). Catalog
// entries are developer-authored, not user input, so this is safe — but
// only when kvs carries no user-controlled data, since an interpolated
// value would also skip escaping. Reach for T instead unless a key
// specifically needs inline markup.
func (l Loc) HTML(key string, kvs ...interface{}) template.HTML {
	return template.HTML(l.T(key, kvs...)) //nolint:gosec
}

// kvsToTemplateData panics on malformed input (odd length, non-string key)
// rather than silently dropping or miskeying data — a call-site typo should
// fail as loudly as an unknown catalog key does.
func kvsToTemplateData(kvs []interface{}) (map[string]interface{}, interface{}) {
	if len(kvs) == 0 {
		return nil, nil
	}
	if len(kvs)%2 != 0 {
		panic(fmt.Sprintf("i18n: T called with an odd number of key/value arguments: %v", kvs))
	}
	data := make(map[string]interface{}, len(kvs)/2)
	for i := 0; i < len(kvs); i += 2 {
		key, ok := kvs[i].(string)
		if !ok {
			panic(fmt.Sprintf("i18n: T key at position %d must be a string, got %T", i, kvs[i]))
		}
		data[key] = kvs[i+1]
	}
	var count interface{}
	if c, ok := data["count"]; ok {
		count = c
	}
	return data, count
}

// Num formats n using this locale's digit grouping (e.g. "12,345"). n may be
// any integer kind, or a pointer to one (page-data structs commonly carry
// optional numbers like Goal as *int64) — a nil pointer formats as 0 rather
// than panicking, since callers may not all guard it the way today's
// templates do.
func (l Loc) Num(n interface{}) string {
	v := reflect.ValueOf(n)
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return l.printer.Sprintf("%d", 0)
		}
		v = v.Elem()
	}
	return l.printer.Sprintf("%d", v.Interface())
}

// dateMonthKeys are the canonical month message IDs, indexed 1-12 to match
// time.Month.
var dateMonthKeys = [...]string{
	"", // unused zero index
	"date.month.1", "date.month.2", "date.month.3", "date.month.4",
	"date.month.5", "date.month.6", "date.month.7", "date.month.8",
	"date.month.9", "date.month.10", "date.month.11", "date.month.12",
}

// Date renders t through the catalog — month names and the day/month/year
// order are ordinary catalog entries (date.month.1..12, date.format), so a
// missing one is loud like any other key instead of pulling in CLDR
// date-pattern machinery for the handful of dates the site shows.
func (l Loc) Date(t time.Time) string {
	month := l.T(dateMonthKeys[int(t.Month())])
	return l.T("date.format", "day", t.Day(), "month", month, "year", t.Year())
}
