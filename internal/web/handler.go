package web

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"petition/internal/blocks"
	"petition/internal/domain"
	"petition/internal/ratelimit"
	"petition/internal/service"
	"petition/internal/web/i18n"
)

// RateLimitConfig holds per-endpoint rate limit parameters.
type RateLimitConfig struct {
	SignIPLimit      int
	SignIPWindow     time.Duration
	SignEmailLimit   int
	SignEmailWindow  time.Duration
	LoginIPLimit     int
	LoginIPWindow    time.Duration
	LoginEmailLimit  int
	LoginEmailWindow time.Duration
}

// DefaultRateLimitConfig returns production-suitable rate limit defaults.
func DefaultRateLimitConfig() RateLimitConfig {
	return RateLimitConfig{
		SignIPLimit:      10,
		SignIPWindow:     time.Hour,
		SignEmailLimit:   5,
		SignEmailWindow:  time.Hour,
		LoginIPLimit:     30,
		LoginIPWindow:    time.Hour,
		LoginEmailLimit:  20,
		LoginEmailWindow: time.Hour,
	}
}

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// allPageNames lists every page template so per-page sets can be pre-parsed.
var allPageNames = []string{
	"public.html",
	"confirm.html",
	"withdraw.html",
	"privacy.html",
	"contact.html",
	"public_news.html",
	"public_article.html",
	"admin_login.html",
	"admin_dashboard.html",
	"admin_petition.html",
	"admin_signatures.html",
	"admin_signature_detail.html",
	"admin_articles.html",
	"admin_article_edit.html",
	"admin_purge.html",
	"admin_settings.html",
}

type Handler struct {
	db                *sql.DB
	mux               *http.ServeMux
	root              http.Handler
	svc               *service.PetitionService
	signing           *service.SigningService
	confirmation      *service.ConfirmationService
	admin             *service.AdminService
	withdrawal        *service.WithdrawalService
	review            *service.ReviewService
	moderation        *service.ModerationService
	bypass            *service.BypassService
	articles          *service.ArticleService
	purge             *service.PurgeService
	settings          *service.SettingsService
	uploadDir         string
	siteURL           string
	tmpls             map[string]*template.Template
	catalog           *i18n.Catalog
	devMode           bool
	signIPLimiter     *ratelimit.Limiter
	signEmailLimiter  *ratelimit.Limiter
	loginIPLimiter    *ratelimit.Limiter
	loginEmailLimiter *ratelimit.Limiter
}

func NewHandler(db *sql.DB, svc *service.PetitionService, signing *service.SigningService, confirmation *service.ConfirmationService, admin *service.AdminService, withdrawal *service.WithdrawalService, review *service.ReviewService, moderation *service.ModerationService, bypass *service.BypassService, articles *service.ArticleService, purge *service.PurgeService, settings *service.SettingsService, _ []byte, clock domain.Clock, rlConfig RateLimitConfig, siteURL string, devMode bool) *Handler {
	tmpls := make(map[string]*template.Template, len(allPageNames))
	funcMap := template.FuncMap{
		"dict":       dict,
		"allLocales": func() []i18n.Locale { return i18n.Registry },
		"otherLocales": func(current string) []i18n.Locale {
			var others []i18n.Locale
			for _, l := range i18n.Registry {
				if l.Code != current {
					others = append(others, l)
				}
			}
			return others
		},
		"ogLocale":            i18n.OGLocale,
		"languageSwitchLinks": allLanguageSwitchLinks,
	}
	for _, page := range allPageNames {
		tmpls[page] = template.Must(template.New("").Funcs(funcMap).ParseFS(templateFS, "templates/base.html", "templates/"+page))
	}

	staticSub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic("static embed sub-FS: " + err.Error())
	}

	h := &Handler{
		db:                db,
		mux:               http.NewServeMux(),
		svc:               svc,
		signing:           signing,
		confirmation:      confirmation,
		admin:             admin,
		withdrawal:        withdrawal,
		review:            review,
		moderation:        moderation,
		bypass:            bypass,
		articles:          articles,
		purge:             purge,
		settings:          settings,
		uploadDir:         "./uploads",
		siteURL:           siteURL,
		tmpls:             tmpls,
		catalog:           i18n.NewCatalog(),
		devMode:           devMode,
		signIPLimiter:     ratelimit.New(clock, rlConfig.SignIPWindow, rlConfig.SignIPLimit),
		signEmailLimiter:  ratelimit.New(clock, rlConfig.SignEmailWindow, rlConfig.SignEmailLimit),
		loginIPLimiter:    ratelimit.New(clock, rlConfig.LoginIPWindow, rlConfig.LoginIPLimit),
		loginEmailLimiter: ratelimit.New(clock, rlConfig.LoginEmailWindow, rlConfig.LoginEmailLimit),
	}
	h.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))
	h.mux.Handle("GET /uploads/", http.StripPrefix("/uploads/", nosniffMiddleware(http.FileServer(http.Dir(h.uploadDir)))))
	h.mux.HandleFunc("GET /", h.publicPage)
	h.mux.HandleFunc("GET /count", h.handleCount)
	h.mux.HandleFunc("GET /robots.txt", h.handleRobots)
	h.mux.HandleFunc("GET /sitemap.xml", h.handleSitemap)
	h.mux.HandleFunc("GET /privacy", h.handlePrivacy)
	h.mux.HandleFunc("GET /contact", h.handleContact)
	h.mux.HandleFunc("POST /sign", h.handleSign)
	h.mux.HandleFunc("GET /confirm", h.handleConfirm)
	h.mux.HandleFunc("POST /confirm/resend", csrfPost(h.handleResend))
	h.registerAdminRoutes()
	h.registerWithdrawRoutes()
	h.registerSignatureRoutes()
	h.registerModerationRoutes()
	h.registerBypassRoutes()
	h.registerPetitionAdminRoutes()
	h.registerArticleRoutes()
	h.registerUploadRoutes()
	h.registerPurgeRoutes()
	h.registerSettingsRoutes()
	h.root = withLocale(h.mux)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		h.handleHealthz(w, r)
		return
	}
	h.root.ServeHTTP(w, r)
}

