package i18n

import "context"

type ctxKey struct{}

// WithLocale returns a context carrying the locale resolved by the routing
// middleware from the URL path prefix.
func WithLocale(ctx context.Context, loc Locale) context.Context {
	return context.WithValue(ctx, ctxKey{}, loc)
}

// FromContext returns the locale the routing middleware resolved for this
// request. Routes that bypass the middleware (admin, static, uploads) never
// call this — it falls back to the registry default for them.
func FromContext(ctx context.Context) Locale {
	if loc, ok := ctx.Value(ctxKey{}).(Locale); ok {
		return loc
	}
	return DefaultLocale()
}
