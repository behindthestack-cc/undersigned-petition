package web

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"

	"petition/internal/service"
)

//go:embed templates/*.html
var templateFS embed.FS

type petitionService interface {
	GetPublicView() (service.PublicView, error)
}

type Handler struct {
	mux  *http.ServeMux
	svc  petitionService
	tmpl *template.Template
}

func NewHandler(svc petitionService) *Handler {
	h := &Handler{
		mux:  http.NewServeMux(),
		svc:  svc,
		tmpl: template.Must(template.ParseFS(templateFS, "templates/*.html")),
	}
	h.mux.HandleFunc("GET /", h.publicPage)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) publicPage(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.GetPublicView()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	type pageData struct {
		Body           string
		ConfirmedCount int
	}

	var buf bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&buf, "public.html", pageData{
		Body:           view.Body,
		ConfirmedCount: view.ConfirmedCount,
	}); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes()) //nolint:errcheck
}