// LanguageSwitchLink is one entry in the language-switch bar — the locale's
// endonym and the URL the link points to under the current path.
type LanguageSwitchLink struct {
	Code    string
	Endonym string
	URL     string
	Current bool
}

// allLanguageSwitchLinks builds the slice of LanguageSwitchLink values for
// the full locale registry, each pointing to the same clean path under that
// locale's prefix.
func allLanguageSwitchLinks(cleanPath, currentCode string) []LanguageSwitchLink {
	links := make([]LanguageSwitchLink, len(i18n.Registry))
	for i, loc := range i18n.Registry {
		u := "/" + loc.Code + cleanPath
		links[i] = LanguageSwitchLink{
			Code:    loc.Code,
			Endonym: loc.Endonym,
			URL:     u,
			Current: loc.Code == currentCode,
		}
	}
	return links
}

// loc builds the Loc for the request's context locale (resolved by the
// withLocale middleware) — call once per handler and thread it into every
// page-data literal the handler constructs. CleanPath is populated from the
// context so the language-switch template can construct links.
func (h *Handler) loc(r *http.Request) i18n.Loc {
	loc := h.catalog.NewLoc(i18n.FromContext(r.Context()).Code)
	loc.CleanPath = i18n.CleanPathFromContext(r.Context())
	return loc
}

