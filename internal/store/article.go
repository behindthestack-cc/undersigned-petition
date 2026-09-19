package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"petition/internal/blocks"
)

// ResolvedDocument is the result of resolving an Article's document locale
// against the requested locale and fallback chain.
type ResolvedDocument struct {
	Locale   string
	Document *blocks.Document
	Stale    bool
}

// resolveArticleDocument resolves the best document for the given article
// by walking requested locale then the fallback chain. Staleness is computed
// by comparing the winner's sidecar hashes against the source locale document.
func (s *PetitionStore) resolveArticleDocument(id int64, slug string, requestedLocale string, chain []string, stage string) (*ResolvedDocument, error) {
	placeholders := make([]string, len(chain))
	for i := range chain {
		placeholders[i] = "?"
	}

	var whereClause string
	var slugArg interface{}
	if slug != "" {
		whereClause = "a.slug = ? AND a.status = 'published'"
		slugArg = slug
	} else {
		whereClause = "a.id = ?"
		slugArg = id
	}

	placeholdersStr := strings.Join(placeholders, ",")
	stageArgs := []interface{}{stage}
	for _, loc := range chain {
		stageArgs = append(stageArgs, loc)
	}
	stageArgs = append(stageArgs, slugArg)

	query := fmt.Sprintf(`
		SELECT COALESCE(a.source_locale, 'en'), cd.locale, cd.document
		FROM articles a
		LEFT JOIN content_documents cd
		  ON cd.entity_type = 'article' AND cd.entity_id = a.id AND cd.stage = ? AND cd.locale IN (%s)
		WHERE %s`, placeholdersStr, whereClause)

	rows, err := s.db.Query(query, stageArgs...)
	if err != nil {
		return nil, fmt.Errorf("resolve article document: %w", err)
	}
	defer rows.Close()

	var sourceLocale string
	docsByLocale := make(map[string]*blocks.Document)
	for rows.Next() {
		var loc sql.NullString
		var docJSON sql.NullString
		if err := rows.Scan(&sourceLocale, &loc, &docJSON); err != nil {
			return nil, fmt.Errorf("scan resolved doc: %w", err)
		}
		if docJSON.Valid && loc.Valid {
			var doc blocks.Document
			if err := json.Unmarshal([]byte(docJSON.String), &doc); err != nil {
				return nil, fmt.Errorf("unmarshal resolved doc: %w", err)
			}
			docsByLocale[loc.String] = &doc
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate resolved docs: %w", err)
	}

	// Walk the order: requested locale first, then chain without requested
	order := make([]string, 0, len(chain)+1)
	order = append(order, requestedLocale)
	for _, loc := range chain {
		if loc != requestedLocale {
			order = append(order, loc)
		}
	}

	var winner *blocks.Document
	var winnerLocale string
	for _, loc := range order {
		if doc, ok := docsByLocale[loc]; ok {
			winner = doc
			winnerLocale = loc
			break
		}
	}
	if winner == nil {
		return nil, nil
	}

	// Compute staleness: compare sidecar hashes against source locale's document
	stale := false
	if winnerLocale != sourceLocale && len(winner.Translation) > 0 {
		srcDoc := docsByLocale[sourceLocale]
		if srcDoc != nil {
			for path, entry := range winner.Translation {
				srcHash := blocks.SourceHashForSlot(srcDoc, path)
				if srcHash != "" && srcHash != entry.SourceHash {
					stale = true
					break
				}
			}
		}
	}

	return &ResolvedDocument{
		Locale:   winnerLocale,
		Document: winner,
		Stale:    stale,
	}, nil
}

// Article is a blog-post-style content item tied to the petition.
// Working Copy fields (Title, Body, ImagePath) are what the admin edits.
// Published Copy fields (PublishedTitle, PublishedBody, PublishedImagePath)
// are snapshots promoted on Publish. Public queries return the Published Copy.
// Title and Body are decoded from content_documents at read time.
type Article struct {
	ID           int64
	Title        string
	Slug         string
	Body         string
	ImagePath    string
	Status       string
	CreatedAt    time.Time
	PublishedAt  *time.Time
	SourceLocale string

	PublishedTitle     string
	PublishedBody      string
	PublishedImagePath string
	LastPublishedAt    *time.Time

	// ResolvedLocale is the locale that won resolution in GetArticleBySlug.
	// Empty for admin read paths.
	ResolvedLocale string
	Stale          bool
}

func (a *Article) HasUnpublishedChanges() bool {
	return a.Status == "published" && (a.Title != a.PublishedTitle || a.Body != a.PublishedBody || a.ImagePath != a.PublishedImagePath)
}

func (a *Article) ShowUpdatedDate() bool {
	return a.LastPublishedAt != nil && a.PublishedAt != nil && !a.LastPublishedAt.Equal(*a.PublishedAt)
}

// decodeArticleDocument decodes a document JSON string into Title and Body.
func decodeArticleDocument(docJSON string) (title, body string) {
	var doc blocks.Document
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		return "", ""
	}
	return blocks.DocumentTitle(&doc), string(blocks.RenderHTML(&doc))
}

