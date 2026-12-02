package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"petition/internal/blocks"
	"petition/internal/domain"
	"petition/internal/store"
)

// RevInfo alias for use by the web layer without importing store.
type RevInfo = store.RevInfo

type articleStore interface {
	CreateArticle(doc *blocks.Document, actor string, now time.Time) (int64, error)
	EditArticle(id int64, doc *blocks.Document, actor string, now time.Time) error
	CreateArticleContent(doc *blocks.Document, actor string, now time.Time) (id int64, rev int, hash string, err error)
	EditArticleContent(id int64, doc *blocks.Document, rev int, hash string, actor string, now time.Time) (newRev int, conflict *store.RevInfo, err error)
	GetArticleWorkingCopy(id int64) (*store.ArticleWorkingCopy, error)
	PublishArticle(id int64, slug string, rev int, actor string, now time.Time) error
	DiscardArticleChanges(id int64, actor string, now time.Time) error
	GetArticleByID(id int64) (*store.Article, error)
	GetArticleBySlug(slug string, requestedLocale string, chain []string) (*store.Article, error)
	ListPublishedArticles(page, perPage int, requestedLocale string, chain []string) ([]store.Article, int, error)
	ListAllArticles() ([]store.Article, error)
	SlugExists(slug string, excludeID int64) (bool, error)
	UpdateImagePath(id int64, imagePath string) error
	AvailableLocales(entityType string, entityID int64, stage string) ([]string, error)
	BulkAvailableLocales(entityType string, entityIDs []int64, stage string) (map[int64][]string, error)
	GetContentDocumentRev(id int64) (*store.RevInfo, error)
}

// ArticleService manages the Article lifecycle.
type ArticleService struct {
	store articleStore
	clock domain.Clock
}

func NewArticleService(s articleStore, clock domain.Clock) *ArticleService {
	return &ArticleService{store: s, clock: clock}
}

// Create creates a new draft Article from a Block Document. The document is
// written verbatim — the canonicalizer runs on decode, so no sanitization is
// needed at write time.
func (s *ArticleService) Create(doc *blocks.Document, actor string) (int64, error) {
	return s.store.CreateArticle(doc, actor, s.clock.Now())
}

// Edit updates the document of an existing Article from a Block Document.
func (s *ArticleService) Edit(id int64, doc *blocks.Document, actor string) error {
	return s.store.EditArticle(id, doc, actor, s.clock.Now())
}

// AutosaveCreate creates a new draft Article from a Block Document without an audit entry.
// Returns id, rev, hash. Used by the autosave protocol for the first save from /admin/articles/new.
func (s *ArticleService) AutosaveCreate(doc *blocks.Document, actor string) (int64, int, string, error) {
	return s.store.CreateArticleContent(doc, actor, s.clock.Now())
}

// AutosaveEdit updates the working copy of an existing Article without an audit entry.
// Returns the new rev on success, or conflict info on rev mismatch.
// Used by the autosave protocol for subsequent saves.
func (s *ArticleService) AutosaveEdit(id int64, doc *blocks.Document, rev int, hash string, actor string) (int, *store.RevInfo, error) {
	return s.store.EditArticleContent(id, doc, rev, hash, actor, s.clock.Now())
}

// GetContentDocumentRev returns the current revision info for an article's working copy.
// Returns nil if no working copy exists.
func (s *ArticleService) GetContentDocumentRev(id int64) (*store.RevInfo, error) {
	return s.store.GetContentDocumentRev(id)
}

// Publish is the Article Publish operation (ADR-0043): it publishes the
// Working Copy the editor last saved, carrying the rev it validated. In
// order: it loads the Working Copy's bytes and rev in one read, checks the
// rev, decodes and validates the document, generates the slug on first
// publish, then calls the store, which re-checks the rev and the Article's
// own Unpublished changes rule inside its audited transaction. Nothing is
// saved on the way.
func (s *ArticleService) Publish(id int64, rev int, actor string) error {
	wc, err := s.store.GetArticleWorkingCopy(id)
	if err != nil {
		return err
	}
	if wc == nil {
		return fmt.Errorf("article not found")
	}
	if wc.Rev != rev {
		return ErrPublishConflict
	}

	var doc blocks.Document
	if err := json.Unmarshal([]byte(wc.Raw), &doc); err != nil {
		return fmt.Errorf("decode working copy: %w", err)
	}

	if reason := blocks.CheckPublish(&doc, true); reason != "" {
		return PublishRefusalError{Reason: reason}
	}

	a, err := s.store.GetArticleByID(id)
	if err != nil {
		return err
	}
	if a == nil {
		return fmt.Errorf("article not found")
	}

	slug := a.Slug
	if slug == "" {
		// Generate the slug from the document title and freeze it.
		slug, err = s.generateSlug(blocks.DocumentTitle(&doc), id)
		if err != nil {
			return err
		}
	}

	err = s.store.PublishArticle(id, slug, rev, actor, s.clock.Now())
	if errors.Is(err, store.ErrPublishConflict) {
		return ErrPublishConflict
	}
	return err
}

// GetBySlug returns a published Article by its frozen slug,
// resolved against the requested locale and fallback chain.
func (s *ArticleService) GetBySlug(slug string, requestedLocale string, chain []string) (*store.Article, error) {
	return s.store.GetArticleBySlug(slug, requestedLocale, chain)
}

// GetByID returns an Article by its ID (admin use).
func (s *ArticleService) GetByID(id int64) (*store.Article, error) {
	return s.store.GetArticleByID(id)
}

// ListPublic returns a paginated slice of published Articles, newest first,
// with each article's document resolved against the requested locale and chain.
func (s *ArticleService) ListPublic(page, perPage int, requestedLocale string, chain []string) ([]store.Article, int, error) {
	return s.store.ListPublishedArticles(page, perPage, requestedLocale, chain)
}

// ListAll returns all Articles (draft + published) for the admin list.
func (s *ArticleService) ListAll() ([]store.Article, error) {
	return s.store.ListAllArticles()
}

// SetImagePath stores the path of an uploaded image for an Article.
func (s *ArticleService) SetImagePath(id int64, imagePath string) error {
	return s.store.UpdateImagePath(id, imagePath)
}

// Discard resets the Working Copy to equal the Published Copy for a published Article
// that has unpublished changes. Returns an error if the Article is not found, is a draft,
// or has no unpublished changes.
func (s *ArticleService) Discard(id int64, actor string) error {
	return s.store.DiscardArticleChanges(id, actor, s.clock.Now())
}

// AvailableLocales returns the locale codes that have a published content_document
// for the given article ID.
func (s *ArticleService) AvailableLocales(articleID int64) ([]string, error) {
	return s.store.AvailableLocales("article", articleID, "published")
}

// BulkAvailableLocales returns, for each article ID, the locale codes that have
// a published content_document, fetched in one bulk query.
func (s *ArticleService) BulkAvailableLocales(articleIDs []int64) (map[int64][]string, error) {
	return s.store.BulkAvailableLocales("article", articleIDs, "published")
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
		result = "article"
	}
	return result
}

// generateSlug produces a unique slug for the given title, excluding the Article's own row.
func (s *ArticleService) generateSlug(title string, id int64) (string, error) {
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
