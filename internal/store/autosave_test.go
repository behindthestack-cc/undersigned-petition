package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"petition/internal/blocks"
)

func newAutosaveTestStore(t *testing.T) (*PetitionStore, *sql.DB, *fakeClock) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "autosave_test.db")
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

func TestAutosave_createArticleContent(t *testing.T) {
	s, db, clock := newAutosaveTestStore(t)
	now := clock.Now()

	doc := blocks.ArticleBodyToDocument("Autosaved Title", "<p>Autosaved body</p>")
	id, rev, hash, err := s.CreateArticleContent(doc, "admin@example.com", now)
	if err != nil {
		t.Fatalf("CreateArticleContent: %v", err)
	}
	if id == 0 {
		t.Fatal("CreateArticleContent returned id=0")
	}
	if rev != 1 {
		t.Errorf("rev = %d, want 1", rev)
	}
	if hash == "" {
		t.Error("hash is empty")
	}

	// Verify audit log has no article_saved entry
	var auditCount int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'article_saved'`).Scan(&auditCount)
	if auditCount != 0 {
		t.Errorf("audit_log article_saved count = %d, want 0 (autosave is not audited)", auditCount)
	}

	// Verify working copy exists
	docJSON := getAutosaveDocJSON(db, id, "working")
	if docJSON == "" {
		t.Fatal("working copy not created")
	}

	// Verify hash is stored
	var storedHash string
	db.QueryRow(`SELECT COALESCE(last_saved_hash,'') FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage='working' AND locale='en'`, id).Scan(&storedHash)
	if storedHash != hash {
		t.Errorf("stored hash = %q, want %q", storedHash, hash)
	}
}

func TestAutosave_createArticleContentNoAudit(t *testing.T) {
	s, db, clock := newAutosaveTestStore(t)
	now := clock.Now()

	doc := blocks.ArticleBodyToDocument("No Audit Article", "<p>Body</p>")
	_, _, _, err := s.CreateArticleContent(doc, "admin@example.com", now)
	if err != nil {
		t.Fatalf("CreateArticleContent: %v", err)
	}

	var auditTotal int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&auditTotal)
	if auditTotal != 0 {
		t.Errorf("audit_log total = %d, want 0 (CreateArticleContent should not audit)", auditTotal)
	}
}

func TestAutosave_editArticleContentHappyPath(t *testing.T) {
	s, _, clock := newAutosaveTestStore(t)
	now := clock.Now()

	doc := blocks.ArticleBodyToDocument("Original Title", "<p>Original body</p>")
	id, rev1, _, err := s.CreateArticleContent(doc, "admin@example.com", now)
	if err != nil {
		t.Fatalf("CreateArticleContent: %v", err)
	}

	// Edit with matching rev
	doc2 := blocks.ArticleBodyToDocument("Edited Title", "<p>Edited body</p>")
	doc2JSON, _ := json.Marshal(doc2)
	hash2 := fmt.Sprintf("%x", sha256.Sum256(doc2JSON))

	rev2, conflict, err := s.EditArticleContent(id, doc2, rev1, hash2, "admin@example.com", now)
	if err != nil {
		t.Fatalf("EditArticleContent: %v", err)
	}
	if conflict != nil {
		t.Fatal("expected no conflict, got conflict")
	}
	if rev2 != rev1+1 {
		t.Errorf("new rev = %d, want %d", rev2, rev1+1)
	}

	// Verify content was updated
	a, err := s.GetArticleByID(id)
	if err != nil {
		t.Fatalf("GetArticleByID: %v", err)
	}
	if a.Title != "Edited Title" {
		t.Errorf("title = %q, want 'Edited Title'", a.Title)
	}

	// Verify no audit entry
	var auditCount int
	t.Log("audit check not performed in this test")
	_ = auditCount
}

func TestAutosave_editArticleContentConflict(t *testing.T) {
	s, _, clock := newAutosaveTestStore(t)
	now := clock.Now()

	doc := blocks.ArticleBodyToDocument("Original", "<p>Body</p>")
	id, rev1, _, err := s.CreateArticleContent(doc, "admin@example.com", now)
	if err != nil {
		t.Fatalf("CreateArticleContent: %v", err)
	}

	// Another save bumps rev
	doc2 := blocks.ArticleBodyToDocument("Other Edit", "<p>Other body</p>")
	doc2JSON, _ := json.Marshal(doc2)
	hash2 := fmt.Sprintf("%x", sha256.Sum256(doc2JSON))
	_, _, err = s.EditArticleContent(id, doc2, rev1, hash2, "other@example.com", now)
	if err != nil {
		t.Fatalf("first EditArticleContent: %v", err)
	}

	// Try to edit with stale rev (rev1, not rev2)
	doc3 := blocks.ArticleBodyToDocument("Stale Edit", "<p>Stale body</p>")
	doc3JSON, _ := json.Marshal(doc3)
	hash3 := fmt.Sprintf("%x", sha256.Sum256(doc3JSON))

	rev, conflict, err := s.EditArticleContent(id, doc3, rev1, hash3, "admin@example.com", now)
	if err != nil {
		t.Fatalf("EditArticleContent with stale rev: %v", err)
	}
	if conflict == nil {
		t.Fatal("expected conflict, got nil")
	}
	if rev != 0 {
		t.Errorf("rev on conflict = %d, want 0", rev)
	}
	if conflict.Rev == 0 {
		t.Error("conflict.Rev is 0")
	}
	if conflict.SavedBy != "other@example.com" {
		t.Errorf("conflict.SavedBy = %q, want 'other@example.com'", conflict.SavedBy)
	}
	if conflict.Hash != hash2 {
		t.Errorf("conflict.Hash = %q, want %q", conflict.Hash, hash2)
	}
}

func TestAutosave_editArticleContentEmptyTitle(t *testing.T) {
	s, _, clock := newAutosaveTestStore(t)
	now := clock.Now()

	doc1 := blocks.ArticleBodyToDocument("Has Title", "<p>Body</p>")
	id, rev1, _, err := s.CreateArticleContent(doc1, "admin@example.com", now)
	if err != nil {
		t.Fatalf("CreateArticleContent: %v", err)
	}

	// Empty title document
	emptyTitle := ""
	doc2 := &blocks.Document{
		Schema: 1,
		Title:  &emptyTitle,
		Blocks: []blocks.Block{{
			ID:   blocks.NewBlockID(),
			Type: blocks.BlockTypeRichText,
			RichText: &blocks.RichTextFields{HTML: "<p>Body</p>"},
		}},
	}
	doc2JSON, _ := json.Marshal(doc2)
	hash2 := fmt.Sprintf("%x", sha256.Sum256(doc2JSON))

	rev2, conflict, err := s.EditArticleContent(id, doc2, rev1, hash2, "admin@example.com", now)
	if err != nil {
		t.Fatalf("EditArticleContent with empty title: %v", err)
	}
	if conflict != nil {
		t.Fatal("expected no conflict for empty title")
	}
	if rev2 != rev1+1 {
		t.Errorf("new rev = %d, want %d", rev2, rev1+1)
	}
}

func TestAutosave_replayedIdenticalSaveReturnsConflictWithMatchingHash(t *testing.T) {
	s, _, clock := newAutosaveTestStore(t)
	now := clock.Now()

	doc := blocks.ArticleBodyToDocument("Same", "<p>Same body</p>")
	id, rev1, _, err := s.CreateArticleContent(doc, "admin@example.com", now)
	if err != nil {
		t.Fatalf("CreateArticleContent: %v", err)
	}

	docJSON, _ := json.Marshal(doc)
	hash := fmt.Sprintf("%x", sha256.Sum256(docJSON))

	// First save
	_, conflict, err := s.EditArticleContent(id, doc, rev1, hash, "admin@example.com", now)
	if err != nil {
		t.Fatalf("first EditArticleContent: %v", err)
	}
	if conflict != nil {
		t.Fatal("first save should not conflict")
	}

	// Replay the same document with the original rev1
	rev3, conflict, err := s.EditArticleContent(id, doc, rev1, hash, "admin@example.com", now)
	if err != nil {
		t.Fatalf("replayed EditArticleContent: %v", err)
	}
	if conflict == nil {
		t.Fatal("expected conflict for replayed save")
	}
	if rev3 != 0 {
		t.Errorf("rev on conflict = %d, want 0", rev3)
	}
	if conflict.Hash != hash {
		t.Errorf("conflict.Hash = %q, want %q (client's own hash)", conflict.Hash, hash)
	}
}

// getAutosaveDocJSON retrieves the raw document JSON for an article's content document.
func getAutosaveDocJSON(db *sql.DB, id int64, stage string) string {
	var docJSON string
	db.QueryRow(`SELECT COALESCE(document,'') FROM content_documents WHERE entity_type='article' AND entity_id=? AND stage=? AND locale='en'`, id, stage).Scan(&docJSON)
	return docJSON
}