// CreateArticle inserts a new draft Article and writes an audit entry.
func (s *PetitionStore) CreateArticle(doc *blocks.Document, actor string, now time.Time) (id int64, err error) {
	title := blocks.DocumentTitle(doc)
	err = s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		res, err := tx.Exec(
			`INSERT INTO articles (title, status, created_at) VALUES (?, 'draft', ?)`,
			title, now,
		)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("create article: %w", err)
		}
		id, err = res.LastInsertId()
		if err != nil {
			return AuditEntry{}, err
		}

		docJSON, err := json.Marshal(doc)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("marshal document: %w", err)
		}
		if _, err := tx.Exec(`
			INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			VALUES (?, ?, ?, 'en', ?, 1, ?)`,
			"article", id, "working", string(docJSON), now,
		); err != nil {
			return AuditEntry{}, fmt.Errorf("insert content_document: %w", err)
		}

		return AuditEntry{Timestamp: now, Actor: actor, Action: "article_saved", TargetID: &id}, nil
	})
	return id, err
}

// EditArticle edits an existing Article's title and body regardless of status.
func (s *PetitionStore) EditArticle(id int64, doc *blocks.Document, actor string, now time.Time) error {
	title := blocks.DocumentTitle(doc)
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		res, err := tx.Exec(
			`UPDATE articles SET title = ? WHERE id = ?`,
			title, id,
		)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("edit article: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return AuditEntry{}, ErrArticleNotFound
		}

		docJSON, err := json.Marshal(doc)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("marshal document: %w", err)
		}
		if _, err := tx.Exec(`
			INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			VALUES (?, ?, ?, 'en', ?, 1, ?)
			ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
				document = excluded.document,
				rev = rev + 1,
				updated_at = excluded.updated_at`,
			"article", id, "working", string(docJSON), now,
		); err != nil {
			return AuditEntry{}, fmt.Errorf("upsert content_document: %w", err)
		}

		return AuditEntry{Timestamp: now, Actor: actor, Action: "article_saved", TargetID: &id}, nil
	})
}

