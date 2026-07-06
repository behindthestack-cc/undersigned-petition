package store

import (
	"database/sql"
	"fmt"
	"time"
)

// Article is a blog-post-style content item tied to the petition.
// Working Copy fields (Title, Body, ImagePath) are what the admin edits.
// Published Copy fields (PublishedTitle, PublishedBody, PublishedImagePath)
// are snapshots promoted on Publish. Public queries return the Published Copy.
type Article struct {
	ID                 int64
	Title              string // Working Copy
	Slug               string
	Body               string // Working Copy
	ImagePath          string // Working Copy
	Status             string // "draft" or "published"
	CreatedAt          time.Time
	PublishedAt        *time.Time // first-published-at (frozen on first publish)

	PublishedTitle     string     // Published Copy
	PublishedBody      string     // Published Copy
	PublishedImagePath string     // Published Copy
	LastPublishedAt    *time.Time // moves on every promotion
}

// CreateArticle inserts a new draft Article and writes an audit entry.
func (s *PetitionStore) CreateArticle(title, body, actor string, now time.Time) (id int64, err error) {
	err = s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		res, err := tx.Exec(
			`INSERT INTO articles (title, body, status, created_at) VALUES (?, ?, 'draft', ?)`,
			title, body, now,
		)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("create article: %w", err)
		}
		id, err = res.LastInsertId()
		if err != nil {
			return AuditEntry{}, err
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: "article_saved", TargetID: &id}, nil
	})
	return id, err
}

// EditArticle edits an existing Article's title and body regardless of status.
func (s *PetitionStore) EditArticle(id int64, title, body, actor string, now time.Time) error {
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		res, err := tx.Exec(
			`UPDATE articles SET title = ?, body = ? WHERE id = ?`,
			title, body, id,
		)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("edit article: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return AuditEntry{}, ErrArticleNotFound
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: "article_saved", TargetID: &id}, nil
	})
}

// PublishArticle promotes the Working Copy to the Published Copy atomically.
// On first publish (slug empty) it also sets status='published', freezes slug,
// and sets published_at (first-published-at). On re-publish it updates only the
// Published Copy fields and last_published_at; the slug and first-published-at
// remain frozen.
func (s *PetitionStore) PublishArticle(id int64, slug, actor string, now time.Time) error {
	if slug == "" {
		return fmt.Errorf("publish article: slug is required")
	}
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		// Use CASE expressions that evaluate against the row's pre-update values
		// so slug and published_at are only set on first publish.
		_, err := tx.Exec(`
			UPDATE articles SET
				status = CASE WHEN slug IS NULL OR slug = '' THEN 'published' ELSE status END,
				slug  = CASE WHEN slug IS NULL OR slug = '' THEN ? ELSE slug END,
				published_at = CASE WHEN slug IS NULL OR slug = '' THEN ? ELSE published_at END,
				published_title = title,
				published_body = body,
				published_image_path = image_path,
				last_published_at = ?
			WHERE id = ?`,
			slug, now, now, id,
		)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("publish article: %w", err)
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: "article_published", TargetID: &id}, nil
	})
}

// GetArticleByID returns the Article with the given ID, or nil if not found.
// Returns both Working Copy and Published Copy fields (for admin use).
func (s *PetitionStore) GetArticleByID(id int64) (*Article, error) {
	var a Article
	var publishedAt, lastPublishedAt sql.NullTime
	err := s.db.QueryRow(
		`SELECT id, title, COALESCE(slug,''), body, COALESCE(image_path,''), status, created_at, published_at,
		        COALESCE(published_title,''), COALESCE(published_body,''), COALESCE(published_image_path,''), last_published_at
		 FROM articles WHERE id = ?`, id,
	).Scan(&a.ID, &a.Title, &a.Slug, &a.Body, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt,
		&a.PublishedTitle, &a.PublishedBody, &a.PublishedImagePath, &lastPublishedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get article by id: %w", err)
	}
	if publishedAt.Valid {
		t := publishedAt.Time
		a.PublishedAt = &t
	}
	if lastPublishedAt.Valid {
		t := lastPublishedAt.Time
		a.LastPublishedAt = &t
	}
	return &a, nil
}