// recoverI18nPanic recovers an i18n.MissingKeyError panicked by $.T during
// template execution (see Loc.T) and turns it into the ADR-0023 "loud on
// missing" behavior: re-panic in dev (crash loudly, visible immediately),
// log and respond 500 in prod. Any other panic is not ours to handle and is
// re-raised unchanged. Must run before any bytes are written to w, which
// renderTemplate and renderBoostedFragment guarantee by buffering first.
func (h *Handler) recoverI18nPanic(w http.ResponseWriter) {
	r := recover()
	if r == nil {
		return
	}
	if _, ok := r.(i18n.MissingKeyError); !ok {
		panic(r)
	}
	log.Printf("%v", r)
	if h.devMode {
		panic(r)
	}
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

// renderTemplate executes the named page template (parsed as base + page) and writes the response.
func (h *Handler) renderTemplate(w http.ResponseWriter, name string, data interface{}) {
	defer h.recoverI18nPanic(w)
	t, ok := h.tmpls[name]
	if !ok {
		http.Error(w, "template not found: "+name, http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "base", data); err != nil {
		http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes()) //nolint:errcheck
}

// renderBoostedOrFull checks for a "main-content" boosted target and renders site_nav + content
// blocks if present, otherwise renders the full page template. Handlers that need this pattern
// (contact, news index, article detail) use this to avoid duplicating the target check.
func (h *Handler) renderBoostedOrFull(w http.ResponseWriter, r *http.Request, tmpl string, data interface{}) {
	targets := parseTargets(r)
	if hasTarget(targets, "main-content") {
		h.renderBoostedFragment(w, tmpl, []string{"site_nav", "content"}, data)
		return
	}
	h.renderTemplate(w, tmpl, data)
}

// renderFragment executes a named {{define}} block from the named page template and writes it directly,
// without the base HTML shell. Used for alpine-ajax fragment swap responses.
func (h *Handler) renderFragment(w http.ResponseWriter, tmplName, blockName string, data interface{}) {
	h.renderBoostedFragment(w, tmplName, []string{blockName}, data)
}

// renderBoostedFragment renders multiple named blocks from the named page template and concatenates
// them. Used for alpine-ajax boosted nav responses that swap both #main-content and #site-nav.
func (h *Handler) renderBoostedFragment(w http.ResponseWriter, tmplName string, blockNames []string, data interface{}) {
	defer h.recoverI18nPanic(w)
	t, ok := h.tmpls[tmplName]
	if !ok {
		http.Error(w, "template not found: "+tmplName, http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	for _, name := range blockNames {
		if err := t.ExecuteTemplate(&buf, name, data); err != nil {
			http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes()) //nolint:errcheck
}

// alpineAjaxHeader is the request header set by the alpine-ajax library for AJAX swaps.
const alpineAjaxHeader = "X-Alpine-Request"

// alpineTargetHeader carries the space-separated element IDs alpine-ajax will swap.
const alpineTargetHeader = "X-Alpine-Target"

// isFragmentRequest reports whether r was made by alpine-ajax (fragment swap, not full navigation).
func isFragmentRequest(r *http.Request) bool {
	return r.Header.Get(alpineAjaxHeader) != ""
}

// parseTargets returns the space-separated target IDs from X-Alpine-Target, or nil.
func parseTargets(r *http.Request) []string {
	v := r.Header.Get(alpineTargetHeader)
	if v == "" {
		return nil
	}
	return strings.Fields(v)
}

// hasTarget reports whether id is present in targets.
func hasTarget(targets []string, id string) bool {
	for _, t := range targets {
		if t == id {
			return true
		}
	}
	return false
}

type publicPageData struct {
	i18n.Loc
	AdminEmail      string
	AdminPage       bool
	ActiveNav       string
	Body            string
	ConfirmedCount  int
	Goal            *int64
	Open            bool
	CSRFToken       string
	Submitted       bool
	Names           []domain.PublicSignature
	NamesTotal      int
	NamesPage       int
	NamesPrevPage   int
	NamesNextPage   int
	NamesTotalPages int
	MetaDescription string
	SiteURL         string
	BypassActive    bool
	CanonicalPath   string
	HrefLangLocales []i18n.Locale
	CanonicalLocale string
	XDefaultLocale  string
	ResolvedLocale  string
	ResolvedEndonym string
	Stale           bool
	// Sign-form fragment fields
	SignError               string
	SubmittedName           string
	SubmittedEmail          string
	SubmittedCountry        string
	SubmittedProfession     string
	SubmittedComment        string
	SubmittedPublishConsent bool
}

// assemblePublicPage builds the full public page data from a names page and CSRF token.
// It fetches the public view (body/count/goal/open) resolved through the fallback chain,
// the published names page, and pagination.
func (h *Handler) assemblePublicPage(namesPage int, csrfToken string, loc i18n.Loc, r *http.Request) (publicPageData, error) {
	requestedLocale := i18n.FromContext(r.Context()).Code
	chain := h.normalisedChain()
	view, err := h.svc.GetPublicViewByLocale(requestedLocale, chain)
	if err != nil {
		return publicPageData{}, err
	}
	const namesPerPage = 20
	names, namesTotal, err := h.moderation.ListPublishedNames(namesPage, namesPerPage)
	if err != nil {
		return publicPageData{}, err
	}
	namesPg := paginate(namesTotal, namesPage, namesPerPage)
	var resolvedEndonym string
	if loc, ok := i18n.Lookup(view.ResolvedLocale); ok {
		resolvedEndonym = loc.Endonym
	}
	return publicPageData{
		Loc:             loc,
		ActiveNav:       "petition",
		Body:            view.Body,
		ConfirmedCount:  view.ConfirmedCount,
		Goal:            view.Goal,
		Open:            view.Open,
		CSRFToken:       csrfToken,
		Names:           names,
		NamesTotal:      namesTotal,
		NamesPage:       namesPg.Page,
		NamesPrevPage:   namesPg.PrevPage,
		NamesNextPage:   namesPg.NextPage,
		NamesTotalPages: namesPg.TotalPages,
		MetaDescription: truncateStr(blocks.PlainText(view.Body), 160),
		SiteURL:         h.siteURL,
		CanonicalPath:   canonicalPathRoot,
		ResolvedLocale:  view.ResolvedLocale,
		ResolvedEndonym: resolvedEndonym,
		Stale:           view.Stale,
	}, nil
}

func (h *Handler) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := h.db.Ping(); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("unavailable")) //nolint:errcheck
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok")) //nolint:errcheck
}

func (h *Handler) publicPage(w http.ResponseWriter, r *http.Request) {
	csrfToken := h.ensureCSRFCookie(w, r)
	namesPage := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("names_page")); err == nil && p > 0 {
		namesPage = p
	}
	data, err := h.assemblePublicPage(namesPage, csrfToken, h.loc(r), r)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	targets := parseTargets(r)
	if hasTarget(targets, "names-list") {
		h.renderFragment(w, "public.html", "names_list", data)
		return
	}
	if hasTarget(targets, "main-content") {
		h.renderBoostedFragment(w, "public.html", []string{"site_nav", "content"}, data)
		return
	}
	if isFragmentRequest(r) {
		h.renderFragment(w, "public.html", "names_list", data)
		return
	}
	h.renderTemplate(w, "public.html", data)
}

func (h *Handler) handleSign(w http.ResponseWriter, r *http.Request) {
	loc := h.loc(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	// Check petition open status before anything else.
	open, err := h.svc.IsPetitionOpen()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if !open {
		h.renderClosed(w, loc)
		return
	}

	// Honeypot check — runs before CSRF so bots always get the same 200 response.
	if r.FormValue("website") != "" {
		h.renderSubmitted(w, r, loc)
		return
	}

	// CSRF validation
	if !checkCSRF(w, r) {
		return
	}

	// Basic validation — on failure render the form back with the error and preserved input.
	name := r.FormValue("name")
	email := r.FormValue("email")
	if name == "" || email == "" {
		csrfToken := h.ensureCSRFCookie(w, r)
		if isFragmentRequest(r) {
			// Fragment: render only the sign form fields; do not call the assembler.
			h.renderFragment(w, "public.html", "sign_fragment", publicPageData{
				Loc:                     loc,
				Open:                    true,
				SignError:               loc.T("sign.error_required"),
				SubmittedName:           name,
				SubmittedEmail:          email,
				SubmittedCountry:        r.FormValue("country"),
				SubmittedProfession:     r.FormValue("profession"),
				SubmittedComment:        r.FormValue("comment"),
				SubmittedPublishConsent: r.FormValue("publish_consent") == "on",
				CSRFToken:               csrfToken,
			})
			return
		}
		// Full-page: assemble then overlay sign-error and submitted-input fields.
		data, err := h.assemblePublicPage(1, csrfToken, loc, r)
		if err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		data.SignError = loc.T("sign.error_required")
		data.SubmittedName = name
		data.SubmittedEmail = email
		data.SubmittedCountry = r.FormValue("country")
		data.SubmittedProfession = r.FormValue("profession")
		data.SubmittedComment = r.FormValue("comment")
		data.SubmittedPublishConsent = r.FormValue("publish_consent") == "on"
		h.renderTemplate(w, "public.html", data)
		return
	}

	// Rate limiting — throttled requests return the same Uniform Sign Response so the
	// outcome (real sign vs. throttle) is not observable by the submitter.
	ip := clientIP(r)
	if !h.signIPLimiter.Allow(ip) {
		h.renderSubmitted(w, r, loc)
		return
	}
	if !h.signEmailLimiter.Allow(email) {
		h.renderSubmitted(w, r, loc)
		return
	}

	publishConsent := r.FormValue("publish_consent") == "on"

	locale := i18n.FromContext(r.Context()).Code

	cmd := service.SignCommand{
		Name:           name,
		Email:          email,
		Country:        r.FormValue("country"),
		Profession:     r.FormValue("profession"),
		Comment:        r.FormValue("comment"),
		PublishConsent: publishConsent,
		Locale:         locale,
	}
	if err := h.signing.Sign(cmd); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	h.renderSubmitted(w, r, loc)
}

// renderSubmitted renders the post-submission confirmation. Fragment requests get only
// the sign_fragment block; full navigations get the complete page via the assembler.
func (h *Handler) renderSubmitted(w http.ResponseWriter, r *http.Request, loc i18n.Loc) {
	if isFragmentRequest(r) {
		view, err := h.svc.GetPublicView()
		if err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		h.renderFragment(w, "public.html", "sign_fragment", publicPageData{
			Loc:       loc,
			Body:      view.Body,
			Goal:      view.Goal,
			Open:      view.Open,
			Submitted: true,
		})
		return
	}
	csrfToken := h.ensureCSRFCookie(w, r)
	data, err := h.assemblePublicPage(1, csrfToken, loc, r)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	data.Submitted = true
	h.renderTemplate(w, "public.html", data)
}

// renderClosed renders the closed-petition page.
func (h *Handler) renderClosed(w http.ResponseWriter, loc i18n.Loc) {
	view, err := h.svc.GetPublicView()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	h.renderTemplate(w, "public.html", publicPageData{
		Loc:             loc,
		ActiveNav:       "petition",
		Body:            view.Body,
		Goal:            view.Goal,
		Open:            false,
		MetaDescription: truncateStr(blocks.PlainText(view.Body), 160),
		SiteURL:         h.siteURL,
		CanonicalPath:   canonicalPathRoot,
	})
}

// handleCount returns the confirmed_count fragment — always a fragment, never a full page.
// Used by alpine-ajax to refresh the live count without a full reload.
func (h *Handler) handleCount(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.GetPublicView()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	h.renderFragment(w, "public.html", "confirmed_count", publicPageData{
		Loc:            h.loc(r),
		ConfirmedCount: view.ConfirmedCount,
		Goal:           view.Goal,
	})
}

const (
	canonicalPathRoot     = "/"
	canonicalPathConfirm  = "/confirm"
	canonicalPathWithdraw = "/withdraw"
)

// truncateStr returns s truncated to max runes, appending "…" if truncated.
func truncateStr(s string, max int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
}

type confirmPageData struct {
	i18n.Loc
	AdminEmail      string
	AdminPage       bool
	ActiveNav       string
	Outcome         string // "success", "already_confirmed", "expired", "resent", "invalid"
	Token           string // original token (for resend form)
	CSRFToken       string
	BypassActive    bool
	SiteURL         string
	CanonicalPath   string
	HrefLangLocales []i18n.Locale
	CanonicalLocale string
	XDefaultLocale  string
}

func (h *Handler) handleConfirm(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	csrfToken := h.ensureCSRFCookie(w, r)
	loc := h.loc(r)

	if token == "" {
		h.renderTemplate(w, "confirm.html", confirmPageData{Loc: loc, Outcome: "invalid", CSRFToken: csrfToken, SiteURL: h.siteURL, CanonicalPath: canonicalPathConfirm})
		return
	}

	outcome, err := h.confirmation.Confirm(token)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	var outcomeStr string
	switch outcome {
	case service.ConfirmOutcomeSuccess:
		outcomeStr = "success"
	case service.ConfirmOutcomeAlreadyConfirmed:
		outcomeStr = "already_confirmed"
	case service.ConfirmOutcomeExpired:
		outcomeStr = "expired"
	default:
		outcomeStr = "invalid"
	}

	h.renderTemplate(w, "confirm.html", confirmPageData{Loc: loc, Outcome: outcomeStr, Token: token, CSRFToken: csrfToken, SiteURL: h.siteURL, CanonicalPath: canonicalPathConfirm})
}

func (h *Handler) handleResend(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	if !checkCSRF(w, r) {
		return
	}
	oldToken := r.FormValue("token")
	if oldToken != "" {
		locale := i18n.FromContext(r.Context()).Code
		if err := h.confirmation.Resend(oldToken, locale); err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	}

	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "confirm.html", confirmPageData{Loc: h.loc(r), Outcome: "resent", CSRFToken: csrfToken, SiteURL: h.siteURL, CanonicalPath: canonicalPathConfirm})
}

// ensureCSRFCookie returns the existing CSRF token from the cookie or generates and sets a new one.
func (h *Handler) ensureCSRFCookie(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie("csrf_token"); err == nil && c.Value != "" {
		return c.Value
	}
	b := make([]byte, 16)
	rand.Read(b) //nolint:errcheck
	token := hex.EncodeToString(b)
	http.SetCookie(w, &http.Cookie{
		Name:     "csrf_token",
		Value:    token,
		Path:     "/",
		SameSite: http.SameSiteLaxMode,
		HttpOnly: true,
	})
	return token
}

// dict constructs a map from alternating key-value pairs for use in
// parameterized template calls (e.g. {{template "x" dict "key" "val"}}).
func dict(values ...interface{}) (map[string]interface{}, error) {
	if len(values)%2 != 0 {
		return nil, errors.New("dict requires an even number of arguments")
	}
	m := make(map[string]interface{}, len(values)/2)
	for i := 0; i < len(values); i += 2 {
		key, ok := values[i].(string)
		if !ok {
			return nil, errors.New("dict keys must be strings")
		}
		m[key] = values[i+1]
	}
	return m, nil
}

// nosniffMiddleware wraps an http.Handler to set X-Content-Type-Options: nosniff
// on every response.
func nosniffMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}
