package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"petition/internal/uploads"
)

type uploadResponse struct {
	Path string `json:"path"`
}

func (h *Handler) registerUploadRoutes() {
	h.mux.HandleFunc("POST /admin/uploads", uploads.LimitBody(h.adminPost(h.adminUpload)))
}

func (h *Handler) adminUpload(w http.ResponseWriter, r *http.Request, adminEmail string) {
	if h.uploads == nil {
		http.Error(w, "uploads not configured", http.StatusInternalServerError)
		return
	}

	// No-op after the decorator has already parsed a multipart body; it is
	// what makes a urlencoded body 400 bad request here.
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "file field is required", http.StatusUnprocessableEntity)
		return
	}
	defer file.Close()

	bytes, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, "failed to read file", http.StatusInternalServerError)
		return
	}

	imagePath, err := h.uploads.Store(bytes)
	if err != nil {
		var unsupported *uploads.UnsupportedTypeError
		switch {
		case errors.Is(err, uploads.ErrEmpty):
			http.Error(w, "file is empty", http.StatusUnprocessableEntity)
		case errors.As(err, &unsupported):
			http.Error(w, "unsupported file type: only JPEG, PNG, WebP, and GIF are allowed ("+unsupported.Detected+" detected)", http.StatusUnprocessableEntity)
		default:
			http.Error(w, "internal server error", http.StatusInternalServerError)
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(uploadResponse{
		Path: imagePath,
	})
}