// PublishArticle promotes the Working Copy to the Published Copy atomically.
// On first publish (slug empty) it also sets status='published', freezes slug,
// and sets published_at (first-published-at). On re-publish it updates only the
// Published Copy fields and last_published_at; the slug and first-published-at
// remain frozen. rev must match the current working copy rev or the function
// returns an error (stale-rev guard).
func (s *PetitionStore) PublishArticle(id int64, rev int, slug, actor string, now time.Time) error {
	if slug == "" {
		return fmt.Errorf("publish article: slug is required")
	}
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		// Check rev against working copy
		var currentRev int
		err := tx.QueryRow(`
			SELECT rev FROM content_documents
			WHERE entity_type = 'article' AND entity_id = ? AND stage = 'working' AND locale = 'en'`,
			id,
		).Scan(&currentRev)
		if err == sql.ErrNoRows {
			return AuditEntry{}, fmt.Errorf("article %d has no working copy", id)
		}
		if err != nil {
			return AuditEntry{}, fmt.Errorf("get working rev: %w", err)
		}
		if currentRev != rev {
			return AuditEntry{}, fmt.Errorf("stale rev: working copy rev=%d, request rev=%d", currentRev, rev)
		}

		_, err = tx.Exec(`
			UPDATE articles SET
				status = CASE WHEN slug IS NULL OR slug = '' THEN 'published' ELSE status END,
				slug  = CASE WHEN slug IS NULL OR slug = '' THEN ? ELSE slug END,
				published_at = CASE WHEN slug IS NULL OR slug = '' THEN ? ELSE published_at END,
				published_image_path = image_path,
				last_published_at = ?
			WHERE id = ?`,
			slug, now, now, id,
		)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("publish article: %w", err)
		}

		// Copy working document to published stage for one locale (en)
		if _, err := tx.Exec(`
			INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			SELECT entity_type, entity_id, 'published', locale, document, rev, ?
			FROM content_documents
			WHERE entity_type = 'article' AND entity_id = ? AND stage = 'working' AND locale = 'en'
			ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
				document = excluded.document,
				rev = excluded.rev + 1,
				updated_at = excluded.updated_at`,
			now, id,
		); err != nil {
			return AuditEntry{}, fmt.Errorf("publish content_document: %w", err)
		}

		return AuditEntry{Timestamp: now, Actor: actor, Action: "article_published", TargetID: &id}, nil
	})
}

// readArticleWithDoc reads an Article row and its document for the given stage.
// If stage is "working", Title comes from the articles table (for admin list view).
func (s *PetitionStore) readArticle(id int64, slug string, stage string) (*Article, error) {
	var a Article
	var publishedAt, lastPublishedAt sql.NullTime
	var query string
	var args []interface{}

	if slug != "" {
		query = `SELECT a.id, COALESCE(a.slug,''), COALESCE(a.image_path,''), a.status, a.created_at, a.published_at,
		        COALESCE(a.published_image_path,''), a.last_published_at,
		        cd.document
		 FROM articles a
		 LEFT JOIN content_documents cd ON cd.entity_type = 'article' AND cd.entity_id = a.id AND cd.stage = ? AND cd.locale = 'en'
		 WHERE a.slug = ? AND a.status = 'published'`
		args = []interface{}{stage, slug}
	} else {
		query = `SELECT a.id, COALESCE(a.slug,''), COALESCE(a.image_path,''), a.status, a.created_at, a.published_at,
		        COALESCE(a.published_image_path,''), a.last_published_at,
		        cd.document
		 FROM articles a
		 LEFT JOIN content_documents cd ON cd.entity_type = 'article' AND cd.entity_id = a.id AND cd.stage = ? AND cd.locale = 'en'
		 WHERE a.id = ?`
		args = []interface{}{stage, id}
	}

	var docJSON sql.NullString
	err := s.db.QueryRow(query, args...).Scan(
		&a.ID, &a.Slug, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt,
		&a.PublishedImagePath, &lastPublishedAt, &docJSON,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read article: %w", err)
	}
	a.PublishedAt = nullTimeToPointer(publishedAt)
	a.LastPublishedAt = nullTimeToPointer(lastPublishedAt)

	if docJSON.Valid {
		a.Title, a.Body = decodeArticleDocument(docJSON.String)
	}

	return &a, nil
}

// GetArticleByID returns the Article with the given ID, or nil if not found.
// Returns both Working Copy and Published Copy fields (for admin use).
func (s *PetitionStore) GetArticleByID(id int64) (*Article, error) {
	a, err := s.readArticle(id, "", "working")
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, nil
	}

	// Read published copy as well
	var pubDocJSON sql.NullString
	err = s.db.QueryRow(
		`SELECT document FROM content_documents WHERE entity_type = 'article' AND entity_id = ? AND stage = 'published' AND locale = 'en'`,
		id,
	).Scan(&pubDocJSON)
	if err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("get article published doc: %w", err)
	}
	if pubDocJSON.Valid {
		a.PublishedTitle, a.PublishedBody = decodeArticleDocument(pubDocJSON.String)
	}

	return a, nil
}

