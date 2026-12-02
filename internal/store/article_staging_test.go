package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"petition/internal/blocks"
)

func newArticleStagingTestStore(t *testing.T) (*PetitionStore, *sql.DB, *fakeClock) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "article_staging_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	clock := &fakeClock{t: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	if err := Seed(db, clock); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return NewPetitionStore(db), db, clock
}

func TestArticleStaging_editOnlyMutatesWorkingCopy(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)
	now := clock.Now()

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Original Title", "<p>Original body</p>"), "admin@example.com", now)

	fixtureEditArticle(t, s, id, blocks.ArticleBodyToDocument("Edited Title", "<p>Edited body</p>"), rev, "admin@example.com", now)

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.Title != "Edited Title" {
		t.Errorf("working title = %q, want %q", a.Title, "Edited Title")
	}
	if a.Body != "<p>Edited body</p>" {
		t.Errorf("working body = %q, want %q", a.Body, "<p>Edited body</p>")
	}
	if a.PublishedTitle != "" {
		t.Errorf("published title should be empty for draft, got %q", a.PublishedTitle)
	}
	if a.PublishedBody != "" {
		t.Errorf("published body should be empty for draft, got %q", a.PublishedBody)
	}
}

func TestArticleStaging_firstPublishCopiesWorkingToPublished(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)
	now := clock.Now()

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("First Title", "<p>First body</p>"), "admin@example.com", now)

	if err := s.PublishArticle(id, "first-title", rev, "admin@example.com", now); err != nil {
		t.Fatalf("PublishArticle: %v", err)
	}

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.Status != "published" {
		t.Errorf("status = %q, want 'published'", a.Status)
	}
	if a.Slug != "first-title" {
		t.Errorf("slug = %q, want 'first-title'", a.Slug)
	}
	if a.PublishedTitle != "First Title" {
		t.Errorf("published_title = %q, want %q", a.PublishedTitle, "First Title")
	}
	if a.PublishedBody != "<p>First body</p>" {
		t.Errorf("published_body = %q, want %q", a.PublishedBody, "<p>First body</p>")
	}
	if a.PublishedAt == nil || !a.PublishedAt.Equal(now) {
		t.Errorf("published_at (first-published-at) = %v, want %v", a.PublishedAt, now)
	}
	if a.LastPublishedAt == nil || !a.LastPublishedAt.Equal(now) {
		t.Errorf("last_published_at = %v, want %v", a.LastPublishedAt, now)
	}
}

// FLIPPED BY: T5 Article Publish -- PublishArticle re-checks rev inside its
// own transaction (ADR-0043): a save landing between the caller's read and
// its PublishArticle call makes the rev stale, and publish must refuse
// rather than silently publish the newer, unvalidated content.
func TestArticleStaging_publishConflictOnStaleRev(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)
	now := clock.Now()

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Original Title", "<p>Original body</p>"), "admin@example.com", now)

	// A second save lands after the caller read rev, making it stale.
	fixtureEditArticle(t, s, id, blocks.ArticleBodyToDocument("Raced Title", "<p>Raced body</p>"), rev, "admin@example.com", now)

	err := s.PublishArticle(id, "original-title", rev, "admin@example.com", now)
	if !errors.Is(err, ErrPublishConflict) {
		t.Fatalf("PublishArticle with stale rev: err = %v, want ErrPublishConflict", err)
	}

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.Status != "draft" {
		t.Errorf("status = %q, want 'draft' (conflict must not publish)", a.Status)
	}
	if a.PublishedTitle != "" || a.PublishedBody != "" {
		t.Errorf("published title/body should be empty after a refused publish, got title=%q body=%q", a.PublishedTitle, a.PublishedBody)
	}

	var publishCount int
	s.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_published'`).Scan(&publishCount) //nolint:errcheck
	if publishCount != 0 {
		t.Errorf("article_published audit count = %d, want 0", publishCount)
	}
}

