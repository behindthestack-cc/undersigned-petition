package store

import (
	"database/sql"
	"fmt"
	"time"
)

// Update is a blog-post-style content item tied to the petition.
type Update struct {
	ID          int64
	Title       string
	Slug        string
	Body        string
	ImagePath   string
	Status      string // "draft" or "published"
	CreatedAt   time.Time
	PublishedAt *time.Time
}

// CreateUpdate inserts a new draft Update and writes an audit entry.
func (s *PetitionStore) CreateUpdate(title, body, actor string, now time.Time) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck

	res, err := tx.Exec(
		`INSERT INTO updates (title, body, status, created_at) VALUES (?, ?, 'draft', ?)`,
		title, body, now,
	)
	if err != nil {
		return 0, fmt.Errorf("create update: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: "update_saved", TargetID: &id}); err != nil {
		return 0, err
	}

	return id, tx.Commit()
}

// UpdateContent edits an existing Update's title and body regardless of status.
func (s *PetitionStore) UpdateContent(id int64, title, body, actor string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	res, err := tx.Exec(
		`UPDATE updates SET title = ?, body = ? WHERE id = ?`,
		title, body, id,
	)
	if err != nil {
		return fmt.Errorf("update content: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrUpdateNotFound
	}

	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: "update_saved", TargetID: &id}); err != nil {
		return err
	}

	return tx.Commit()
}

// PublishUpdate sets status='published' and freezes the slug on first publish.
func (s *PetitionStore) PublishUpdate(id int64, slug, actor string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	_, err = tx.Exec(
		`UPDATE updates SET status = 'published', slug = ?, published_at = ? WHERE id = ?`,
		slug, now, id,
	)
	if err != nil {
		return fmt.Errorf("publish update: %w", err)
	}

	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: "update_published", TargetID: &id}); err != nil {
		return err
	}

	return tx.Commit()
}

// GetUpdateByID returns the Update with the given ID, or nil if not found.
func (s *PetitionStore) GetUpdateByID(id int64) (*Update, error) {
	var u Update
	var publishedAt sql.NullTime
	err := s.db.QueryRow(
		`SELECT id, title, COALESCE(slug,''), body, COALESCE(image_path,''), status, created_at, published_at
		 FROM updates WHERE id = ?`, id,
	).Scan(&u.ID, &u.Title, &u.Slug, &u.Body, &u.ImagePath, &u.Status, &u.CreatedAt, &publishedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get update by id: %w", err)
	}
	if publishedAt.Valid {
		t := publishedAt.Time
		u.PublishedAt = &t
	}
	return &u, nil
}

// GetUpdateBySlug returns a published Update by its frozen slug, or nil if not found.
func (s *PetitionStore) GetUpdateBySlug(slug string) (*Update, error) {
	var u Update
	var publishedAt sql.NullTime
	err := s.db.QueryRow(
		`SELECT id, title, slug, body, COALESCE(image_path,''), status, created_at, published_at
		 FROM updates WHERE slug = ? AND status = 'published'`, slug,
	).Scan(&u.ID, &u.Title, &u.Slug, &u.Body, &u.ImagePath, &u.Status, &u.CreatedAt, &publishedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get update by slug: %w", err)
	}
	if publishedAt.Valid {
		t := publishedAt.Time
		u.PublishedAt = &t
	}
	return &u, nil
}

// ListPublishedUpdates returns a page of published Updates in reverse-chronological order.
func (s *PetitionStore) ListPublishedUpdates(page, perPage int) ([]Update, int, error) {
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * perPage

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM updates WHERE status = 'published'`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count published updates: %w", err)
	}

	rows, err := s.db.Query(
		`SELECT id, title, slug, body, COALESCE(image_path,''), status, created_at, published_at
		 FROM updates WHERE status = 'published' ORDER BY published_at DESC LIMIT ? OFFSET ?`,
		perPage, offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list published updates: %w", err)
	}
	defer rows.Close()

	var updates []Update
	for rows.Next() {
		var u Update
		var publishedAt sql.NullTime
		if err := rows.Scan(&u.ID, &u.Title, &u.Slug, &u.Body, &u.ImagePath, &u.Status, &u.CreatedAt, &publishedAt); err != nil {
			return nil, 0, fmt.Errorf("scan update: %w", err)
		}
		if publishedAt.Valid {
			t := publishedAt.Time
			u.PublishedAt = &t
		}
		updates = append(updates, u)
	}
	return updates, total, rows.Err()
}

// ListAllUpdates returns all Updates (draft and published) for the admin, newest first.
func (s *PetitionStore) ListAllUpdates() ([]Update, error) {
	rows, err := s.db.Query(
		`SELECT id, title, COALESCE(slug,''), body, COALESCE(image_path,''), status, created_at, published_at
		 FROM updates ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list all updates: %w", err)
	}
	defer rows.Close()

	var updates []Update
	for rows.Next() {
		var u Update
		var publishedAt sql.NullTime
		if err := rows.Scan(&u.ID, &u.Title, &u.Slug, &u.Body, &u.ImagePath, &u.Status, &u.CreatedAt, &publishedAt); err != nil {
			return nil, fmt.Errorf("scan update: %w", err)
		}
		if publishedAt.Valid {
			t := publishedAt.Time
			u.PublishedAt = &t
		}
		updates = append(updates, u)
	}
	return updates, rows.Err()
}

// UpdateImagePath sets the image_path for an Update.
func (s *PetitionStore) UpdateImagePath(id int64, imagePath string) error {
	_, err := s.db.Exec(`UPDATE updates SET image_path = ? WHERE id = ?`, imagePath, id)
	if err != nil {
		return fmt.Errorf("update image path: %w", err)
	}
	return nil
}

// SlugExists returns true if any other Update already uses the given slug.
func (s *PetitionStore) SlugExists(slug string, excludeID int64) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM updates WHERE slug = ? AND id != ?`, slug, excludeID,
	).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("slug exists check: %w", err)
	}
	return count > 0, nil
}

// ErrUpdateNotFound is returned when an update does not exist.
var ErrUpdateNotFound = fmt.Errorf("update not found")