// GetArticleBySlug returns a published Article by its frozen slug, or nil if not found.
// The document locale is resolved against the given requested locale and fallback chain.
func (s *PetitionStore) GetArticleBySlug(slug string, requestedLocale string, chain []string) (*Article, error) {
	// First get the article row (without document)
	var a Article
	var publishedAt sql.NullTime
	err := s.db.QueryRow(
		`SELECT id, COALESCE(slug,''), COALESCE(image_path,''), status, created_at, published_at,
		        COALESCE(published_image_path,''), COALESCE(source_locale, 'en')
		 FROM articles WHERE slug = ? AND status = 'published'`,
		slug,
	).Scan(&a.ID, &a.Slug, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt,
		&a.PublishedImagePath, &a.SourceLocale)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get article by slug: %w", err)
	}
	a.PublishedAt = nullTimeToPointer(publishedAt)

	// Resolve the document
	rd, err := s.resolveArticleDocument(a.ID, slug, requestedLocale, chain, "published")
	if err != nil {
		return nil, fmt.Errorf("resolve article document: %w", err)
	}
	if rd == nil {
		return nil, nil
	}

	// Decode document into Title/Body
	docJSON, err := json.Marshal(rd.Document)
	if err != nil {
		return nil, fmt.Errorf("marshal resolved doc: %w", err)
	}
	a.Title, a.Body = decodeArticleDocument(string(docJSON))
	a.PublishedTitle = a.Title
	a.PublishedBody = a.Body
	a.ResolvedLocale = rd.Locale
	a.Stale = rd.Stale

	return &a, nil
}

