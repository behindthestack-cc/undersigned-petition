package web

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

type uploadResponse struct {
	Path string `json:"path"`
}

func (h *Handler) registerUploadRoutes() {
	h.mux.HandleFunc("POST /admin/uploads", h.adminPost(h.adminUpload))
}

func (h *Handler) adminUpload(w http.ResponseWriter, r *http.Request, adminEmail string) {
	if h.uploadDir == "" {
		http.Error(w, "uploads not configured", http.StatusInternalServerError)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)

	if err := r.ParseMultipartForm(10 << 20); err != nil {
		if strings.Contains(err.Error(), "http: request body too large") {
			http.Error(w, "file too large: maximum 10MB", http.StatusUnprocessableEntity)
			return
		}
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

	if len(bytes) == 0 {
		http.Error(w, "file is empty", http.StatusUnprocessableEntity)
		return
	}

	sniffed := http.DetectContentType(bytes)
	ext, ok := allowedImageTypes[sniffed]
	if !ok {
		http.Error(w, "unsupported file type: only JPEG, PNG, WebP, and GIF are allowed ("+sniffed+" detected)", http.StatusUnprocessableEntity)
		return
	}

	hash := fmt.Sprintf("%x", sha256.Sum256(bytes))
	filename := hash + ext
	dst := filepath.Join(h.uploadDir, filename)

	if err := os.MkdirAll(h.uploadDir, 0755); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if _, err := os.Stat(dst); os.IsNotExist(err) {
		f, err := os.Create(dst)
		if err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		defer f.Close()
		if _, err := f.Write(bytes); err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(uploadResponse{
		Path: "/uploads/" + filename,
	})
}