func TestArticleStaging_rePublishUpdatesPublishedCopyOnly(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)
	now := clock.Now()

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("First Title", "<p>First body</p>"), "admin@example.com", now)

	if err := s.PublishArticle(id, "frozen-slug", rev, "admin@example.com", now); err != nil {
		t.Fatalf("PublishArticle: %v", err)
	}

	clock.t = clock.t.Add(1 * time.Hour)
	later := clock.Now()

	rev = fixtureEditArticle(t, s, id, blocks.ArticleBodyToDocument("Edited Title", "<p>Edited body</p>"), rev, "admin@example.com", later)

	if err := s.PublishArticle(id, "frozen-slug", rev, "admin@example.com", later); err != nil {
		t.Fatalf("PublishArticle (re-publish): %v", err)
	}

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}

	if a.Slug != "frozen-slug" {
		t.Errorf("slug changed on re-publish: got %q, want 'frozen-slug'", a.Slug)
	}
	if a.PublishedTitle != "Edited Title" {
		t.Errorf("published_title after re-publish = %q, want %q", a.PublishedTitle, "Edited Title")
	}
	if a.PublishedBody != "<p>Edited body</p>" {
		t.Errorf("published_body after re-publish = %q, want %q", a.PublishedBody, "<p>Edited body</p>")
	}
	if !a.PublishedAt.Equal(now) {
		t.Errorf("first-published-at changed on re-publish: got %v, want %v", a.PublishedAt, now)
	}
	if !a.LastPublishedAt.Equal(later) {
		t.Errorf("last_published_at = %v, want %v", a.LastPublishedAt, later)
	}
}

func TestArticleStaging_publicQueriesReturnPublishedCopy(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)
	now := clock.Now()

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Working Title", "<p>Working body</p>"), "admin@example.com", now)

	if err := s.PublishArticle(id, "my-slug", rev, "admin@example.com", now); err != nil {
		t.Fatalf("PublishArticle: %v", err)
	}

	clock.t = clock.t.Add(1 * time.Hour)
	later := clock.Now()

	fixtureEditArticle(t, s, id, blocks.ArticleBodyToDocument("Edited Working", "<p>Edited working body</p>"), rev, "admin@example.com", later)

	bySlug, err := s.GetArticleBySlug("my-slug", "en", []string{"en", "de", "fr"})
	if err != nil {
		t.Fatalf("GetArticleBySlug: %v", err)
	}
	if bySlug == nil {
		t.Fatal("GetArticleBySlug returned nil")
	}
	if bySlug.Title != "Working Title" {
		t.Errorf("public title = %q, want %q (published copy, not working copy)", bySlug.Title, "Working Title")
	}
	if bySlug.Body != "<p>Working body</p>" {
		t.Errorf("public body = %q, want %q (published copy, not working copy)", bySlug.Body, "<p>Working body</p>")
	}

	articles, total, err := s.ListPublishedArticles(1, 10, "en", []string{"en", "de", "fr"})
	if err != nil {
		t.Fatalf("ListPublishedArticles: %v", err)
	}
	if total != 1 {
		t.Errorf("total = %d, want 1", total)
	}
	if len(articles) != 1 {
		t.Fatalf("articles count = %d, want 1", len(articles))
	}
	if articles[0].Title != "Working Title" {
		t.Errorf("public list title = %q, want %q", articles[0].Title, "Working Title")
	}
	if articles[0].Body != "<p>Working body</p>" {
		t.Errorf("public list body = %q, want %q", articles[0].Body, "<p>Working body</p>")
	}
}

