package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"petition/internal/blocks"
)

func newPetitionStagingTestStore(t *testing.T) (*PetitionStore, *sql.DB, *fakeClock) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "petition_staging_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := Migrate(db); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	clock := &fakeClock{t: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	if err := Seed(db, clock); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return NewPetitionStore(db), db, clock
}

func TestPetitionStaging_backfillShape(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "backfill_shape_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	// Create schema without content_documents migration (pre-migration state)
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS petitions (
			id INTEGER PRIMARY KEY,
			goal INTEGER,
			open INTEGER NOT NULL DEFAULT 1,
			confirmed_count INTEGER NOT NULL DEFAULT 0
		);
		CREATE TABLE IF NOT EXISTS petition_versions (
			id INTEGER PRIMARY KEY,
			petition_id INTEGER NOT NULL REFERENCES petitions(id),
			body TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);
	`); err != nil {
		t.Fatalf("create pre-migration tables: %v", err)
	}

	clock := &fakeClock{t: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	now := clock.Now()

	// Insert legacy petition
	_, err = db.Exec(`INSERT INTO petitions (open) VALUES (1)`)
	if err != nil {
		t.Fatalf("insert legacy petition: %v", err)
	}

	// Insert legacy petition_versions with body in various states
	_, err = db.Exec(`INSERT INTO petition_versions (petition_id, body, created_at) VALUES (?, ?, ?)`,
		1, "We the undersigned call upon our leaders to act.", now)
	if err != nil {
		t.Fatalf("insert legacy version 1: %v", err)
	}

	_, err = db.Exec(`INSERT INTO petition_versions (petition_id, body, created_at) VALUES (?, ?, ?)`,
		1, "Paragraph one.\n\nParagraph two.\n\nParagraph three.", now.Add(1*time.Hour))
	if err != nil {
		t.Fatalf("insert legacy version 2: %v", err)
	}

	_, err = db.Exec(`INSERT INTO petition_versions (petition_id, body, created_at) VALUES (?, ?, ?)`,
		1, "", now.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("insert legacy version 3 (empty): %v", err)
	}

	// Run migration to backfill content_documents
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate (backfill): %v", err)
	}

	// Verify content_documents rows: 3 versions x 2 stages = 6 rows
	var total int
	db.QueryRow(`SELECT COUNT(*) FROM content_documents WHERE entity_type = 'petition_version'`).Scan(&total) //nolint:errcheck
	if total != 6 {
		t.Errorf("content_documents count = %d, want 6 (3 versions x 2 stages)", total)
	}

	// Verify each version has both working and published stages
	for _, versionID := range []int64{1, 2, 3} {
		for _, stage := range []string{"working", "published"} {
			var count int
			db.QueryRow(`SELECT COUNT(*) FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = ? AND stage = ?`, versionID, stage).Scan(&count) //nolint:errcheck
			if count != 1 {
				t.Errorf("content_document for version %d stage %s: count = %d, want 1", versionID, stage, count)
			}
		}
	}

	// Verify the document content for version 1 using DocumentHTML
	var docJSON string
	db.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = 1 AND stage = 'published'`).Scan(&docJSON) //nolint:errcheck
	var doc blocks.Document
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		t.Fatalf("unmarshal document for version 1: %v", err)
	}
	html := blocks.DocumentHTML(&doc)
	if html != "<p>We the undersigned call upon our leaders to act.</p>" {
		t.Errorf("version 1 body HTML = %q, want '<p>We the undersigned call upon our leaders to act.</p>'", html)
	}

	// Verify version 2 (multi-paragraph) — canonicalizer may collapse whitespace between block elements
	db.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = 2 AND stage = 'published'`).Scan(&docJSON) //nolint:errcheck
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		t.Fatalf("unmarshal document for version 2: %v", err)
	}
	html = blocks.DocumentHTML(&doc)
	if html != "<p>Paragraph one.</p><p>Paragraph two.</p><p>Paragraph three.</p>" {
		t.Errorf("version 2 body HTML = %q, want '<p>Paragraph one.</p><p>Paragraph two.</p><p>Paragraph three.</p>'", html)
	}

	// Verify version 3 (empty body — should have empty blocks, no missing row)
	db.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = 3 AND stage = 'published'`).Scan(&docJSON) //nolint:errcheck
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		t.Fatalf("unmarshal document for version 3: %v", err)
	}
	html = blocks.DocumentHTML(&doc)
	if html != "" {
		t.Errorf("version 3 (empty body) HTML = %q, want empty string", html)
	}

	// Verify locale defaulted to 'en'
	var locale string
	db.QueryRow(`SELECT locale FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = 1 AND stage = 'published'`).Scan(&locale) //nolint:errcheck
	if locale != "en" {
		t.Errorf("locale = %q, want 'en'", locale)
	}

	// Verify source_locale was added to petition_versions
	var srcLocale string
	db.QueryRow(`SELECT source_locale FROM petition_versions WHERE id = 1`).Scan(&srcLocale) //nolint:errcheck
	if srcLocale != "en" {
		t.Errorf("source_locale = %q, want 'en'", srcLocale)
	}
}

