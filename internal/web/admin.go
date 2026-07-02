package web

import (
	"net"
	"net/http"

	"petition/internal/service"
)

type adminService interface {
	Login(email, password, ip string) (string, error)
	ValidateSession(token string) (string, error)
	Logout(token string) error
}

const sessionCookieName = "session"

type adminLoginData struct {
	AdminEmail   string
	AdminPage    bool
	CSRFToken    string
	Error        string
	BypassActive bool
}

type adminDashboardData struct {
	AdminEmail   string
	CSRFToken    string
	BypassActive bool
}

func (h *Handler) registerAdminRoutes() {
	h.mux.HandleFunc("GET /admin/login", h.adminLoginPage)
	h.mux.HandleFunc("POST /admin/login", h.adminLoginSubmit)
	h.mux.HandleFunc("POST /admin/logout", h.adminLogout)
	h.mux.HandleFunc("GET /admin/", h.adminDashboard)
}

func (h *Handler) adminLoginPage(w http.ResponseWriter, r *http.Request) {
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_login.html", adminLoginData{AdminPage: true, CSRFToken: csrfToken})
}

func (h *Handler) adminLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	formToken := r.FormValue("csrf_token")
	cookie, err := r.Cookie("csrf_token")
	if err != nil || cookie.Value == "" || cookie.Value != formToken {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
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
		h.renderTemplate(w, "admin_login.html", adminLoginData{AdminPage: true, CSRFToken: csrfToken, Error: "Too many requests. Please try again later."})
		return
	}
	if !h.loginEmailLimiter.Allow(email) {
		csrfToken := h.ensureCSRFCookie(w, r)
		w.WriteHeader(http.StatusTooManyRequests)
		h.renderTemplate(w, "admin_login.html", adminLoginData{AdminPage: true, CSRFToken: csrfToken, Error: "Too many requests. Please try again later."})
		return
	}

	sessionToken, loginErr := h.admin.Login(email, password, ip)
	if loginErr != nil {
		csrfToken := h.ensureCSRFCookie(w, r)
		msg := "Invalid credentials."
		if loginErr == service.ErrThrottled {
			msg = "Too many failed attempts. Please wait before trying again."
		}
		w.WriteHeader(http.StatusUnauthorized)
		h.renderTemplate(w, "admin_login.html", adminLoginData{AdminPage: true, CSRFToken: csrfToken, Error: msg})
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
	formToken := r.FormValue("csrf_token")
	cookie, err := r.Cookie("csrf_token")
	if err != nil || cookie.Value == "" || cookie.Value != formToken {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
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
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_dashboard.html", adminDashboardData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
	})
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
