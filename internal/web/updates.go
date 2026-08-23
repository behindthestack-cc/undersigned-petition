package web

import (
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"petition/internal/domain"
	"petition/internal/store"
	"petition/internal/web/i18n"
)

type adminArticlesData struct {
	i18n.Loc
	AdminEmail     string
	CSRFToken      string
	BypassActive   bool
	ActiveAdminNav string
	Articles       []store.Article
	DefaultLocale  string
}

type adminArticleEditData struct {
	i18n.Loc
	AdminEmail         string
	CSRFToken          string
	BypassActive       bool
	ActiveAdminNav     string
	Article            *store.Article
	Saved              bool
	UnpublishedChanges bool
	DefaultLocale      string

	// PROTOTYPE (issue #144, throwaway): ?variant= gates the block-editor
	// variants onto this same route. Zero values everywhere else.
	Variant     string
	VariantName string
	PrevVariant string
	NextVariant string
	Narrow      bool
	Frame       bool
	SelfPath    string
}

type newsArticleView struct {
	store.Article
	Excerpt string
}

type publicNewsData struct {
	i18n.Loc
	AdminEmail    string
	AdminPage     bool
	ActiveNav     string
	Articles      []newsArticleView
	Total         int
	Page          int
	PrevPage      int
	NextPage      int
	TotalPages    int
	SiteURL       string
	BypassActive  bool
	CanonicalPath string
}

type publicArticleData struct {
	i18n.Loc
	AdminEmail      string
	AdminPage       bool
	ActiveNav       string
	Article         *store.Article
	Body            template.HTML
	SiteURL         string
	MetaDescription string
	BypassActive    bool
	ShowUpdatedDate bool
	CanonicalPath   string
}

func (h *Handler) registerArticleRoutes() {
	// Admin routes
	h.mux.HandleFunc("GET /admin/articles", h.adminArticleList)
	h.mux.HandleFunc("GET /admin/articles/new", h.adminArticleNew)
	h.mux.HandleFunc("POST /admin/articles", h.adminPost(h.adminArticleCreate))
	h.mux.HandleFunc("GET /admin/articles/{id}/edit", h.adminArticleEdit)
	h.mux.HandleFunc("POST /admin/articles/{id}", h.adminPost(h.adminArticleSave))
	h.mux.HandleFunc("POST /admin/articles/{id}/publish", h.adminPost(h.adminArticlePublish))
	h.mux.HandleFunc("POST /admin/articles/{id}/discard", h.adminPost(h.adminArticleDiscard))
	h.mux.HandleFunc("POST /admin/articles/{id}/image", h.adminArticleImage)
	// Public routes
	h.mux.HandleFunc("GET /news", h.publicNewsIndex)
	h.mux.HandleFunc("GET /news/{slug}", h.publicArticleDetail)
}

// PROTOTYPE (issue #144, throwaway): the block-editor variants and how the
// floating switcher cycles between them.
var (
	protoVariantNames = map[string]string{"A": "Flow", "B": "Outline", "C": "Cards"}
	protoVariantCycle = map[string][2]string{
		"A": {"C", "B"},
		"B": {"A", "C"},
		"C": {"B", "A"},
	}
)

// renderBlockEditorPrototype serves a block-editor variant when ?variant=A|B|C
// is present, and reports whether it wrote the response.
//
// PROTOTYPE (issue #144, throwaway). Dev-mode only so a stray merge cannot ship
// it, but an out-of-dev-mode request says so loudly rather than falling back to
// the real editor -- a silent fallback just looks like the prototype is broken.
func (h *Handler) renderBlockEditorPrototype(w http.ResponseWriter, r *http.Request, data adminArticleEditData, selfPath string) bool {
	v := r.URL.Query().Get("variant")
	if _, known := protoVariantNames[v]; !known {
		return false
	}
	if !h.devMode {
		http.Error(w, "The block-editor prototype (issue #144) is dev-mode only.\n"+
			"Restart the server with APP_ENV=development, e.g. `make proto`.", http.StatusNotFound)
		return true
	}

	data.Variant = v
	data.VariantName = protoVariantNames[v]
	data.PrevVariant = protoVariantCycle[v][0]
	data.NextVariant = protoVariantCycle[v][1]
	data.Narrow = r.URL.Query().Get("narrow") == "1"
	data.Frame = r.URL.Query().Get("frame") == "1"
	data.SelfPath = selfPath
	h.renderTemplate(w, "admin_article_edit_blocks_prototype.html", data)
	return true
}

// --- Admin handlers ---

func (h *Handler) adminArticleList(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	loc := h.adminLoc(r)
	articles, err := h.articles.ListAll()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_articles.html", adminArticlesData{
		Loc:            loc,
		AdminEmail:     adminEmail,
		CSRFToken:      csrfToken,
		BypassActive:   h.bypassActive(),
		Articles:       articles,
		ActiveAdminNav: "articles",
		DefaultLocale:  i18n.DefaultLocale().Code,
	})
}

func (h *Handler) adminArticleNew(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	loc := h.adminLoc(r)
	csrfToken := h.ensureCSRFCookie(w, r)
	data := adminArticleEditData{
		Loc:            loc,
		AdminEmail:     adminEmail,
		CSRFToken:      csrfToken,
		BypassActive:   h.bypassActive(),
		ActiveAdminNav: "articles",
		DefaultLocale:  i18n.DefaultLocale().Code,
	}

	if h.renderBlockEditorPrototype(w, r, data, "/admin/articles/new") {
		return
	}

	h.renderTemplate(w, "admin_article_edit.html", data)
}