func TestArticleStaging_listPublishedOrderByFirstPublishedAt(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)

	id1, rev1 := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("First Article", "<p>Body 1</p>"), "admin@example.com", clock.Now())

	clock.t = clock.t.Add(1 * time.Hour)
	id2, rev2 := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Second Article", "<p>Body 2</p>"), "admin@example.com", clock.Now())

	// Publish second first, then first — order should be by first-published-at, not creation order.
	if err := s.PublishArticle(id2, "second", rev2, "admin@example.com", clock.Now()); err != nil {
		t.Fatalf("PublishArticle id2: %v", err)
	}
	clock.t = clock.t.Add(30 * time.Minute)
	if err := s.PublishArticle(id1, "first", rev1, "admin@example.com", clock.Now()); err != nil {
		t.Fatalf("PublishArticle id1: %v", err)
	}

	articles, total, err := s.ListPublishedArticles(1, 10, "en", []string{"en", "de", "fr"})
	if err != nil {
		t.Fatalf("ListPublishedArticles: %v", err)
	}
	if total != 2 {
		t.Errorf("total = %d, want 2", total)
	}
	// id2 was published first (earlier published_at), id1 was published later.
	// Ordered by published_at DESC means id1 (later publish) comes first.
	if len(articles) >= 1 && articles[0].ID != id1 {
		t.Errorf("articles[0].ID = %d, want %d (article published later comes first)", articles[0].ID, id1)
	}
	if len(articles) >= 2 && articles[1].ID != id2 {
		t.Errorf("articles[1].ID = %d, want %d", articles[1].ID, id2)
	}
}

func TestArticleStaging_rePublishDoesNotChangeNewsOrder(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)

	id1, rev1 := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Article A", "<p>Body A</p>"), "admin@example.com", clock.Now())
	clock.t = clock.t.Add(1 * time.Hour)
	id2, rev2 := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Article B", "<p>Body B</p>"), "admin@example.com", clock.Now())

	now1 := clock.Now()
	s.PublishArticle(id1, "article-a", rev1, "admin@example.com", now1)
	clock.t = clock.t.Add(1 * time.Hour)
	now2 := clock.Now()
	s.PublishArticle(id2, "article-b", rev2, "admin@example.com", now2)

	// Re-publish id1, with a change so the republish actually writes
	// (a no-op would also leave the order unchanged, but this shows the
	// real re-publish path, not just nothing-to-publish).
	clock.t = clock.t.Add(1 * time.Hour)
	rev1 = fixtureEditArticle(t, s, id1, blocks.ArticleBodyToDocument("Article A", "<p>Body A, edited</p>"), rev1, "admin@example.com", clock.Now())
	if err := s.PublishArticle(id1, "article-a", rev1, "admin@example.com", clock.Now()); err != nil {
		t.Fatalf("re-publish article A: %v", err)
	}

	articles, _, _ := s.ListPublishedArticles(1, 10, "en", []string{"en", "de", "fr"})
	if len(articles) < 2 {
		t.Fatalf("expected 2 articles, got %d", len(articles))
	}
	if articles[0].ID != id2 {
		t.Errorf("re-publishing did not change order: articles[0].ID = %d, want %d (article B published later)", articles[0].ID, id2)
	}
}

func TestArticleStaging_publishRejectsEmptySlug(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("No Slug", "<p>Body</p>"), "admin@example.com", clock.Now())

	err := s.PublishArticle(id, "", rev, "admin@example.com", clock.Now())
	if err == nil {
		t.Fatal("PublishArticle with empty slug should fail")
	}
}

func TestArticleStaging_getBySlugRequiresPublished(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Draft Article", "<p>Draft body</p>"), "admin@example.com", clock.Now())

	if err := s.PublishArticle(id, "draft-slug", rev, "admin@example.com", clock.Now()); err != nil {
		t.Fatalf("PublishArticle: %v", err)
	}

	a, err := s.GetArticleBySlug("draft-slug", "en", []string{"en", "de", "fr"})
	if err != nil {
		t.Fatalf("GetArticleBySlug: %v", err)
	}
	if a == nil {
		t.Fatal("GetArticleBySlug returned nil for published article")
	}

	a, err = s.GetArticleBySlug("nonexistent", "en", []string{"en", "de", "fr"})
	if err != nil {
		t.Fatalf("GetArticleBySlug nonexistent: %v", err)
	}
	if a != nil {
		t.Fatal("GetArticleBySlug should return nil for nonexistent slug")
	}
}

