package i18n

import "context"

type ctxKey struct{}

type cleanPathCtxKey struct{}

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

// WithCleanPath stores the URL path without the locale prefix in context
// so the template layer can construct language-switch links.
func WithCleanPath(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, cleanPathCtxKey{}, path)
}

// CleanPathFromContext returns the locale-stripped path stored by
// WithCleanPath, or "/" if none was stored.
func CleanPathFromContext(ctx context.Context) string {
	if p, ok := ctx.Value(cleanPathCtxKey{}).(string); ok {
		return p
	}
	return "/"
}
