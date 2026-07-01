package web

import (
	"html/template"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"petition/internal/store"
)

type updateService interface {
	Create(title, body, actor string) (int64, error)
	Edit(id int64, title, body, actor string) error
	Publish(id int64, actor string) error
	GetBySlug(slug string) (*store.Update, error)
	GetByID(id int64) (*store.Update, error)
	ListPublic(page, perPage int) ([]store.Update, int, error)
	ListAll() ([]store.Update, error)
	SetImagePath(id int64, imagePath string) error
}

type adminUpdatesData struct {
	AdminEmail   string
	CSRFToken    string
	BypassActive bool
	Updates      []store.Update
}

type adminUpdateEditData struct {
	AdminEmail   string
	CSRFToken    string
	BypassActive bool
	Update       *store.Update
	Saved        bool
}

type publicUpdatesData struct {
	AdminEmail   string
	Updates      []store.Update
	Total        int
	Page         int
	PrevPage     int
	NextPage     int
	TotalPages   int
	SiteURL      string
	BypassActive bool
}

type publicUpdateData struct {
	AdminEmail      string
	Update          *store.Update
	Body            template.HTML
	SiteURL         string
	MetaDescription string
	BypassActive    bool
}

func (h *Handler) registerUpdateRoutes() {
	// Admin routes
	h.mux.HandleFunc("GET /admin/updates", h.adminUpdateList)
	h.mux.HandleFunc("GET /admin/updates/new", h.adminUpdateNew)
	h.mux.HandleFunc("POST /admin/updates", h.adminUpdateCreate)
	h.mux.HandleFunc("GET /admin/updates/{id}/edit", h.adminUpdateEdit)
	h.mux.HandleFunc("POST /admin/updates/{id}", h.adminUpdateSave)
	h.mux.HandleFunc("POST /admin/updates/{id}/publish", h.adminUpdatePublish)
	h.mux.HandleFunc("POST /admin/updates/{id}/image", h.adminUpdateImage)
	// Public routes
	h.mux.HandleFunc("GET /updates", h.publicUpdateIndex)
	h.mux.HandleFunc("GET /updates/{slug}", h.publicUpdateDetail)
}

// --- Admin handlers ---

func (h *Handler) adminUpdateList(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	updates, err := h.updates.ListAll()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_updates.html", adminUpdatesData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		Updates:      updates,
	})
}

func (h *Handler) adminUpdateNew(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_update_edit.html", adminUpdateEditData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
	})
}

func (h *Handler) adminUpdateCreate(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !h.checkCSRF(w, r) {
		return
	}

	title := r.FormValue("title")
	body := r.FormValue("body")
	if title == "" {
		http.Error(w, "title is required", http.StatusUnprocessableEntity)
		return
	}

	id, err := h.updates.Create(title, body, adminEmail)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/updates/"+strconv.FormatInt(id, 10)+"/edit", http.StatusSeeOther)
}

func (h *Handler) adminUpdateEdit(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	id, ok2 := parseUpdateID(w, r)
	if !ok2 {
		return
	}

	u, err := h.updates.GetByID(id)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if u == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_update_edit.html", adminUpdateEditData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		Update:       u,
	})
}

func (h *Handler) adminUpdateSave(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !h.checkCSRF(w, r) {
		return
	}
	id, ok2 := parseUpdateID(w, r)
	if !ok2 {
		return
	}

	title := r.FormValue("title")
	body := r.FormValue("body")
	if title == "" {
		http.Error(w, "title is required", http.StatusUnprocessableEntity)
		return
	}

	if err := h.updates.Edit(id, title, body, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	u, _ := h.updates.GetByID(id)
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_update_edit.html", adminUpdateEditData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		Update:       u,
		Saved:        true,
	})
}

func (h *Handler) adminUpdatePublish(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !h.checkCSRF(w, r) {
		return
	}
	id, ok2 := parseUpdateID(w, r)
	if !ok2 {
		return
	}

	if err := h.updates.Publish(id, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/updates/"+strconv.FormatInt(id, 10)+"/edit", http.StatusSeeOther)
}

func (h *Handler) adminUpdateImage(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(10 << 20); err != nil { // 10 MB limit
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	formToken := r.FormValue("csrf_token")
	cookie, err := r.Cookie("csrf_token")
	if err != nil || cookie.Value == "" || cookie.Value != formToken {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return
	}

	_ = adminEmail // actor for audit log (image upload not audit-logged separately)

	id, ok2 := parseUpdateID(w, r)
	if !ok2 {
		return
	}

	file, header, err := r.FormFile("image")
	if err != nil {
		http.Error(w, "image file required", http.StatusUnprocessableEntity)
		return
	}
	defer file.Close()

	if h.uploadDir == "" {
		http.Error(w, "uploads not configured", http.StatusInternalServerError)
		return
	}
	if err := os.MkdirAll(h.uploadDir, 0755); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	ext := filepath.Ext(header.Filename)
	filename := strconv.FormatInt(id, 10) + ext
	dst := filepath.Join(h.uploadDir, filename)
	f, err := os.Create(dst)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	if _, err := io.Copy(f, file); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	imagePath := "/uploads/" + filename
	if err := h.updates.SetImagePath(id, imagePath); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/updates/"+strconv.FormatInt(id, 10)+"/edit", http.StatusSeeOther)
}

// --- Public handlers ---

func (h *Handler) publicUpdateIndex(w http.ResponseWriter, r *http.Request) {
	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	const perPage = 10
	updates, total, err := h.updates.ListPublic(page, perPage)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	totalPages := (total + perPage - 1) / perPage
	if totalPages < 1 {
		totalPages = 1
	}
	prevPage := page - 1
	nextPage := page + 1
	if nextPage > totalPages {
		nextPage = 0
	}
	h.renderTemplate(w, "public_updates.html", publicUpdatesData{
		Updates:    updates,
		Total:      total,
		Page:       page,
		PrevPage:   prevPage,
		NextPage:   nextPage,
		TotalPages: totalPages,
		SiteURL:    h.siteURL,
	})
}

func (h *Handler) publicUpdateDetail(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if slug == "" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	u, err := h.updates.GetBySlug(slug)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if u == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	h.renderTemplate(w, "public_update.html", publicUpdateData{
		Update:          u,
		Body:            template.HTML(u.Body), // safe: sanitized on save
		SiteURL:         h.siteURL,
		MetaDescription: truncateStr(stripHTMLTags(u.Body), 160),
	})
}

// --- helpers ---

func parseUpdateID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return 0, false
	}
	return id, true
}

// checkCSRF validates the CSRF token from the form against the cookie.
func (h *Handler) checkCSRF(w http.ResponseWriter, r *http.Request) bool {
	formToken := r.FormValue("csrf_token")
	cookie, err := r.Cookie("csrf_token")
	if err != nil || cookie.Value == "" || cookie.Value != formToken {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return false
	}
	return true
}