// GetArticleBySlug returns a published Article by its frozen slug, or nil if not found.
// The returned Article's Title, Body, and ImagePath contain the Published Copy
// (what the public should see).
func (s *PetitionStore) GetArticleBySlug(slug string) (*Article, error) {
	var a Article
	var publishedAt, lastPublishedAt sql.NullTime
	err := s.db.QueryRow(
		`SELECT id, COALESCE(published_title,''), slug, COALESCE(published_body,''), COALESCE(published_image_path,''), status, created_at, published_at,
		        COALESCE(published_title,''), COALESCE(published_body,''), COALESCE(published_image_path,''), last_published_at
		 FROM articles WHERE slug = ? AND status = 'published'`, slug,
	).Scan(&a.ID, &a.Title, &a.Slug, &a.Body, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt,
		&a.PublishedTitle, &a.PublishedBody, &a.PublishedImagePath, &lastPublishedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get article by slug: %w", err)
	}
	if publishedAt.Valid {
		t := publishedAt.Time
		a.PublishedAt = &t
	}
	if lastPublishedAt.Valid {
		t := lastPublishedAt.Time
		a.LastPublishedAt = &t
	}
	return &a, nil
}

// ListPublishedArticles returns a page of published Articles ordered by
// first-published-at (published_at) DESC. The returned Articles' Title, Body,
// and ImagePath contain the Published Copy.
func (s *PetitionStore) ListPublishedArticles(page, perPage int) ([]Article, int, error) {
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * perPage

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM articles WHERE status = 'published'`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count published articles: %w", err)
	}

	rows, err := s.db.Query(
		`SELECT id, COALESCE(published_title,''), slug, COALESCE(published_body,''), COALESCE(published_image_path,''), status, created_at, published_at,
		        COALESCE(published_title,''), COALESCE(published_body,''), COALESCE(published_image_path,''), last_published_at
		 FROM articles WHERE status = 'published' ORDER BY published_at DESC LIMIT ? OFFSET ?`,
		perPage, offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list published articles: %w", err)
	}
	defer rows.Close()

	var articles []Article
	for rows.Next() {
		var a Article
		var publishedAt, lastPublishedAt sql.NullTime
		if err := rows.Scan(&a.ID, &a.Title, &a.Slug, &a.Body, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt,
			&a.PublishedTitle, &a.PublishedBody, &a.PublishedImagePath, &lastPublishedAt); err != nil {
			return nil, 0, fmt.Errorf("scan article: %w", err)
		}
		if publishedAt.Valid {
			t := publishedAt.Time
			a.PublishedAt = &t
		}
		if lastPublishedAt.Valid {
			t := lastPublishedAt.Time
			a.LastPublishedAt = &t
		}
		articles = append(articles, a)
	}
	return articles, total, rows.Err()
}

// ListAllArticles returns all Articles (draft and published) for the admin, newest first.
// Includes both Working Copy and Published Copy fields.
func (s *PetitionStore) ListAllArticles() ([]Article, error) {
	rows, err := s.db.Query(
		`SELECT id, title, COALESCE(slug,''), body, COALESCE(image_path,''), status, created_at, published_at,
		        COALESCE(published_title,''), COALESCE(published_body,''), COALESCE(published_image_path,''), last_published_at
		 FROM articles ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list all articles: %w", err)
	}
	defer rows.Close()

	var articles []Article
	for rows.Next() {
		var a Article
		var publishedAt, lastPublishedAt sql.NullTime
		if err := rows.Scan(&a.ID, &a.Title, &a.Slug, &a.Body, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt,
			&a.PublishedTitle, &a.PublishedBody, &a.PublishedImagePath, &lastPublishedAt); err != nil {
			return nil, fmt.Errorf("scan article: %w", err)
		}
		if publishedAt.Valid {
			t := publishedAt.Time
			a.PublishedAt = &t
		}
		if lastPublishedAt.Valid {
			t := lastPublishedAt.Time
			a.LastPublishedAt = &t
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

// ErrArticleNotFound is returned when an article does not exist.
var ErrArticleNotFound = fmt.Errorf("article not found")