func TestArticleStaging_imagePathUpdateWorksOnWorkingCopy(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Image Test", "<p>Body</p>"), "admin@example.com", clock.Now())

	s.PublishArticle(id, "image-test", rev, "admin@example.com", clock.Now())

	if err := s.UpdateImagePath(id, "/uploads/1.jpg"); err != nil {
		t.Fatalf("UpdateImagePath: %v", err)
	}

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.ImagePath != "/uploads/1.jpg" {
		t.Errorf("working image_path = %q, want '/uploads/1.jpg'", a.ImagePath)
	}
	if a.PublishedImagePath != "" {
		t.Errorf("published_image_path should still be empty after working copy image update, got %q", a.PublishedImagePath)
	}
}

func TestArticleStaging_publishPromotesImagePath(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Image Promote", "<p>Body</p>"), "admin@example.com", clock.Now())

	s.UpdateImagePath(id, "/uploads/1.jpg")

	if err := s.PublishArticle(id, "image-promote", rev, "admin@example.com", clock.Now()); err != nil {
		t.Fatalf("PublishArticle: %v", err)
	}

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.PublishedImagePath != "/uploads/1.jpg" {
		t.Errorf("published_image_path = %q, want '/uploads/1.jpg'", a.PublishedImagePath)
	}
}

