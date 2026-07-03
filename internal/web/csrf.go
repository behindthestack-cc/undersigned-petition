package web

import (
	"net/http"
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

// adminPost wraps an admin POST handler with requireAdmin → ParseForm → checkCSRF.
// The handler receives the validated actor email.
func (h *Handler) adminPost(next func(w http.ResponseWriter, r *http.Request, adminEmail string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		adminEmail, ok := h.requireAdmin(w, r)
		if !ok {
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if !checkCSRF(w, r) {
			return
		}
		next(w, r, adminEmail)
	}
}