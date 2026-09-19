package web

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"petition/internal/blocks"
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
	ReadOnly           bool
	DefaultLocale      string
	Rev                int
	LastHash           string
	DocumentJSON       string
}

type newsArticleView struct {
	store.Article
	Excerpt       string
	LanguageLabel string
}

type publicNewsData struct {
	i18n.Loc
	AdminEmail      string
	AdminPage       bool
	ActiveNav       string
	Articles        []newsArticleView
	Total           int
	Page            int
	PrevPage        int
	NextPage        int
	TotalPages      int
	SiteURL         string
	BypassActive    bool
	CanonicalPath   string
	HrefLangLocales []i18n.Locale
	CanonicalLocale string
	XDefaultLocale  string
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
	HrefLangLocales []i18n.Locale
	CanonicalLocale string
	XDefaultLocale  string
	ResolvedLocale  string
	ResolvedEndonym string
	Stale           bool
}

func (h *Handler) registerArticleRoutes() {
	// Admin routes
	h.mux.HandleFunc("GET /admin/articles", h.adminArticleList)
	h.mux.HandleFunc("GET /admin/articles/new", h.adminArticleNew)
	h.mux.HandleFunc("POST /admin/articles", h.adminPost(h.adminArticleCreate))
	h.mux.HandleFunc("POST /admin/articles/autosave", h.adminJSON(h.adminArticleAutosaveCreate))
	h.mux.HandleFunc("GET /admin/articles/{id}/edit", h.adminArticleEdit)
	h.mux.HandleFunc("POST /admin/articles/{id}", h.adminPost(h.adminArticleSave))
	h.mux.HandleFunc("POST /admin/articles/{id}/publish", h.adminPost(h.adminArticlePublish))
	h.mux.HandleFunc("POST /admin/articles/{id}/discard", h.adminPost(h.adminArticleDiscard))
	h.mux.HandleFunc("POST /admin/articles/{id}/image", h.adminArticleImage)
	h.mux.HandleFunc("POST /admin/articles/{id}/autosave", h.adminJSON(h.adminArticleAutosaveEdit))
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
	h.renderTemplate(w, "admin_article_edit.html", adminArticleEditData{
		Loc:            loc,
		AdminEmail:     adminEmail,
		CSRFToken:      csrfToken,
		BypassActive:   h.bypassActive(),
		ActiveAdminNav: "articles",
		DefaultLocale:  i18n.DefaultLocale().Code,
	})
}