func TestPetitionStaging_secondBootNoop(t *testing.T) {
	// Use the normal migrate+seed path
	s, db, _ := newPetitionStagingTestStore(t)
	_ = s

	// Capture document content after first boot
	var firstDoc string
	db.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = 1 AND stage = 'published'`).Scan(&firstDoc) //nolint:errcheck

	// Run migrate a second time (should be a no-op)
	if err := Migrate(db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	// Document content should be byte-identical
	var secondDoc string
	db.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = 1 AND stage = 'published'`).Scan(&secondDoc) //nolint:errcheck
	if firstDoc != secondDoc {
		t.Errorf("document changed after second migrate: before=%q after=%q", firstDoc, secondDoc)
	}

	// No duplicate rows should exist
	var total int
	db.QueryRow(`SELECT COUNT(*) FROM content_documents WHERE entity_type = 'petition_version'`).Scan(&total) //nolint:errcheck
	// Seed creates 2 rows (working + published) for 1 version; migrate should not add more
	if total != 2 {
		t.Errorf("content_documents rows after second migrate = %d, want 2", total)
	}
}

func TestPetitionStaging_emptyBodyYieldsEmptyBlocks(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "empty_body_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS petitions (
			id INTEGER PRIMARY KEY,
			goal INTEGER,
			open INTEGER NOT NULL DEFAULT 1,
			confirmed_count INTEGER NOT NULL DEFAULT 0
		);
		CREATE TABLE IF NOT EXISTS petition_versions (
			id INTEGER PRIMARY KEY,
			petition_id INTEGER NOT NULL REFERENCES petitions(id),
			body TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);
	`); err != nil {
		t.Fatalf("create pre-migration tables: %v", err)
	}

	clock := &fakeClock{t: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	now := clock.Now()

	_, err = db.Exec(`INSERT INTO petitions (open) VALUES (1)`)
	if err != nil {
		t.Fatalf("insert petition: %v", err)
	}

	_, err = db.Exec(`INSERT INTO petition_versions (petition_id, body, created_at) VALUES (?, ?, ?)`,
		1, "", now)
	if err != nil {
		t.Fatalf("insert version with empty body: %v", err)
	}

	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	var docJSON string
	db.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = 1 AND stage = 'published'`).Scan(&docJSON) //nolint:errcheck

	var doc blocks.Document
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		t.Fatalf("unmarshal document: %v", err)
	}

	// Document should have schema 1, blocks should exist but yield empty HTML
	if doc.Schema != 1 {
		t.Errorf("schema = %d, want 1", doc.Schema)
	}
	if len(doc.Blocks) != 1 {
		t.Errorf("blocks count = %d, want 1", len(doc.Blocks))
	}
	if doc.Blocks[0].Type != blocks.BlockTypeRichText {
		t.Errorf("block type = %q, want 'rich_text'", doc.Blocks[0].Type)
	}

	html := blocks.DocumentHTML(&doc)
	if html != "" {
		t.Errorf("DocumentHTML = %q, want empty string", html)
	}
}

func TestPetitionStaging_migrationIsIdempotent(t *testing.T) {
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

func TestPetitionStaging_columnDrop(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "column_drop_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS petitions (
			id INTEGER PRIMARY KEY,
			goal INTEGER,
			open INTEGER NOT NULL DEFAULT 1,
			confirmed_count INTEGER NOT NULL DEFAULT 0
		);
		CREATE TABLE IF NOT EXISTS petition_versions (
			id INTEGER PRIMARY KEY,
			petition_id INTEGER NOT NULL REFERENCES petitions(id),
			body TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);
	`); err != nil {
		t.Fatalf("create pre-migration tables: %v", err)
	}

	clock := &fakeClock{t: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	now := clock.Now()

	_, err = db.Exec(`INSERT INTO petitions (open) VALUES (1)`)
	if err != nil {
		t.Fatalf("insert petition: %v", err)
	}
	_, err = db.Exec(`INSERT INTO petition_versions (petition_id, body, created_at) VALUES (?, ?, ?)`,
		1, "Some body text", now)
	if err != nil {
		t.Fatalf("insert version: %v", err)
	}

	// First migration should drop the column
	if err := Migrate(db); err != nil {
		t.Fatalf("first migrate: %v", err)
	}

	// Verify body column is gone
	var hasBody bool
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('petition_versions') WHERE name = 'body'`).Scan(&hasBody) //nolint:errcheck
	if hasBody {
		t.Error("body column should have been dropped but still exists")
	}

	// Second migration should be fine (no-op on column drop)
	if err := Migrate(db); err != nil {
		t.Fatalf("second migrate (should be no-op): %v", err)
	}

	// source_locale column should still exist
	var hasLocale bool
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('petition_versions') WHERE name = 'source_locale'`).Scan(&hasLocale) //nolint:errcheck
	if !hasLocale {
		t.Error("source_locale column should still exist after migration")
	}
}
