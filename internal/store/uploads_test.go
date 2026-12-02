package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"petition/internal/blocks"
)

// TestImageReferences moved from the deleted store garbage collector test
// (issue #218, spec #214): these are the reference-side cases of the old
// TestUploadsGarbageCollect. The age and delete cases now live in
// internal/uploads's TestSweep.
func TestImageReferences(t *testing.T) {
	t.Parallel()

	t.Run("every_entity_stage_locale", func(t *testing.T) {
		_, db := newImageReferencesTestStore(t)

		insertContentDocument(t, db, "article", 1, "working", "en", imageDocJSON(t, "/uploads/working-en.jpg"))
		insertContentDocument(t, db, "article", 1, "published", "de", imageDocJSON(t, "/uploads/published-de.jpg"))
		insertContentDocument(t, db, "petition_version", 99, "working", "en", imageDocJSON(t, "/uploads/petition-version.jpg"))

		refs, err := ImageReferences(db)
		if err != nil {
			t.Fatal(err)
		}
		assertRefsContain(t, refs, "/uploads/working-en.jpg", "/uploads/published-de.jpg", "/uploads/petition-version.jpg")
	})

	t.Run("hero_paths", func(t *testing.T) {
		_, db := newImageReferencesTestStore(t)

		if _, err := db.Exec(`INSERT INTO articles (id, title, image_path, status, created_at, published_image_path)
			VALUES (1, 'Fixture', '/uploads/hero-working.jpg', 'draft', ?, '/uploads/hero-published.jpg')`, time.Now()); err != nil {
			t.Fatal(err)
		}

		refs, err := ImageReferences(db)
		if err != nil {
			t.Fatal(err)
		}
		assertRefsContain(t, refs, "/uploads/hero-working.jpg", "/uploads/hero-published.jpg")
	})

	t.Run("external_src_returned_raw", func(t *testing.T) {
		_, db := newImageReferencesTestStore(t)

		insertContentDocument(t, db, "article", 1, "working", "en", imageDocJSON(t, "https://example.org/external.jpg"))

		refs, err := ImageReferences(db)
		if err != nil {
			t.Fatal(err)
		}
		assertRefsContain(t, refs, "https://example.org/external.jpg")
	})

	t.Run("empty_document_skipped", func(t *testing.T) {
		_, db := newImageReferencesTestStore(t)

		insertContentDocument(t, db, "article", 1, "working", "en", "")

		refs, err := ImageReferences(db)
		if err != nil {
			t.Fatal(err)
		}
		if len(refs) != 0 {
			t.Errorf("refs = %v, want none from an empty document", refs)
		}
	})

	t.Run("undecodable_document_fails_naming_it", func(t *testing.T) {
		_, db := newImageReferencesTestStore(t)

		dupID := "11111111-1111-4111-8111-111111111111"
		brokenDoc := fmt.Sprintf(
			`{"schema":1,"blocks":[{"id":%q,"type":"image","src":"/uploads/kept.jpg","alt":"a"},{"id":%q,"type":"rich_text","html":"<p>x</p>"}]}`,
			dupID, dupID,
		)
		insertContentDocument(t, db, "article", 7, "working", "en", brokenDoc)

		refs, err := ImageReferences(db)
		if refs != nil {
			t.Errorf("refs = %v, want nil on a failed decode", refs)
		}
		if err == nil {
			t.Fatal("want an error, got nil")
		}
		for _, want := range []string{"content document article/7/working/en cannot be decoded", "duplicate block id"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), want)
			}
		}
	})
}

// newImageReferencesTestStore creates a test store with a migrated, seeded
// database.
func newImageReferencesTestStore(t *testing.T) (*PetitionStore, *sql.DB) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "image_references_test.db")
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
	return NewPetitionStore(db), db
}

// insertContentDocument inserts one content_documents row.
func insertContentDocument(t *testing.T, db *sql.DB, entityType string, entityID int64, stage, locale, docJSON string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
		VALUES (?, ?, ?, ?, ?, 1, ?)`, entityType, entityID, stage, locale, docJSON, time.Now())
	if err != nil {
		t.Fatal(err)
	}
}

// imageDocJSON builds a valid Block Document JSON holding one Image Block
// with the given src.
func imageDocJSON(t *testing.T, src string) string {
	t.Helper()
	doc := &blocks.Document{
		Schema: 1,
		Blocks: []blocks.Block{{
			ID:    blocks.NewBlockID(),
			Type:  blocks.BlockTypeImage,
			Image: &blocks.ImageFields{Src: src, Alt: "alt"},
		}},
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// assertRefsContain fails the test if refs does not contain every want.
func assertRefsContain(t *testing.T, refs []string, want ...string) {
	t.Helper()
	have := make(map[string]bool, len(refs))
	for _, r := range refs {
		have[r] = true
	}
	for _, w := range want {
		if !have[w] {
			t.Errorf("refs = %v, want it to contain %q", refs, w)
		}
	}
}
