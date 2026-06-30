package service

import (
	"fmt"
	"strings"
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

type updateStore interface {
	CreateUpdate(title, body, actor string, now time.Time) (int64, error)
	UpdateContent(id int64, title, body, actor string, now time.Time) error
	PublishUpdate(id int64, slug, actor string, now time.Time) error
	GetUpdateByID(id int64) (*store.Update, error)
	GetUpdateBySlug(slug string) (*store.Update, error)
	ListPublishedUpdates(page, perPage int) ([]store.Update, int, error)
	ListAllUpdates() ([]store.Update, error)
	SlugExists(slug string, excludeID int64) (bool, error)
	UpdateImagePath(id int64, imagePath string) error
}

// UpdateService manages the Update lifecycle.
type UpdateService struct {
	store updateStore
	clock domain.Clock
}

func NewUpdateService(s updateStore, clock domain.Clock) *UpdateService {
	return &UpdateService{store: s, clock: clock}
}

// Create creates a new draft Update with sanitized body.
func (s *UpdateService) Create(title, body, actor string) (int64, error) {
	sanitized := domain.SanitizeHTML(body)
	return s.store.CreateUpdate(title, sanitized, actor, s.clock.Now())
}

// Edit updates the title and body of an existing Update (sanitizes body).
func (s *UpdateService) Edit(id int64, title, body, actor string) error {
	sanitized := domain.SanitizeHTML(body)
	return s.store.UpdateContent(id, title, sanitized, actor, s.clock.Now())
}

// Publish publishes an Update, generating and freezing its slug on first publish.
func (s *UpdateService) Publish(id int64, actor string) error {
	u, err := s.store.GetUpdateByID(id)
	if err != nil {
		return err
	}
	if u == nil {
		return fmt.Errorf("update not found")
	}

	slug := u.Slug
	if slug == "" {
		// Generate slug from title and freeze it.
		slug, err = s.generateSlug(u.Title, id)
		if err != nil {
			return err
		}
	}
	return s.store.PublishUpdate(id, slug, actor, s.clock.Now())
}

// GetBySlug returns a published Update by its frozen slug.
func (s *UpdateService) GetBySlug(slug string) (*store.Update, error) {
	return s.store.GetUpdateBySlug(slug)
}

// GetByID returns an Update by its ID (admin use).
func (s *UpdateService) GetByID(id int64) (*store.Update, error) {
	return s.store.GetUpdateByID(id)
}

// ListPublic returns a paginated slice of published Updates, newest first.
func (s *UpdateService) ListPublic(page, perPage int) ([]store.Update, int, error) {
	return s.store.ListPublishedUpdates(page, perPage)
}

// ListAll returns all Updates (draft + published) for the admin list.
func (s *UpdateService) ListAll() ([]store.Update, error) {
	return s.store.ListAllUpdates()
}

// SetImagePath stores the path of an uploaded image for an Update.
func (s *UpdateService) SetImagePath(id int64, imagePath string) error {
	return s.store.UpdateImagePath(id, imagePath)
}

// makeSlug converts a title to a URL-safe slug.
func makeSlug(title string) string {
	var sb strings.Builder
	prevHyphen := true // avoid leading hyphen
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
			prevHyphen = false
		} else if !prevHyphen {
			sb.WriteByte('-')
			prevHyphen = true
		}
	}
	result := strings.TrimRight(sb.String(), "-")
	if len(result) > 80 {
		result = strings.TrimRight(result[:80], "-")
	}
	if result == "" {
		result = "update"
	}
	return result
}

// generateSlug produces a unique slug for the given title, excluding the Update's own row.
func (s *UpdateService) generateSlug(title string, id int64) (string, error) {
	base := makeSlug(title)
	slug := base
	for i := 2; i <= 100; i++ {
		exists, err := s.store.SlugExists(slug, id)
		if err != nil {
			return "", err
		}
		if !exists {
			return slug, nil
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return "", fmt.Errorf("cannot generate unique slug for %q", title)
}
