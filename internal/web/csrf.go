package web

import (
	"net/http"
	"strings"
)

// checkCSRF compares the form csrf_token against the cookie csrf_token.
// Assumes r.ParseForm() has already been called.
func checkCSRF(w http.ResponseWriter, r *http.Request) bool {
	formToken := r.FormValue("csrf_token")
	cookie, err := r.Cookie("csrf_token")
	if err != nil || cookie.Value == "" || cookie.Value != formToken {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return false
	}
	return true
}

// adminPost wraps an admin POST handler with requireAdmin → parse body (sniffing
// Content-Type) → checkCSRF. Sniffs multipart/form-data so the edit Save form
// (which has enctype=multipart/form-data for optional image upload) can submit
// its csrf_token, title, and body correctly. The public csrfPost stays
// urlencoded-only on purpose (ADR-0018).
func (h *Handler) adminPost(next func(w http.ResponseWriter, r *http.Request, adminEmail string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		adminEmail, ok := h.requireAdmin(w, r)
		if !ok {
			return
		}
		contentType := r.Header.Get("Content-Type")
		var parseErr error
		if strings.HasPrefix(contentType, "multipart/form-data") {
			parseErr = r.ParseMultipartForm(10 << 20)
		} else {
			parseErr = r.ParseForm()
		}
		if parseErr != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if !checkCSRF(w, r) {
			return
		}
		next(w, r, adminEmail)
	}
}

// csrfPost wraps a public POST handler with ParseForm → checkCSRF.
// The handler receives (w, r) with the form already parsed and CSRF verified.
func csrfPost(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if !checkCSRF(w, r) {
			return
		}
		next(w, r)
	}
}