// ListPublishedArticles returns a page of published Articles ordered by
// first-published-at (published_at) DESC. Each article's document is resolved
// against the given requested locale and fallback chain.
func (s *PetitionStore) ListPublishedArticles(page, perPage int, requestedLocale string, chain []string) ([]Article, int, error) {
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * perPage

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM articles WHERE status = 'published'`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count published articles: %w", err)
	}

	// Fetch articles and their articles.source_locale
	rows, err := s.db.Query(
		`SELECT a.id, COALESCE(a.slug,''), COALESCE(a.image_path,''), a.status, a.created_at, a.published_at,
		        COALESCE(a.published_image_path,''), a.last_published_at, COALESCE(a.source_locale, 'en')
		 FROM articles a
		 WHERE a.status = 'published' ORDER BY a.published_at DESC LIMIT ? OFFSET ?`,
		perPage, offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list published articles: %w", err)
	}
	defer rows.Close()

	var articleRows []Article
	for rows.Next() {
		var ar Article
		var publishedAt, lastPublishedAt sql.NullTime
		if err := rows.Scan(&ar.ID, &ar.Slug, &ar.ImagePath, &ar.Status, &ar.CreatedAt, &publishedAt,
			&ar.PublishedImagePath, &lastPublishedAt, &ar.SourceLocale); err != nil {
			return nil, 0, fmt.Errorf("scan article: %w", err)
		}
		ar.PublishedAt = nullTimeToPointer(publishedAt)
		ar.LastPublishedAt = nullTimeToPointer(lastPublishedAt)
		articleRows = append(articleRows, ar)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate articles: %w", err)
	}

	// Resolve document for each article
	articles := make([]Article, 0, len(articleRows))
	for _, ar := range articleRows {
		rd, err := s.resolveArticleDocument(ar.ID, "", requestedLocale, chain, "published")
		if err != nil {
			return nil, 0, fmt.Errorf("resolve article %d: %w", ar.ID, err)
		}
		if rd != nil {
			docJSON, err := json.Marshal(rd.Document)
			if err != nil {
				return nil, 0, fmt.Errorf("marshal resolved doc: %w", err)
			}
			ar.Title, ar.Body = decodeArticleDocument(string(docJSON))
			ar.PublishedTitle = ar.Title
			ar.PublishedBody = ar.Body
			ar.ResolvedLocale = rd.Locale
			ar.Stale = rd.Stale
		}
		articles = append(articles, ar)
	}
	return articles, total, rows.Err()
}

// ListAllArticles returns all Articles (draft and published) for the admin, newest first.
func (s *PetitionStore) ListAllArticles() ([]Article, error) {
	rows, err := s.db.Query(
		`SELECT a.id, COALESCE(a.slug,''), COALESCE(a.image_path,''), a.status, a.created_at, a.published_at,
		        COALESCE(a.published_image_path,''), a.last_published_at,
		        wd.document, pd.document
		 FROM articles a
		 LEFT JOIN content_documents wd ON wd.entity_type = 'article' AND wd.entity_id = a.id AND wd.stage = 'working' AND wd.locale = 'en'
		 LEFT JOIN content_documents pd ON pd.entity_type = 'article' AND pd.entity_id = a.id AND pd.stage = 'published' AND pd.locale = 'en'
		 ORDER BY a.created_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list all articles: %w", err)
	}
	defer rows.Close()

	var articles []Article
	for rows.Next() {
		var a Article
		var publishedAt, lastPublishedAt sql.NullTime
		var wDocJSON, pDocJSON sql.NullString
		if err := rows.Scan(&a.ID, &a.Slug, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt,
			&a.PublishedImagePath, &lastPublishedAt, &wDocJSON, &pDocJSON); err != nil {
			return nil, fmt.Errorf("scan article: %w", err)
		}
		a.PublishedAt = nullTimeToPointer(publishedAt)
		a.LastPublishedAt = nullTimeToPointer(lastPublishedAt)

		if wDocJSON.Valid {
			a.Title, a.Body = decodeArticleDocument(wDocJSON.String)
		}
		if pDocJSON.Valid {
			a.PublishedTitle, a.PublishedBody = decodeArticleDocument(pDocJSON.String)
		}

		articles = append(articles, a)
	}
	return articles, rows.Err()
}

// UpdateImagePath sets the image_path for an Article.
func (s *PetitionStore) UpdateImagePath(id int64, imagePath string) error {
	_, err := s.db.Exec(`UPDATE articles SET image_path = ? WHERE id = ?`, imagePath, id)
	if err != nil {
		return fmt.Errorf("update image path: %w", err)
	}
	return nil
}