func TestArticleStaging_backfill(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "backfill_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	clock := &fakeClock{t: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	if err := Seed(db, clock); err != nil {
		t.Fatalf("seed: %v", err)
	}

	now := clock.Now()

	// Create a legacy articles table WITHOUT content_documents (using old schema) to test the backfill.
	// We need to re-create the articles table with the legacy columns.
	if _, err := db.Exec(`DROP TABLE articles`); err != nil {
		t.Fatalf("drop articles: %v", err)
	}
	if _, err := db.Exec(`
		CREATE TABLE articles (
			id INTEGER PRIMARY KEY,
			title TEXT NOT NULL,
			slug TEXT UNIQUE,
			body TEXT NOT NULL DEFAULT '',
			image_path TEXT,
			status TEXT NOT NULL DEFAULT 'draft',
			created_at DATETIME NOT NULL,
			published_at DATETIME,
			published_title TEXT NOT NULL DEFAULT '',
			published_body TEXT NOT NULL DEFAULT '',
			published_image_path TEXT,
			last_published_at DATETIME
		)
	`); err != nil {
		t.Fatalf("create legacy articles: %v", err)
	}

	// Insert legacy articles
	_, err = db.Exec(`INSERT INTO articles (title, body, image_path, slug, status, created_at, published_at)
		VALUES ('Legacy Article', '<p>Legacy body</p>', '/uploads/legacy.jpg', 'legacy-article', 'published', ?, ?)`, now, now)
	if err != nil {
		t.Fatalf("insert legacy article: %v", err)
	}

	_, err = db.Exec(`INSERT INTO articles (title, body, status, created_at)
		VALUES ('Draft Article', '<p>Draft body</p>', 'draft', ?)`, now)
	if err != nil {
		t.Fatalf("insert draft article: %v", err)
	}

	// Run migration again (creates content_documents, drops legacy columns)
	if err := Migrate(db); err != nil {
		t.Fatalf("second migrate (backfill): %v", err)
	}

	s := NewPetitionStore(db)

	// Legacy published article should be backfilled
	a, err := s.GetArticleByID(1)
	if err != nil {
		t.Fatalf("GetArticleByID(1): %v", err)
	}
	if a.PublishedTitle != "Legacy Article" {
		t.Errorf("backfilled published_title = %q, want 'Legacy Article'", a.PublishedTitle)
	}
	if a.PublishedBody != "<p>Legacy body</p>" {
		t.Errorf("backfilled published_body = %q, want '<p>Legacy body</p>'", a.PublishedBody)
	}
	if a.PublishedImagePath != "/uploads/legacy.jpg" {
		t.Errorf("backfilled published_image_path = %q, want '/uploads/legacy.jpg'", a.PublishedImagePath)
	}
	if a.PublishedAt == nil || !a.PublishedAt.Equal(now) {
		t.Errorf("published_at (first-published-at) = %v, want %v", a.PublishedAt, now)
	}
	if a.LastPublishedAt == nil || !a.LastPublishedAt.Equal(now) {
		t.Errorf("last_published_at = %v, want %v", a.LastPublishedAt, now)
	}

	// Public query returns published copy from backfill
	bySlug, err := s.GetArticleBySlug("legacy-article", "en", []string{"en", "de", "fr"})
	if err != nil {
		t.Fatalf("GetArticleBySlug: %v", err)
	}
	if bySlug == nil {
		t.Fatal("GetArticleBySlug returned nil")
	}
	if bySlug.Title != "Legacy Article" {
		t.Errorf("public title = %q, want 'Legacy Article'", bySlug.Title)
	}
	if bySlug.Body != "<p>Legacy body</p>" {
		t.Errorf("public body = %q, want '<p>Legacy body</p>'", bySlug.Body)
	}

	// Draft article should NOT have published copy
	draft, err := s.GetArticleByID(2)
	if err != nil {
		t.Fatalf("GetArticleByID(2): %v", err)
	}
	if draft.PublishedTitle != "" {
		t.Errorf("draft published_title = %q, want ''", draft.PublishedTitle)
	}

	// Legacy body column should be gone
	var hasBody bool
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('articles') WHERE name = 'body'`).Scan(&hasBody) //nolint:errcheck
	if hasBody {
		t.Error("body column should have been dropped but still exists")
	}
}

func TestArticleStaging_discardResetsWorkingCopyToPublishedCopy(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)
	now := clock.Now()

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Original Title", "<p>Original body</p>"), "admin@example.com", now)
	s.UpdateImagePath(id, "/uploads/orig.jpg")

	if err := s.PublishArticle(id, "original", rev, "admin@example.com", now); err != nil {
		t.Fatalf("PublishArticle: %v", err)
	}

	// Edit Working Copy to different values
	clock.t = clock.t.Add(1 * time.Hour)
	later := clock.Now()
	fixtureEditArticle(t, s, id, blocks.ArticleBodyToDocument("Edited Title", "<p>Edited body</p>"), rev, "admin@example.com", later)
	s.UpdateImagePath(id, "/uploads/edited.jpg")

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if !a.HasUnpublishedChanges() {
		t.Fatal("article should have unpublished changes before discard")
	}

	// Discard changes
	if err := s.DiscardArticleChanges(id, "admin@example.com", later); err != nil {
		t.Fatalf("DiscardArticleChanges: %v", err)
	}

	a, err = s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID after discard: %v", err)
	}
	if a.Title != "Original Title" {
		t.Errorf("working title after discard = %q, want 'Original Title'", a.Title)
	}
	if a.Body != "<p>Original body</p>" {
		t.Errorf("working body after discard = %q, want '<p>Original body</p>'", a.Body)
	}
	if a.ImagePath != "/uploads/orig.jpg" {
		t.Errorf("working image_path after discard = %q, want '/uploads/orig.jpg'", a.ImagePath)
	}
	if a.HasUnpublishedChanges() {
		t.Error("article should not have unpublished changes after discard")
	}
}

func TestArticleStaging_discardOnDraftFails(t *testing.T) {
	s, db, clock := newArticleStagingTestStore(t)
	now := clock.Now()

	id, _ := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Draft Title", "<p>Draft body</p>"), "admin@example.com", now)

	err := s.DiscardArticleChanges(id, "admin@example.com", now)
	if err == nil {
		t.Fatal("DiscardArticleChanges on a draft should return an error")
	}

	var discardCount int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_changes_discarded'`).Scan(&discardCount)
	if discardCount != 0 {
		t.Errorf("audit_log discard count = %d, want 0 (no-op for draft)", discardCount)
	}
}

func TestArticleStaging_discardAuditEntry(t *testing.T) {
	s, db, clock := newArticleStagingTestStore(t)
	now := clock.Now()

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Audit Discard", "<p>Body</p>"), "admin@example.com", now)
	s.PublishArticle(id, "audit-discard", rev, "admin@example.com", now)

	clock.t = clock.t.Add(1 * time.Hour)
	later := clock.Now()
	fixtureEditArticle(t, s, id, blocks.ArticleBodyToDocument("Changed Title", "<p>Changed body</p>"), rev, "admin@example.com", later)

	if err := s.DiscardArticleChanges(id, "admin@example.com", later); err != nil {
		t.Fatalf("DiscardArticleChanges: %v", err)
	}

	var discardCount int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_changes_discarded'`).Scan(&discardCount)
	if discardCount != 1 {
		t.Errorf("audit_log article_changes_discarded count = %d, want 1", discardCount)
	}
}

