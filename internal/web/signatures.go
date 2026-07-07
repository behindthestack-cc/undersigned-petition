package web

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"

	"petition/internal/store"
	"petition/internal/web/i18n"
)

// sigRowData pairs a SignatureRow with the page's CSRF token so per-row
// action forms can include it without a separate lookup. Publishable and
// PublishReason are derived from SignatureRow fields via store.Publishable.
type sigRowData struct {
	store.SignatureRow
	CSRFToken     string
	DisplayStatus string
	Publishable   bool
	PublishReason string
	// Loc is needed so sig_action_buttons can render tooltip text via $.T.
	// Embedded at the row level so the row fragment (which has no outer Loc)
	// can use catalog keys for action-button tooltips.
	i18n.Loc
}

type signaturesPageData struct {
	i18n.Loc
	AdminEmail      string
	CSRFToken       string
	BypassActive    bool
	ActiveAdminNav  string
	Stats           store.SignatureStats
	Rows            []sigRowData
	Total           int
	Page            int
	PrevPage        int
	NextPage        int
	PerPage         int
	TotalPages      int
	Filter          store.SignatureFilter
	BulkPublished   int
	BulkSkipped     int
	BulkActionLabel string
}

type signatureDetailData struct {
	i18n.Loc
	AdminEmail          string
	CSRFToken           string
	BypassActive        bool
	ActiveAdminNav      string
	Detail              *store.FullSignatureDetail
	DetailDisplayStatus string
	DetailPublishable   bool
	DetailPublishReason string
}

func (h *Handler) registerSignatureRoutes() {
	h.mux.HandleFunc("GET /admin/signatures", h.adminSignatureList)
	h.mux.HandleFunc("GET /admin/signatures/export.csv", h.adminSignatureExport)
	h.mux.HandleFunc("GET /admin/signatures/{id}", h.adminSignatureDetail)
}

// assembleSignaturesPage builds signaturesPageData from a filter and CSRF token.
// Handler-owned fields (AdminEmail, BypassActive, ActiveAdminNav) must be overlaid by the caller.
func (h *Handler) assembleSignaturesPage(f store.SignatureFilter, csrfToken string, loc i18n.Loc) (signaturesPageData, error) {
	rows, total, err := h.review.ListSignatures(f)
	if err != nil {
		return signaturesPageData{}, err
	}
	stats, err := h.review.GetSignatureStats()
	if err != nil {
		return signaturesPageData{}, err
	}
	pg := paginate(total, f.Page, f.PerPage)
	sigRows := make([]sigRowData, len(rows))
	for i, row := range rows {
		ds := displayStatus(row.Status, row.RejectedAt)
		pub, reason := store.Publishable(row.PublishConsent, row.Status, row.RejectedAt)
		sigRows[i] = sigRowData{SignatureRow: row, CSRFToken: csrfToken, DisplayStatus: ds, Publishable: pub, PublishReason: string(reason), Loc: loc}
	}
	return signaturesPageData{
		Loc:        loc,
		CSRFToken:  csrfToken,
		Stats:      stats,
		Rows:       sigRows,
		Total:      total,
		Page:       pg.Page,
		PrevPage:   pg.PrevPage,
		NextPage:   pg.NextPage,
		PerPage:    pg.PerPage,
		TotalPages: pg.TotalPages,
		Filter:     f,
	}, nil
}

func (h *Handler) adminSignatureList(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	loc := h.adminLoc(r)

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

	csrfToken := h.ensureCSRFCookie(w, r)
	data, err := h.assembleSignaturesPage(f, csrfToken, loc)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	data.AdminEmail = adminEmail
	data.BypassActive = h.bypassActive()
	data.ActiveAdminNav = "signatures"

	if isFragmentRequest(r) {
		h.renderFragment(w, "admin_signatures.html", "sig_table_fragment", data)
		return
	}
	h.renderTemplate(w, "admin_signatures.html", data)
}

// displayStatus returns "rejected" when rejected_at is set, otherwise the lifecycle status.
func displayStatus(status string, rejectedAt sql.NullTime) string {
	if rejectedAt.Valid {
		return "rejected"
	}
	return status
}

func (h *Handler) adminSignatureDetail(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	loc := h.adminLoc(r)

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
	pub, reason := store.Publishable(detail.PublishConsent, detail.Status, detail.RejectedAt)
	detailData := signatureDetailData{
		Loc:                 loc,
		AdminEmail:          adminEmail,
		CSRFToken:           csrfToken,
		BypassActive:        h.bypassActive(),
		ActiveAdminNav:      "signatures",
		Detail:              detail,
		DetailDisplayStatus: displayStatus(detail.Status, detail.RejectedAt),
		DetailPublishable:   pub,
		DetailPublishReason: string(reason),
	}
	if isFragmentRequest(r) {
		h.renderFragment(w, "admin_signature_detail.html", "sig_detail_fragment", detailData)
		return
	}
	h.renderTemplate(w, "admin_signature_detail.html", detailData)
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
