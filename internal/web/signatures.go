package web

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"

	"petition/internal/store"
)

type reviewService interface {
	ListSignatures(f store.SignatureFilter) ([]store.SignatureRow, int, error)
	GetSignatureStats() (store.SignatureStats, error)
	GetSignatureDetail(sigID int64) (*store.FullSignatureDetail, error)
	ExportSignatures(actor string) ([]store.SignatureRow, error)
}

type signaturesPageData struct {
	AdminEmail   string
	CSRFToken    string
	BypassActive bool
	Stats        store.SignatureStats
	Rows         []store.SignatureRow
	Total        int
	Page         int
	PrevPage     int
	NextPage     int
	PerPage      int
	TotalPages   int
	Filter       store.SignatureFilter
}

type signatureDetailData struct {
	AdminEmail   string
	CSRFToken    string
	BypassActive bool
	Detail       *store.FullSignatureDetail
}

func (h *Handler) registerSignatureRoutes() {
	h.mux.HandleFunc("GET /admin/signatures", h.adminSignatureList)
	h.mux.HandleFunc("GET /admin/signatures/export.csv", h.adminSignatureExport)
	h.mux.HandleFunc("GET /admin/signatures/{id}", h.adminSignatureDetail)
}

func (h *Handler) adminSignatureList(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}

	f := store.SignatureFilter{
		Status:             r.URL.Query().Get("status"),
		VerificationMethod: r.URL.Query().Get("verification_method"),
		Search:             r.URL.Query().Get("q"),
		PublishQueue:       r.URL.Query().Get("publish_queue") == "1",
		PerPage:            20,
	}
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		f.Page = p
	}

	rows, total, err := h.review.ListSignatures(f)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	stats, err := h.review.GetSignatureStats()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	totalPages := (total + f.PerPage - 1) / f.PerPage
	if totalPages < 1 {
		totalPages = 1
	}
	page := f.Page
	if page < 1 {
		page = 1
	}

	prevPage := page - 1
	nextPage := page + 1
	if nextPage > totalPages {
		nextPage = 0
	}

	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_signatures.html", signaturesPageData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		Stats:        stats,
		Rows:         rows,
		Total:        total,
		Page:         page,
		PrevPage:     prevPage,
		NextPage:     nextPage,
		PerPage:      f.PerPage,
		TotalPages:   totalPages,
		Filter:       f,
	})
}

func (h *Handler) adminSignatureDetail(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}

	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	detail, err := h.review.GetSignatureDetail(id)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if detail == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_signature_detail.html", signatureDetailData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		Detail:       detail,
	})
}

func (h *Handler) adminSignatureExport(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}

	rows, err := h.review.ExportSignatures(adminEmail)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="signatures.csv"`)

	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"id", "name", "email", "country", "profession", "comment",
		"publish_consent", "published", "status", "verification_method", "created_at",
	}); err != nil {
		return
	}
	for _, sig := range rows {
		publishConsent := "0"
		if sig.PublishConsent {
			publishConsent = "1"
		}
		published := "0"
		if sig.Published {
			published = "1"
		}
		if err := cw.Write([]string{
			fmt.Sprintf("%d", sig.ID),
			sig.Name,
			sig.Email,
			sig.Country,
			sig.Profession,
			sig.Comment,
			publishConsent,
			published,
			sig.Status,
			sig.VerificationMethod,
			sig.CreatedAt.Format("2006-01-02T15:04:05Z"),
		}); err != nil {
			return
		}
	}
	cw.Flush()
}

func (h *Handler) renderTemplate(w http.ResponseWriter, name string, data interface{}) {
	var buf bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, fmt.Sprintf("template error: %v", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes()) //nolint:errcheck
}