func (h *Handler) adminArticleCreate(w http.ResponseWriter, r *http.Request, adminEmail string) {
	title := r.FormValue("title")
	body := r.FormValue("body")
	if errMsg, code := h.validateArticleForm(title, body); code != 0 {
		http.Error(w, errMsg, code)
		return
	}

	doc := formBodyToDocument(title, body)
	id, err := h.articles.Create(doc, adminEmail)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if _, _, err := r.FormFile("image"); err == nil {
		if saveErr := h.saveArticleImage(w, r, id); saveErr != nil {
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

	revInfo, _ := h.articles.GetContentDocumentRev(id)
	var rev int
	var lastHash string
	if revInfo != nil {
		rev = revInfo.Rev
		lastHash = revInfo.Hash
	}

	// Detect if the document schema is newer than this build supports
	readOnly := false
	if a.DocumentJSON != "" {
		var docRaw struct {
			Schema int `json:"schema"`
		}
		if err := json.Unmarshal([]byte(a.DocumentJSON), &docRaw); err == nil {
			readOnly = !blocks.SchemaSupportedInt(docRaw.Schema)
		}
	}

	h.renderTemplate(w, "admin_article_edit.html", adminArticleEditData{
		Loc:                loc,
		AdminEmail:         adminEmail,
		CSRFToken:          csrfToken,
		BypassActive:       h.bypassActive(),
		Article:            a,
		UnpublishedChanges: a.HasUnpublishedChanges(),
		ReadOnly:           readOnly,
		ActiveAdminNav:     "articles",
		DefaultLocale:      i18n.DefaultLocale().Code,
		Rev:                rev,
		LastHash:           lastHash,
		DocumentJSON:       a.DocumentJSON,
	})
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

	doc := formBodyToDocument(title, body)
	if err := h.articles.Edit(id, doc, adminEmail); err != nil {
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
		DocumentJSON:       a.DocumentJSON,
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

	doc := formBodyToDocument(title, body)
	if err := blocks.ValidatePublish(doc); err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err := h.articles.Edit(id, doc, adminEmail); err != nil {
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

	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)

	contentType := r.Header.Get("Content-Type")
	var parseErr error
	if strings.HasPrefix(contentType, "multipart/form-data") {
		parseErr = r.ParseMultipartForm(10 << 20)
	} else {
		parseErr = r.ParseForm()
	}
	if parseErr != nil {
		if strings.Contains(parseErr.Error(), "http: request body too large") {
			http.Error(w, "file too large: maximum 10MB", http.StatusUnprocessableEntity)
			return
		}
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

	doc := formBodyToDocument(title, body)
	if err := h.articles.Edit(id, doc, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if err := h.saveArticleImage(w, r, id); err != nil {
		if strings.Contains(err.Error(), "unsupported") ||
			strings.Contains(err.Error(), "file is empty") ||
			strings.Contains(err.Error(), "file too large") {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/articles/"+strconv.FormatInt(id, 10)+"/edit", http.StatusSeeOther)
}

func (h *Handler) saveArticleImage(w http.ResponseWriter, r *http.Request, id int64) error {
	file, _, err := r.FormFile("image")
	if err != nil {
		if err == http.ErrMissingFile {
			return fmt.Errorf("image file required")
		}
		return err
	}
	defer file.Close()

	if h.uploadDir == "" {
		return os.ErrNotExist
	}

	bytes, err := io.ReadAll(file)
	if err != nil {
		return err
	}

	if len(bytes) == 0 {
		return fmt.Errorf("file is empty")
	}

	sniffed := http.DetectContentType(bytes)
	ext, ok := allowedImageTypes[sniffed]
	if !ok {
		return fmt.Errorf("unsupported file type: only JPEG, PNG, WebP, and GIF are allowed (%s detected)", sniffed)
	}

	hash := fmt.Sprintf("%x", sha256.Sum256(bytes))
	filename := hash + ext
	dst := filepath.Join(h.uploadDir, filename)

	if err := os.MkdirAll(h.uploadDir, 0755); err != nil {
		return err
	}

	if _, err := os.Stat(dst); os.IsNotExist(err) {
		f, err := os.Create(dst)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err := f.Write(bytes); err != nil {
			return err
		}
	}

	imagePath := "/uploads/" + filename
	return h.articles.SetImagePath(id, imagePath)
}

// normalisedChain reads the fallback chain from settings, normalises it,
// and returns the ordered list of locale codes. Never returns empty.
func (h *Handler) normalisedChain() []string {
	raw, err := h.settings.GetRawChain()
	if err != nil {
		return i18n.RegistryCodes()
	}
	return i18n.NormaliseFallbackChain(raw)
}

// --- Public handlers ---

func (h *Handler) publicNewsIndex(w http.ResponseWriter, r *http.Request) {
	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	const perPage = 10
	requestedLocale := i18n.FromContext(r.Context()).Code
	chain := h.normalisedChain()
	articles, total, err := h.articles.ListPublic(page, perPage, requestedLocale, chain)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	pg := paginate(total, page, perPage)
	views := make([]newsArticleView, len(articles))
	for i, a := range articles {
		var langLabel string
		if a.ResolvedLocale != "" && a.ResolvedLocale != requestedLocale {
			if loc, ok := i18n.Lookup(a.ResolvedLocale); ok {
				langLabel = loc.Endonym
			}
		}
		views[i] = newsArticleView{
			Article:       a,
			Excerpt:       truncateStr(blocks.PlainText(a.Body), 160),
			LanguageLabel: langLabel,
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
	requestedLocale := i18n.FromContext(r.Context()).Code
	chain := h.normalisedChain()
	a, err := h.articles.GetBySlug(slug, requestedLocale, chain)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if a == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	availCodes, err := h.articles.AvailableLocales(a.ID)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	var hrefLangLocales []i18n.Locale
	for _, code := range availCodes {
		if l, ok := i18n.Lookup(code); ok {
			hrefLangLocales = append(hrefLangLocales, l)
		}
	}

	canonicalLocale := requestedLocale
	if a.ResolvedLocale != "" && a.ResolvedLocale != requestedLocale {
		canonicalLocale = a.ResolvedLocale
	}

	xDefaultLocale := i18n.DefaultLocale().Code
	if !localeInList(xDefaultLocale, availCodes) {
		if m := firstChainMatch(chain, availCodes); m != "" {
			xDefaultLocale = m
		}
	}

	var resolvedEndonym string
	if loc, ok := i18n.Lookup(a.ResolvedLocale); ok {
		resolvedEndonym = loc.Endonym
	}
	h.renderBoostedOrFull(w, r, "public_article.html", publicArticleData{
		Loc:             h.loc(r),
		ActiveNav:       "news",
		Article:         a,
		Body:            template.HTML(a.Body),
		SiteURL:         h.siteURL,
		MetaDescription: truncateStr(blocks.PlainText(a.Body), 160),
		ShowUpdatedDate: a.ShowUpdatedDate(),
		CanonicalPath:   "/news/" + slug,
		HrefLangLocales: hrefLangLocales,
		CanonicalLocale: canonicalLocale,
		XDefaultLocale:  xDefaultLocale,
		ResolvedLocale:  a.ResolvedLocale,
		ResolvedEndonym: resolvedEndonym,
		Stale:           a.Stale,
	})
}

// formBodyToDocument converts a form body value to a blocks.Document.
// If body is JSON (starts with '{'), it is unmarshalled directly
// (the title inside the document is authoritative). Otherwise it is
// treated as HTML body text passed alongside the form title field.
func formBodyToDocument(title, body string) *blocks.Document {
	if len(body) > 0 && body[0] == '{' {
		var doc blocks.Document
		if err := json.Unmarshal([]byte(body), &doc); err == nil {
			return &doc
		}
	}
	return blocks.ArticleBodyToDocument(title, body)
}

// --- helpers ---

func (h *Handler) validateArticleForm(title, body string) (errMsg string, code int) {
	if title == "" {
		return "title is required", http.StatusUnprocessableEntity
	}

	canonical := blocks.CanonicalizeHTML(body)
	if strings.TrimSpace(blocks.PlainText(canonical)) == "" {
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

// localeInList reports whether code is present in codes.
func localeInList(code string, codes []string) bool {
	for _, c := range codes {
		if c == code {
			return true
		}
	}
	return false
}

// firstChainMatch walks chain in order and returns the first entry present in
// availCodes. Returns empty string when nothing matches.
func firstChainMatch(chain, availCodes []string) string {
	for _, c := range chain {
		if localeInList(c, availCodes) {
			return c
		}
	}
	return ""
}