func TestArticleStaging_discardOnCleanPublishFails(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)
	now := clock.Now()

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Clean Publish", "<p>Body</p>"), "admin@example.com", now)
	s.PublishArticle(id, "clean-publish", rev, "admin@example.com", now)

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.HasUnpublishedChanges() {
		t.Fatal("article should be clean immediately after publish")
	}

	err = s.DiscardArticleChanges(id, "admin@example.com", now)
	if err == nil {
		t.Fatal("DiscardArticleChanges on a clean published article should return an error")
	}
}

func TestArticleStaging_draftHasNoSlugOrPublishedAt(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)
	id, _ := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Draft Only", "<p>Draft body</p>"), "admin@example.com", clock.Now())

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.Slug != "" {
		t.Errorf("draft slug = %q, want ''", a.Slug)
	}
	if a.PublishedAt != nil {
		t.Errorf("draft published_at = %v, want nil", a.PublishedAt)
	}
	if a.PublishedTitle != "" {
		t.Errorf("draft published_title = %q, want ''", a.PublishedTitle)
	}
	if a.LastPublishedAt != nil {
		t.Errorf("draft last_published_at = %v, want nil", a.LastPublishedAt)
	}
}

func TestArticleStaging_migrationIsIdempotent(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "idempotent_migrate_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	if err := Migrate(db); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("third migrate: %v", err)
	}
}

func TestArticleStaging_auditLogOnPublish(t *testing.T) {
	s, db, clock := newArticleStagingTestStore(t)

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Audit Publish", "<p>Body</p>"), "admin@example.com", clock.Now())

	if err := s.PublishArticle(id, "audit-publish", rev, "admin@example.com", clock.Now()); err != nil {
		t.Fatalf("PublishArticle: %v", err)
	}

	var publishCount int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_published'`).Scan(&publishCount) //nolint:errcheck
	if publishCount != 1 {
		t.Errorf("audit_log article_published count = %d, want 1", publishCount)
	}

	// FLIPPED BY: T5 Article Publish — re-publishing with nothing to
	// publish (no Unpublished changes, ADR-0042) now writes nothing: no
	// new audit entry. Before this ticket, Publish had no up-to-date
	// check and always wrote a second article_published entry.
	if err := s.PublishArticle(id, "audit-publish", rev, "admin@example.com", clock.Now()); err != nil {
		t.Fatalf("PublishArticle (up to date): %v", err)
	}

	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_published'`).Scan(&publishCount) //nolint:errcheck
	if publishCount != 1 {
		t.Errorf("audit_log article_published count after up-to-date re-publish = %d, want 1 (nothing to publish writes nothing)", publishCount)
	}
}

func TestArticleStaging_unpublishedChangesDetection(t *testing.T) {
	s, _, clock := newArticleStagingTestStore(t)

	id, rev := fixtureCreateArticle(t, s, blocks.ArticleBodyToDocument("Original", "<p>Original body</p>"), "admin@example.com", clock.Now())

	s.PublishArticle(id, "original", rev, "admin@example.com", clock.Now())

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.Title != a.PublishedTitle {
		t.Errorf("working title should equal published title when no changes: %q vs %q", a.Title, a.PublishedTitle)
	}
	if a.Body != a.PublishedBody {
		t.Errorf("working body should equal published body when no changes: %q vs %q", a.Body, a.PublishedBody)
	}

	fixtureEditArticle(t, s, id, blocks.ArticleBodyToDocument("Modified Title", "<p>Modified body</p>"), rev, "admin@example.com", clock.Now())

	a, err = s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.Title != "Modified Title" {
		t.Errorf("working title = %q, want 'Modified Title'", a.Title)
	}
	if a.PublishedTitle != "Original" {
		t.Errorf("published title should still be 'Original' after edit, got %q", a.PublishedTitle)
	}
}
