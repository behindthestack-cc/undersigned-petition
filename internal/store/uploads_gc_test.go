package store

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"petition/internal/blocks"
)

func TestUploadsGarbageCollect(t *testing.T) {
	t.Parallel()

	t.Run("dry run lists orphans but deletes nothing", func(t *testing.T) {
		_, db, clock := newUploadGCTestStore(t)
		uploadDir := t.TempDir()

		orphanFile := filepath.Join(uploadDir, "deadbeef.jpg")
		if err := os.WriteFile(orphanFile, []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}

		// Set mtime to 8 days ago
		eightDaysAgo := clock.Now().Add(-8 * 24 * time.Hour)
		os.Chtimes(orphanFile, eightDaysAgo, eightDaysAgo)

		orphans, err := UploadsGarbageCollect(db, uploadDir, clock.Now(), true)
		if err != nil {
			t.Fatal(err)
		}
		if len(orphans) != 1 {
			t.Fatalf("dry run: expected 1 orphan, got %d: %v", len(orphans), orphans)
		}
		if orphans[0] != "deadbeef.jpg" {
			t.Errorf("orphan filename = %q, want %q", orphans[0], "deadbeef.jpg")
		}

		// File should still exist
		if _, err := os.Stat(orphanFile); os.IsNotExist(err) {
			t.Error("dry run should not delete files, but file is gone")
		}
	})

	t.Run("apply deletes exactly what dry run listed", func(t *testing.T) {
		_, db, clock := newUploadGCTestStore(t)
		uploadDir := t.TempDir()

		orphanFile := filepath.Join(uploadDir, "deadbeef.jpg")
		keepFile := filepath.Join(uploadDir, "referenced.jpg")
		for _, f := range []string{orphanFile, keepFile} {
			if err := os.WriteFile(f, []byte("data"), 0644); err != nil {
				t.Fatal(err)
			}
		}

		eightDaysAgo := clock.Now().Add(-8 * 24 * time.Hour)
		os.Chtimes(orphanFile, eightDaysAgo, eightDaysAgo)
		os.Chtimes(keepFile, eightDaysAgo, eightDaysAgo)

		// Reference keepFile in a content document
		seedDocumentWithImage(t, db, blocks.BlockTypeImage, &blocks.ImageFields{
			Src:        "/uploads/referenced.jpg",
			Alt:        "alt text",
			Decorative: false,
		})

		orphans, err := UploadsGarbageCollect(db, uploadDir, clock.Now(), false)
		if err != nil {
			t.Fatal(err)
		}
		if len(orphans) != 1 {
			t.Fatalf("apply: expected 1 orphan, got %d: %v", len(orphans), orphans)
		}
		if orphans[0] != "deadbeef.jpg" {
			t.Errorf("orphan filename = %q, want %q", orphans[0], "deadbeef.jpg")
		}

		// Orphan file should be deleted
		if _, err := os.Stat(orphanFile); !os.IsNotExist(err) {
			t.Error("apply should delete orphan files")
		}
		// Referenced file should still exist
		if _, err := os.Stat(keepFile); os.IsNotExist(err) {
			t.Error("referenced file should not be deleted")
		}
	})

	t.Run("file referenced by non-default locale published copy survives", func(t *testing.T) {
		_, db, clock := newUploadGCTestStore(t)
		uploadDir := t.TempDir()

		germanFile := filepath.Join(uploadDir, "german.jpg")
		if err := os.WriteFile(germanFile, []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
		eightDaysAgo := clock.Now().Add(-8 * 24 * time.Hour)
		os.Chtimes(germanFile, eightDaysAgo, eightDaysAgo)

		// Insert into content_documents as 'published', locale 'de'
		doc := &blocks.Document{
			Schema: 1,
			Blocks: []blocks.Block{{
				ID:   blocks.NewBlockID(),
				Type: blocks.BlockTypeImage,
				Image: &blocks.ImageFields{
					Src:        "/uploads/german.jpg",
					Alt:        "German alt",
					Decorative: false,
				},
			}},
		}
		docJSON, _ := json.Marshal(doc)
		_, err := db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			VALUES ('article', 999, 'published', 'de', ?, 1, ?)`, string(docJSON), clock.Now())
		if err != nil {
			t.Fatal(err)
		}

		orphans, err := UploadsGarbageCollect(db, uploadDir, clock.Now(), true)
		if err != nil {
			t.Fatal(err)
		}
		if len(orphans) != 0 {
			t.Errorf("file referenced by de published copy should not be orphan, got: %v", orphans)
		}
	})

	t.Run("file referenced only by working copy survives", func(t *testing.T) {
		_, db, clock := newUploadGCTestStore(t)
		uploadDir := t.TempDir()

		workingFile := filepath.Join(uploadDir, "working.jpg")
		if err := os.WriteFile(workingFile, []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
		eightDaysAgo := clock.Now().Add(-8 * 24 * time.Hour)
		os.Chtimes(workingFile, eightDaysAgo, eightDaysAgo)

		seedDocumentWithImage(t, db, blocks.BlockTypeImage, &blocks.ImageFields{
			Src:        "/uploads/working.jpg",
			Alt:        "alt",
			Decorative: false,
		})

		orphans, err := UploadsGarbageCollect(db, uploadDir, clock.Now(), true)
		if err != nil {
			t.Fatal(err)
		}
		if len(orphans) != 0 {
			t.Errorf("file referenced by working copy should not be orphan, got: %v", orphans)
		}
	})

	t.Run("file referenced by article hero path survives", func(t *testing.T) {
		s, db, clock := newUploadGCTestStore(t)
		uploadDir := t.TempDir()

		heroFile := filepath.Join(uploadDir, "hero.jpg")
		if err := os.WriteFile(heroFile, []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
		eightDaysAgo := clock.Now().Add(-8 * 24 * time.Hour)
		os.Chtimes(heroFile, eightDaysAgo, eightDaysAgo)

		id, err := s.CreateArticle(blocks.ArticleBodyToDocument("Hero Article", "<p>Body</p>"), "admin@example.com", clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := s.UpdateImagePath(id, "/uploads/hero.jpg"); err != nil {
			t.Fatal(err)
		}

		orphans, err := UploadsGarbageCollect(db, uploadDir, clock.Now(), true)
		if err != nil {
			t.Fatal(err)
		}
		if len(orphans) != 0 {
			t.Errorf("file referenced by article hero path should not be orphan, got: %v", orphans)
		}
	})

	t.Run("file referenced by published hero path survives", func(t *testing.T) {
		s, db, clock := newUploadGCTestStore(t)
		uploadDir := t.TempDir()

		pubHeroFile := filepath.Join(uploadDir, "pubhero.jpg")
		if err := os.WriteFile(pubHeroFile, []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
		eightDaysAgo := clock.Now().Add(-8 * 24 * time.Hour)
		os.Chtimes(pubHeroFile, eightDaysAgo, eightDaysAgo)

		id, err := s.CreateArticle(blocks.ArticleBodyToDocument("Published Hero", "<p>Body</p>"), "admin@example.com", clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		s.UpdateImagePath(id, "/uploads/pubhero.jpg")
		s.PublishArticle(id, "pub-hero", "admin@example.com", clock.Now())

		// Remove the working copy image path — only published should reference it
		s.UpdateImagePath(id, "")

		orphans, err := UploadsGarbageCollect(db, uploadDir, clock.Now(), true)
		if err != nil {
			t.Fatal(err)
		}
		if len(orphans) != 0 {
			t.Errorf("file referenced by published hero path should not be orphan, got: %v", orphans)
		}
	})

	t.Run("unreferenced file younger than 7 days is not listed", func(t *testing.T) {
		_, db, clock := newUploadGCTestStore(t)
		uploadDir := t.TempDir()

		youngFile := filepath.Join(uploadDir, "young.jpg")
		if err := os.WriteFile(youngFile, []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
		// 6 days ago — younger than 7 day threshold
		sixDaysAgo := clock.Now().Add(-6 * 24 * time.Hour)
		os.Chtimes(youngFile, sixDaysAgo, sixDaysAgo)

		orphans, err := UploadsGarbageCollect(db, uploadDir, clock.Now(), true)
		if err != nil {
			t.Fatal(err)
		}
		if len(orphans) != 0 {
			t.Errorf("young file should not be listed, got: %v", orphans)
		}
	})

	t.Run("subdirectories in upload dir are skipped", func(t *testing.T) {
		_, db, clock := newUploadGCTestStore(t)
		uploadDir := t.TempDir()

		subDir := filepath.Join(uploadDir, "sub")
		if err := os.MkdirAll(subDir, 0755); err != nil {
			t.Fatal(err)
		}
		// File inside subdirectory
		subFile := filepath.Join(subDir, "nested.jpg")
		if err := os.WriteFile(subFile, []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
		eightDaysAgo := clock.Now().Add(-8 * 24 * time.Hour)
		os.Chtimes(subFile, eightDaysAgo, eightDaysAgo)

		orphans, err := UploadsGarbageCollect(db, uploadDir, clock.Now(), true)
		if err != nil {
			t.Fatal(err)
		}
		if len(orphans) != 0 {
			t.Errorf("files in subdirectories should be skipped, got: %v", orphans)
		}
	})
}

// newUploadGCTestStore creates a test store with a migrated DB and seeded initial data.
func newUploadGCTestStore(t *testing.T) (*PetitionStore, *sql.DB, *fakeClock) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "uploads_gc_test.db")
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

// seedDocumentWithImage inserts a content_document row with an image block using the given fields.
func seedDocumentWithImage(t *testing.T, db *sql.DB, blockType blocks.BlockType, image *blocks.ImageFields) {
	t.Helper()
	doc := &blocks.Document{
		Schema: 1,
		Blocks: []blocks.Block{{
			ID:    blocks.NewBlockID(),
			Type:  blockType,
			Image: image,
		}},
	}
	docJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
		VALUES ('article', 1, 'working', 'en', ?, 1, ?)`, string(docJSON), time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
}