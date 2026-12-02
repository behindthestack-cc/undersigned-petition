package web

import (
	"errors"
	"net/http"
	"strings"

	"petition/internal/uploads"
)

// checkCSRF compares the form csrf_token against the cookie csrf_token.
// Assumes the request body has already been parsed.
func checkCSRF(w http.ResponseWriter, r *http.Request) bool {
	formToken := r.FormValue("csrf_token")
	cookie, err := r.Cookie("csrf_token")
	if err != nil || cookie.Value == "" || cookie.Value != formToken {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return false
	}
	return true
}

// adminPost wraps an admin POST handler with requireAdmin → parse body → checkCSRF.
// If the request is multipart/form-data it calls ParseMultipartForm so the edit
// Save form (with enctype=multipart/form-data for optional image upload) works.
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
			var maxErr *http.MaxBytesError
			if errors.As(parseErr, &maxErr) || strings.Contains(parseErr.Error(), "http: request body too large") {
				http.Error(w, uploads.ErrTooLarge.Error(), http.StatusUnprocessableEntity)
				return
			}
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