func (h *Handler) adminArticleCreate(w http.ResponseWriter, r *http.Request, adminEmail string) {
	title := r.FormValue("title")
	body := r.FormValue("body")
	if errMsg, code := h.validateArticleForm(title, body); code != 0 {
		http.Error(w, errMsg, code)
		return
	}

	id, err := h.articles.Create(title, body, adminEmail)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if _, _, err := r.FormFile("image"); err == nil {
		if saveErr := h.saveArticleImage(r, id); saveErr != nil {
			log.Printf("article %d image save failed (best-effort): %v", id, saveErr)
		}
	}

	http.Redirect(w, r, "/admin/articles/"+strconv.FormatInt(id, 10)+"/edit", http.StatusSeeOther)
}

func (h *Handler) adminArticleEdit(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	loc := h.adminLoc(r)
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
	data := adminArticleEditData{
		Loc:                loc,
		AdminEmail:         adminEmail,
		CSRFToken:          csrfToken,
		BypassActive:       h.bypassActive(),
		Article:            a,
		UnpublishedChanges: a.HasUnpublishedChanges(),
		ActiveAdminNav:     "articles",
		DefaultLocale:      i18n.DefaultLocale().Code,
	}

	if h.renderBlockEditorPrototype(w, r, data, "/admin/articles/"+strconv.FormatInt(id, 10)+"/edit") {
		return
	}

	h.renderTemplate(w, "admin_article_edit.html", data)
}

func (h *Handler) adminArticleSave(w http.ResponseWriter, r *http.Request, adminEmail string) {
	loc := h.adminLoc(r)
	id, ok2 := parseArticleID(w, r)
	if !ok2 {
		return
	}

	title := r.FormValue("title")
	body := r.FormValue("body")
	if errMsg, code := h.validateArticleForm(title, body); code != 0 {
		http.Error(w, errMsg, code)
		return
	}

	if err := h.articles.Edit(id, title, body, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	a, _ := h.articles.GetByID(id)
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_article_edit.html", adminArticleEditData{
		Loc:                loc,
		AdminEmail:         adminEmail,
		CSRFToken:          csrfToken,
		BypassActive:       h.bypassActive(),
		Article:            a,
		Saved:              true,
		UnpublishedChanges: a.HasUnpublishedChanges(),
		ActiveAdminNav:     "articles",
		DefaultLocale:      i18n.DefaultLocale().Code,
	})
}

func (h *Handler) adminArticlePublish(w http.ResponseWriter, r *http.Request, adminEmail string) {
	id, ok2 := parseArticleID(w, r)
	if !ok2 {
		return
	}

	title := r.FormValue("title")
	body := r.FormValue("body")
	if errMsg, code := h.validateArticleForm(title, body); code != 0 {
		http.Error(w, errMsg, code)
		return
	}

	if err := h.articles.Edit(id, title, body, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if err := h.articles.Publish(id, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/articles/"+strconv.FormatInt(id, 10)+"/edit", http.StatusSeeOther)
}

func (h *Handler) adminArticleDiscard(w http.ResponseWriter, r *http.Request, adminEmail string) {
	id, ok2 := parseArticleID(w, r)
	if !ok2 {
		return
	}

	if err := h.articles.Discard(id, adminEmail); err != nil {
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

	id, ok2 := parseArticleID(w, r)
	if !ok2 {
		return
	}

	title := r.FormValue("title")
	body := r.FormValue("body")
	if errMsg, code := h.validateArticleForm(title, body); code != 0 {
		http.Error(w, errMsg, code)
		return
	}

	if err := h.articles.Edit(id, title, body, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if _, _, err := r.FormFile("image"); err != nil {
		http.Error(w, "image file required", http.StatusUnprocessableEntity)
		return
	}

	if err := h.saveArticleImage(r, id); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/articles/"+strconv.FormatInt(id, 10)+"/edit", http.StatusSeeOther)
}

func (h *Handler) saveArticleImage(r *http.Request, id int64) error {
	file, header, err := r.FormFile("image")
	if err != nil {
		return err
	}
	defer file.Close()

	if h.uploadDir == "" {
		return os.ErrNotExist
	}
	if err := os.MkdirAll(h.uploadDir, 0755); err != nil {
		return err
	}

	ext := filepath.Ext(header.Filename)
	filename := strconv.FormatInt(id, 10) + ext
	dst := filepath.Join(h.uploadDir, filename)
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(f, file); err != nil {
		return err
	}

	imagePath := "/uploads/" + filename
	return h.articles.SetImagePath(id, imagePath)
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
	data := publicNewsData{
		Loc:           h.loc(r),
		ActiveNav:     "news",
		Articles:      views,
		Total:         total,
		Page:          pg.Page,
		PrevPage:      pg.PrevPage,
		NextPage:      pg.NextPage,
		TotalPages:    pg.TotalPages,
		SiteURL:       h.siteURL,
		CanonicalPath: "/news",
	}
	h.renderBoostedOrFull(w, r, "public_news.html", data)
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
	h.renderBoostedOrFull(w, r, "public_article.html", publicArticleData{
		Loc:             h.loc(r),
		ActiveNav:       "news",
		Article:         a,
		Body:            template.HTML(a.Body),
		SiteURL:         h.siteURL,
		MetaDescription: truncateStr(stripHTMLTags(a.Body), 160),
		ShowUpdatedDate: a.ShowUpdatedDate(),
		CanonicalPath:   "/news/" + slug,
	})
}

// --- helpers ---

func (h *Handler) validateArticleForm(title, body string) (errMsg string, code int) {
	if title == "" {
		return "title is required", http.StatusUnprocessableEntity
	}
	if !domain.BodyHasVisibleText(body) {
		return "body must have visible text", http.StatusUnprocessableEntity
	}
	return "", 0
}

func parseArticleID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return 0, false
	}
	return id, true
}
