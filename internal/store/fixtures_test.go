package store

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"petition/internal/blocks"
)

// fixtureCreateArticle and fixtureEditArticle build Articles through the
// autosave store operations (CreateArticleContent, EditArticleContent),
// never through the form create/save store methods (CreateArticle,
// EditArticle). Issue #232, spec #230: those form methods are deleted by
// T8/T9, so a store test whose subject is something else (staging, the
// Fallback Chain, audit rows not about the form path, and so on) builds its
// fixture Articles here instead. See also internal/web/fixtures_test.go for
// the web-layer equivalents.

// fixtureCreateArticle creates a draft Article through the autosave
// create-with-content store operation. Returns the id and the Working
// Copy's rev.
func fixtureCreateArticle(t *testing.T, s *PetitionStore, doc *blocks.Document, actor string, now time.Time) (id int64, rev int) {
	t.Helper()
	id, rev, _, err := s.CreateArticleContent(doc, actor, now)
	if err != nil {
		t.Fatalf("CreateArticleContent: %v", err)
	}
	return id, rev
}

// fixtureEditArticle edits an Article's Working Copy through the optimistic
// autosave store operation, given the rev it expects to be editing. Fails
// the test on a conflict. Returns the new rev.
func fixtureEditArticle(t *testing.T, s *PetitionStore, id int64, doc *blocks.Document, rev int, actor string, now time.Time) int {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	newRev, conflict, err := s.EditArticleContent(id, doc, rev, hash, actor, now)
	if err != nil {
		t.Fatalf("EditArticleContent: %v", err)
	}
	if conflict != nil {
		t.Fatalf("EditArticleContent: unexpected conflict at rev %d", rev)
	}
	return newRev
}

func newFixturesTestStore(t *testing.T) (*PetitionStore, *fakeClock) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "fixtures_test.db")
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
	return NewPetitionStore(db), clock
}

func TestFixtures_createArticle(t *testing.T) {
	s, clock := newFixturesTestStore(t)
	now := clock.Now()

	doc := blocks.ArticleBodyToDocument("Fixture Title", "<p>Fixture body</p>")
	id, rev := fixtureCreateArticle(t, s, doc, "admin@example.com", now)
	if id == 0 {
		t.Fatal("fixtureCreateArticle returned id=0")
	}
	if rev != 1 {
		t.Errorf("rev = %d, want 1", rev)
	}

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.Title != "Fixture Title" {
		t.Errorf("title = %q, want %q", a.Title, "Fixture Title")
	}
	if a.Body != "<p>Fixture body</p>" {
		t.Errorf("body = %q, want %q", a.Body, "<p>Fixture body</p>")
	}
}

func TestFixtures_editArticle(t *testing.T) {
	s, clock := newFixturesTestStore(t)
	now := clock.Now()

	doc := blocks.ArticleBodyToDocument("Original Title", "<p>Original body</p>")
	id, rev := fixtureCreateArticle(t, s, doc, "admin@example.com", now)

	doc2 := blocks.ArticleBodyToDocument("Edited Title", "<p>Edited body</p>")
	newRev := fixtureEditArticle(t, s, id, doc2, rev, "admin@example.com", now)
	if newRev != rev+1 {
		t.Errorf("new rev = %d, want %d", newRev, rev+1)
	}

	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.Title != "Edited Title" {
		t.Errorf("title = %q, want %q", a.Title, "Edited Title")
	}
	if a.Body != "<p>Edited body</p>" {
		t.Errorf("body = %q, want %q", a.Body, "<p>Edited body</p>")
	}
}
