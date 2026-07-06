package store

import (
	"database/sql"
	"fmt"
	"time"
)

// Article is a blog-post-style content item tied to the petition.
type Article struct {
	ID          int64
	Title       string
	Slug        string
	Body        string
	ImagePath   string
	Status      string // "draft" or "published"
	CreatedAt   time.Time
	PublishedAt *time.Time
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

// PublishArticle sets status='published' and freezes the slug on first publish.
func (s *PetitionStore) PublishArticle(id int64, slug, actor string, now time.Time) error {
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		if _, err := tx.Exec(
			`UPDATE articles SET status = 'published', slug = ?, published_at = ? WHERE id = ?`,
			slug, now, id,
		); err != nil {
			return AuditEntry{}, fmt.Errorf("publish article: %w", err)
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: "article_published", TargetID: &id}, nil
	})
}

// GetArticleByID returns the Article with the given ID, or nil if not found.
func (s *PetitionStore) GetArticleByID(id int64) (*Article, error) {
	var a Article
	var publishedAt sql.NullTime
	err := s.db.QueryRow(
		`SELECT id, title, COALESCE(slug,''), body, COALESCE(image_path,''), status, created_at, published_at
		 FROM articles WHERE id = ?`, id,
	).Scan(&a.ID, &a.Title, &a.Slug, &a.Body, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt)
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
	return &a, nil
}

// GetArticleBySlug returns a published Article by its frozen slug, or nil if not found.
func (s *PetitionStore) GetArticleBySlug(slug string) (*Article, error) {
	var a Article
	var publishedAt sql.NullTime
	err := s.db.QueryRow(
		`SELECT id, title, slug, body, COALESCE(image_path,''), status, created_at, published_at
		 FROM articles WHERE slug = ? AND status = 'published'`, slug,
	).Scan(&a.ID, &a.Title, &a.Slug, &a.Body, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt)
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
	return &a, nil
}

// ListPublishedArticles returns a page of published Articles in reverse-chronological order.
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
		`SELECT id, title, slug, body, COALESCE(image_path,''), status, created_at, published_at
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
		var publishedAt sql.NullTime
		if err := rows.Scan(&a.ID, &a.Title, &a.Slug, &a.Body, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt); err != nil {
			return nil, 0, fmt.Errorf("scan article: %w", err)
		}
		if publishedAt.Valid {
			t := publishedAt.Time
			a.PublishedAt = &t
		}
		articles = append(articles, a)
	}
	return articles, total, rows.Err()
}

// ListAllArticles returns all Articles (draft and published) for the admin, newest first.
func (s *PetitionStore) ListAllArticles() ([]Article, error) {
	rows, err := s.db.Query(
		`SELECT id, title, COALESCE(slug,''), body, COALESCE(image_path,''), status, created_at, published_at
		 FROM articles ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list all articles: %w", err)
	}
	defer rows.Close()

	var articles []Article
	for rows.Next() {
		var a Article
		var publishedAt sql.NullTime
		if err := rows.Scan(&a.ID, &a.Title, &a.Slug, &a.Body, &a.ImagePath, &a.Status, &a.CreatedAt, &publishedAt); err != nil {
			return nil, fmt.Errorf("scan article: %w", err)
		}
		if publishedAt.Valid {
			t := publishedAt.Time
			a.PublishedAt = &t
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