// SlugExists returns true if any other Article already uses the given slug.
func (s *PetitionStore) SlugExists(slug string, excludeID int64) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM articles WHERE slug = ? AND id != ?`, slug, excludeID,
	).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("slug exists check: %w", err)
	}
	return count > 0, nil
}

// DiscardArticleChanges resets the Working Copy document to equal the Published
// Copy document for a published Article that has unpublished changes.
// rev must match the current working copy rev or the function returns an error
// (stale-rev guard). Returns an error if the Article is not found, is a draft,
// or has no unpublished changes.
func (s *PetitionStore) DiscardArticleChanges(id int64, rev int, actor string, now time.Time) error {
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		var status, imagePath, pubImagePath string
		var title, body, pubTitle, pubBody string
		var wDocJSON, pDocJSON sql.NullString
		var currentRev int

		err := tx.QueryRow(
			`SELECT COALESCE(a.status,''), COALESCE(a.image_path,''), COALESCE(a.published_image_path,''),
			        wd.document, pd.document, COALESCE(wd.rev, 0)
			 FROM articles a
			 LEFT JOIN content_documents wd ON wd.entity_type = 'article' AND wd.entity_id = a.id AND wd.stage = 'working' AND wd.locale = 'en'
			 LEFT JOIN content_documents pd ON pd.entity_type = 'article' AND pd.entity_id = a.id AND pd.stage = 'published' AND pd.locale = 'en'
			 WHERE a.id = ?`, id,
		).Scan(&status, &imagePath, &pubImagePath, &wDocJSON, &pDocJSON, &currentRev)
		if err == sql.ErrNoRows {
			return AuditEntry{}, ErrArticleNotFound
		}
		if err != nil {
			return AuditEntry{}, fmt.Errorf("discard article changes: %w", err)
		}
		if status != "published" {
			return AuditEntry{}, fmt.Errorf("discard article changes: article %d is not published (status=%q)", id, status)
		}

		if currentRev != rev {
			return AuditEntry{}, fmt.Errorf("stale rev: working copy rev=%d, request rev=%d", currentRev, rev)
		}

		if wDocJSON.Valid {
			title, body = decodeArticleDocument(wDocJSON.String)
		}
		if pDocJSON.Valid {
			pubTitle, pubBody = decodeArticleDocument(pDocJSON.String)
		}

		if title == pubTitle && body == pubBody && imagePath == pubImagePath {
			return AuditEntry{}, fmt.Errorf("discard article changes: article %d has no unpublished changes", id)
		}

		// Copy published document back to working
		if _, err := tx.Exec(`
			INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			SELECT entity_type, entity_id, 'working', locale, document, rev, ?
			FROM content_documents
			WHERE entity_type = 'article' AND entity_id = ? AND stage = 'published' AND locale = 'en'
			ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
				document = excluded.document,
				rev = excluded.rev + 1,
				updated_at = excluded.updated_at`,
			now, id,
		); err != nil {
			return AuditEntry{}, fmt.Errorf("discard content_document: %w", err)
		}

		// Reset image_path to published copy
		if _, err := tx.Exec(
			`UPDATE articles SET image_path = published_image_path WHERE id = ?`, id,
		); err != nil {
			return AuditEntry{}, fmt.Errorf("discard article image_path: %w", err)
		}

		return AuditEntry{Timestamp: now, Actor: actor, Action: "article_changes_discarded", TargetID: &id}, nil
	})
}

// BulkAvailableLocales returns, for each entity ID, the distinct locale codes
// that have a content_document row for the given entity type and stage, in one
// bulk query. IDs with no rows are absent from the map.
func (s *PetitionStore) BulkAvailableLocales(entityType string, entityIDs []int64, stage string) (map[int64][]string, error) {
	if len(entityIDs) == 0 {
		return map[int64][]string{}, nil
	}

	placeholders := make([]string, len(entityIDs))
	args := make([]interface{}, 0, len(entityIDs)+2)
	args = append(args, entityType)
	for i, id := range entityIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	args = append(args, stage)

	query := fmt.Sprintf(
		`SELECT entity_id, locale FROM content_documents WHERE entity_type = ? AND entity_id IN (%s) AND stage = ?`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("bulk available locales: %w", err)
	}
	defer rows.Close()

	result := make(map[int64][]string)
	for rows.Next() {
		var entityID int64
		var locale string
		if err := rows.Scan(&entityID, &locale); err != nil {
			return nil, fmt.Errorf("scan bulk available locale: %w", err)
		}
		result[entityID] = append(result[entityID], locale)
	}
	return result, rows.Err()
}

// AvailableLocales returns the distinct locale codes that have a content_document
// row for the given entity type, entity ID, and stage.
func (s *PetitionStore) AvailableLocales(entityType string, entityID int64, stage string) ([]string, error) {
	rows, err := s.db.Query(
		`SELECT DISTINCT locale FROM content_documents WHERE entity_type = ? AND entity_id = ? AND stage = ?`,
		entityType, entityID, stage,
	)
	if err != nil {
		return nil, fmt.Errorf("available locales: %w", err)
	}
	defer rows.Close()
	var locales []string
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err != nil {
			return nil, fmt.Errorf("scan available locale: %w", err)
		}
		locales = append(locales, loc)
	}
	return locales, rows.Err()
}

// RevInfo holds the current revision metadata for a content document.
type RevInfo struct {
	Rev     int
	Hash    string
	SavedBy string
	SavedAt time.Time
}

// GetContentDocumentRev fetches the current revision info for an article's working copy.
// Returns nil if no working copy exists.
func (s *PetitionStore) GetContentDocumentRev(id int64) (*RevInfo, error) {
	var info RevInfo
	var hash, savedBy sql.NullString
	var savedAt sql.NullTime
	err := s.db.QueryRow(
		`SELECT rev, last_saved_hash, last_saved_by, last_saved_at
		 FROM content_documents
		 WHERE entity_type = 'article' AND entity_id = ? AND stage = 'working' AND locale = 'en'`,
		id,
	).Scan(&info.Rev, &hash, &savedBy, &savedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get content document rev: %w", err)
	}
	if hash.Valid {
		info.Hash = hash.String
	}
	if savedBy.Valid {
		info.SavedBy = savedBy.String
	}
	if savedAt.Valid {
		info.SavedAt = savedAt.Time
	}
	return &info, nil
}

// CreateArticleContent creates a new draft Article and its working copy in one
// transaction. No audit entry is written. The returned hash is the digest of the
// canonicalized document bytes.
func (s *PetitionStore) CreateArticleContent(doc *blocks.Document, actor string, now time.Time) (id int64, rev int, hash string, err error) {
	docJSON, err := json.Marshal(doc)
	if err != nil {
		return 0, 0, "", fmt.Errorf("marshal document: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, "", err
	}
	defer tx.Rollback()

	res, err := tx.Exec(
		`INSERT INTO articles (title, status, created_at) VALUES (?, 'draft', ?)`,
		blocks.DocumentTitle(doc), now,
	)
	if err != nil {
		return 0, 0, "", fmt.Errorf("create article: %w", err)
	}
	id, err = res.LastInsertId()
	if err != nil {
		return 0, 0, "", err
	}

	h := blocks.DocumentDigest(docJSON)
	if _, err := tx.Exec(`
		INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, last_saved_hash, last_saved_by, last_saved_at, updated_at)
		VALUES (?, ?, ?, 'en', ?, 1, ?, ?, ?, ?)`,
		"article", id, "working", string(docJSON), h, actor, now, now,
	); err != nil {
		return 0, 0, "", fmt.Errorf("insert content_document: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, "", err
	}

	return id, 1, h, nil
}

// EditArticleContent updates the working copy document only if the rev matches.
// On success, returns (newRev, nil, nil). On rev conflict, returns (0, conflictInfo, nil).
func (s *PetitionStore) EditArticleContent(id int64, doc *blocks.Document, rev int, hash string, actor string, now time.Time) (newRev int, conflict *RevInfo, err error) {
	docJSON, err := json.Marshal(doc)
	if err != nil {
		return 0, nil, fmt.Errorf("marshal document: %w", err)
	}

	res, err := s.db.Exec(`
		UPDATE content_documents
		SET document = ?, rev = rev + 1, last_saved_hash = ?, last_saved_by = ?, last_saved_at = ?, updated_at = ?
		WHERE entity_type = 'article' AND entity_id = ? AND stage = 'working' AND locale = 'en' AND rev = ?`,
		string(docJSON), hash, actor, now, now, id, rev,
	)
	if err != nil {
		return 0, nil, fmt.Errorf("edit content_document: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, nil, fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		conflict, err = s.GetContentDocumentRev(id)
		if err != nil {
			return 0, nil, err
		}
		if conflict == nil {
			return 0, nil, fmt.Errorf("article %d has no working copy", id)
		}
		return 0, conflict, nil
	}

	return rev + 1, nil, nil
}

var ErrArticleNotFound = fmt.Errorf("article not found")

func nullTimeToPointer(nt sql.NullTime) *time.Time {
	if nt.Valid {
		return &nt.Time
	}
	return nil
}
