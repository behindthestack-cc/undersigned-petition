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

type articleService interface {
	Create(title, body, actor string) (int64, error)
	Edit(id int64, title, body, actor string) error
	Publish(id int64, actor string) error
	GetBySlug(slug string) (*store.Article, error)
	GetByID(id int64) (*store.Article, error)
	ListPublic(page, perPage int) ([]store.Article, int, error)
	ListAll() ([]store.Article, error)
	SetImagePath(id int64, imagePath string) error
}

type adminArticlesData struct {
	AdminEmail   string
	CSRFToken    string
	BypassActive bool
	Articles     []store.Article
}

type adminArticleEditData struct {
	AdminEmail   string
	CSRFToken    string
	BypassActive bool
	Article      *store.Article
	Saved        bool
}

type newsArticleView struct {
	store.Article
	Excerpt string
}

type publicNewsData struct {
	AdminEmail   string
	AdminPage    bool
	ActiveNav    string
	Articles     []newsArticleView
	Total        int
	Page         int
	PrevPage     int
	NextPage     int
	TotalPages   int
	SiteURL      string
	BypassActive bool
}

type publicArticleData struct {
	AdminEmail      string
	AdminPage       bool
	ActiveNav       string
	Article         *store.Article
	Body            template.HTML
	SiteURL         string
	MetaDescription string
	BypassActive    bool
}

func (h *Handler) registerArticleRoutes() {
	// Admin routes
	h.mux.HandleFunc("GET /admin/articles", h.adminArticleList)
	h.mux.HandleFunc("GET /admin/articles/new", h.adminArticleNew)
	h.mux.HandleFunc("POST /admin/articles", h.adminArticleCreate)
	h.mux.HandleFunc("GET /admin/articles/{id}/edit", h.adminArticleEdit)
	h.mux.HandleFunc("POST /admin/articles/{id}", h.adminArticleSave)
	h.mux.HandleFunc("POST /admin/articles/{id}/publish", h.adminArticlePublish)
	h.mux.HandleFunc("POST /admin/articles/{id}/image", h.adminArticleImage)
	// Public routes
	h.mux.HandleFunc("GET /news", h.publicNewsIndex)
	h.mux.HandleFunc("GET /news/{slug}", h.publicArticleDetail)
}

// --- Admin handlers ---

func (h *Handler) adminArticleList(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	articles, err := h.articles.ListAll()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_articles.html", adminArticlesData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		Articles:     articles,
	})
}

func (h *Handler) adminArticleNew(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_article_edit.html", adminArticleEditData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
	})
}

func (h *Handler) adminArticleCreate(w http.ResponseWriter, r *http.Request) {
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

	id, err := h.articles.Create(title, body, adminEmail)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/articles/"+strconv.FormatInt(id, 10)+"/edit", http.StatusSeeOther)
}

func (h *Handler) adminArticleEdit(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	id, ok2 := parseArticleID(w, r)
	if !ok2 {
		return
	}

	a, err := h.articles.GetByID(id)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if a == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_article_edit.html", adminArticleEditData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		Article:      a,
	})
}

func (h *Handler) adminArticleSave(w http.ResponseWriter, r *http.Request) {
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
	id, ok2 := parseArticleID(w, r)
	if !ok2 {
		return
	}

	title := r.FormValue("title")
	body := r.FormValue("body")
	if title == "" {
		http.Error(w, "title is required", http.StatusUnprocessableEntity)
		return
	}

	if err := h.articles.Edit(id, title, body, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	a, _ := h.articles.GetByID(id)
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_article_edit.html", adminArticleEditData{
		AdminEmail:   adminEmail,
		CSRFToken:    csrfToken,
		BypassActive: h.bypassActive(),
		Article:      a,
		Saved:        true,
	})
}

func (h *Handler) adminArticlePublish(w http.ResponseWriter, r *http.Request) {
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
	id, ok2 := parseArticleID(w, r)
	if !ok2 {
		return
	}

	if err := h.articles.Publish(id, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/articles/"+strconv.FormatInt(id, 10)+"/edit", http.StatusSeeOther)
}

func (h *Handler) adminArticleImage(w http.ResponseWriter, r *http.Request) {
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

	id, ok2 := parseArticleID(w, r)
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
	if err := h.articles.SetImagePath(id, imagePath); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/articles/"+strconv.FormatInt(id, 10)+"/edit", http.StatusSeeOther)
}

// --- Public handlers ---

func (h *Handler) publicNewsIndex(w http.ResponseWriter, r *http.Request) {
	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	const perPage = 10
	articles, total, err := h.articles.ListPublic(page, perPage)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	pg := paginate(total, page, perPage)
	views := make([]newsArticleView, len(articles))
	for i, a := range articles {
		views[i] = newsArticleView{
			Article: a,
			Excerpt: truncateStr(stripHTMLTags(a.Body), 160),
		}
	}
	h.renderTemplate(w, "public_news.html", publicNewsData{
		ActiveNav:  "news",
		Articles:   views,
		Total:      total,
		Page:       pg.Page,
		PrevPage:   pg.PrevPage,
		NextPage:   pg.NextPage,
		TotalPages: pg.TotalPages,
		SiteURL:    h.siteURL,
	})
}

func (h *Handler) publicArticleDetail(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if slug == "" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	a, err := h.articles.GetBySlug(slug)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if a == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	h.renderTemplate(w, "public_article.html", publicArticleData{
		ActiveNav:       "news",
		Article:         a,
		Body:            template.HTML(a.Body), // safe: sanitized on save
		SiteURL:         h.siteURL,
		MetaDescription: truncateStr(stripHTMLTags(a.Body), 160),
	})
}

// --- helpers ---

func parseArticleID(w http.ResponseWriter, r *http.Request) (int64, bool) {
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
