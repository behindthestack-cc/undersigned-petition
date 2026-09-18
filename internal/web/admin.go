package web

import (
	"net"
	"net/http"
	"strings"

	"golang.org/x/text/language"
	"petition/internal/service"
	"petition/internal/web/i18n"
)

const (
	sessionCookieName     = "session"
	adminLocaleCookieName = "admin_locale"
)

// adminLoc resolves the admin locale from the request: cookie → Accept-Language → default.
func (h *Handler) adminLoc(r *http.Request) i18n.Loc {
	if c, err := r.Cookie(adminLocaleCookieName); err == nil && c.Value != "" {
		if _, ok := i18n.Lookup(c.Value); ok {
			return h.catalog.NewLoc(c.Value)
		}
	}
	if accept := r.Header.Get("Accept-Language"); accept != "" {
		tags, _, err := language.ParseAcceptLanguage(accept)
		if err == nil && len(tags) > 0 {
			base := tags[0]
			code, _, _ := strings.Cut(base.String(), "-")
			if _, ok := i18n.Lookup(code); ok {
				return h.catalog.NewLoc(code)
			}
		}
	}
	return h.catalog.NewLoc(i18n.DefaultLocale().Code)
}

type adminLoginData struct {
	i18n.Loc
	AdminEmail   string
	AdminPage    bool
	CSRFToken    string
	Error        string
	BypassActive bool
}

type adminDashboardData struct {
	i18n.Loc
	AdminEmail       string
	CSRFToken        string
	BypassActive     bool
	ActiveAdminNav   string
	FailedEmailCount int
	VerifyResult     *verifyReadout
}

type verifyReadout struct {
	Cached int
	Actual int
	Delta  int
	Synced bool
}

func (h *Handler) registerAdminRoutes() {
	h.mux.HandleFunc("GET /admin/login", h.adminLoginPage)
	h.mux.HandleFunc("POST /admin/login", h.adminLoginSubmit)
	h.mux.HandleFunc("POST /admin/logout", h.adminLogout)
	h.mux.HandleFunc("GET /admin/", h.adminDashboard)
	h.mux.HandleFunc("POST /admin/locale", h.adminLocaleSwitch)
}

func (h *Handler) adminLoginPage(w http.ResponseWriter, r *http.Request) {
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_login.html", adminLoginData{Loc: h.adminLoc(r), AdminPage: true, CSRFToken: csrfToken})
}

func (h *Handler) adminLoginSubmit(w http.ResponseWriter, r *http.Request) {
	loc := h.adminLoc(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	if !checkCSRF(w, r) {
		return
	}

	email := r.FormValue("email")
	password := r.FormValue("password")
	ip := clientIP(r)

	// HTTP-layer rate limiting — per IP and per email, independent of the service-layer
	// per-email backoff that tracks only failures.
	if !h.loginIPLimiter.Allow(ip) {
		csrfToken := h.ensureCSRFCookie(w, r)
		w.WriteHeader(http.StatusTooManyRequests)
		h.renderTemplate(w, "admin_login.html", adminLoginData{Loc: loc, AdminPage: true, CSRFToken: csrfToken, Error: loc.T("admin.login.error_too_many")})
		return
	}
	if !h.loginEmailLimiter.Allow(email) {
		csrfToken := h.ensureCSRFCookie(w, r)
		w.WriteHeader(http.StatusTooManyRequests)
		h.renderTemplate(w, "admin_login.html", adminLoginData{Loc: loc, AdminPage: true, CSRFToken: csrfToken, Error: loc.T("admin.login.error_too_many")})
		return
	}

	sessionToken, loginErr := h.admin.Login(email, password, ip)
	if loginErr != nil {
		csrfToken := h.ensureCSRFCookie(w, r)
		msg := loc.T("admin.login.error_invalid")
		if loginErr == service.ErrThrottled {
			msg = loc.T("admin.login.error_throttled")
		}
		w.WriteHeader(http.StatusUnauthorized)
		h.renderTemplate(w, "admin_login.html", adminLoginData{Loc: loc, AdminPage: true, CSRFToken: csrfToken, Error: msg})
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionToken,
		Path:     "/admin",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (h *Handler) adminLogout(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !checkCSRF(w, r) {
		return
	}

	if c, err := r.Cookie(sessionCookieName); err == nil {
		_ = h.admin.Logout(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:   sessionCookieName,
		Value:  "",
		Path:   "/admin",
		MaxAge: -1,
	})
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

func (h *Handler) adminDashboard(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	loc := h.adminLoc(r)
	csrfToken := h.ensureCSRFCookie(w, r)

	failedCount := 0
	if c, err := h.svc.FailedEmailJobsCount(); err == nil {
		failedCount = c
	}

	var vr *verifyReadout
	if results, err := h.svc.VerifyConfirmedCount(); err == nil && len(results) > 0 {
		result := results[0]
		vr = &verifyReadout{
			Cached: result.Cached,
			Actual: result.Actual,
			Delta:  result.Delta,
			Synced: result.Delta == 0,
		}
	}

	h.renderTemplate(w, "admin_dashboard.html", adminDashboardData{
		Loc:              loc,
		AdminEmail:       adminEmail,
		CSRFToken:        csrfToken,
		BypassActive:     h.bypassActive(),
		ActiveAdminNav:   "",
		FailedEmailCount: failedCount,
		VerifyResult:     vr,
	})
}

// adminLocaleSwitch sets the admin_locale cookie and reloads the referring page.
func (h *Handler) adminLocaleSwitch(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	code := r.FormValue("lang")
	if _, ok := i18n.Lookup(code); !ok {
		code = i18n.DefaultLocale().Code
	}
	http.SetCookie(w, &http.Cookie{
		Name:     adminLocaleCookieName,
		Value:    code,
		Path:     "/admin",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	referer := r.Header.Get("Referer")
	if referer == "" {
		referer = "/admin/"
	}
	http.Redirect(w, r, referer, http.StatusSeeOther)
}

// requireAdmin checks for a valid session. Returns the admin email and true on success,
// or redirects to /admin/login and returns ("", false) on failure.
func (h *Handler) requireAdmin(w http.ResponseWriter, r *http.Request) (string, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return "", false
	}
	email, err := h.admin.ValidateSession(c.Value)
	if err != nil || email == "" {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return "", false
	}
	return email, true
}

// clientIP extracts the client IP from the request.
// In production, this would read X-Forwarded-For; for now use RemoteAddr.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
