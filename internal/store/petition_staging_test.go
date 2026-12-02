package store

import (
	"database/sql"
	"encoding/json"
	"errors"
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

	// Verify the document content for version 1 using RenderHTML
	var docJSON string
	db.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = 1 AND stage = 'published'`).Scan(&docJSON) //nolint:errcheck
	var doc blocks.Document
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		t.Fatalf("unmarshal document for version 1: %v", err)
	}
	html := string(blocks.RenderHTML(&doc))
	if html != "<p>We the undersigned call upon our leaders to act.</p>" {
		t.Errorf("version 1 body HTML = %q, want '<p>We the undersigned call upon our leaders to act.</p>'", html)
	}

	// Verify version 2 (multi-paragraph) — canonicalizer may collapse whitespace between block elements
	db.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = 2 AND stage = 'published'`).Scan(&docJSON) //nolint:errcheck
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		t.Fatalf("unmarshal document for version 2: %v", err)
	}
	html = string(blocks.RenderHTML(&doc))
	if html != "<p>Paragraph one.</p><p>Paragraph two.</p><p>Paragraph three.</p>" {
		t.Errorf("version 2 body HTML = %q, want '<p>Paragraph one.</p><p>Paragraph two.</p><p>Paragraph three.</p>'", html)
	}

	// Verify version 3 (empty body — should have empty blocks, no missing row)
	db.QueryRow(`SELECT document FROM content_documents WHERE entity_type = 'petition_version' AND entity_id = 3 AND stage = 'published'`).Scan(&docJSON) //nolint:errcheck
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		t.Fatalf("unmarshal document for version 3: %v", err)
	}
	html = string(blocks.RenderHTML(&doc))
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
	_, db, _ := newPetitionStagingTestStore(t)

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

	html := string(blocks.RenderHTML(&doc))
	if html != "" {
		t.Errorf("RenderHTML = %q, want empty string", html)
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

// TestPetitionStore_PublishPetitionBody_conflictAtRecheck verifies that
// PublishPetitionBody re-checks the rev inside its audited transaction: a
// save landing between the caller's read and this call is a conflict, and
// mints nothing.
func TestPetitionStore_PublishPetitionBody_conflictAtRecheck(t *testing.T) {
	s, db, clock := newPetitionStagingTestStore(t)

	wc, err := s.GetPetitionWorkingCopy()
	if err != nil {
		t.Fatalf("GetPetitionWorkingCopy: %v", err)
	}
	staleRev := wc.Rev

	// Another save lands between the caller's read and PublishPetitionBody.
	doc := blocks.PetitionBodyToDocument("Someone else's save")
	if _, conflict, err := s.EditPetitionBodyOptimistic(doc, staleRev, "h", "other@example.com", clock.Now()); err != nil || conflict != nil {
		t.Fatalf("EditPetitionBodyOptimistic: conflict=%v err=%v", conflict, err)
	}

	var versionsBefore int
	if err := db.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsBefore); err != nil {
		t.Fatal(err)
	}

	_, err = s.PublishPetitionBody(staleRev, "admin@example.com", clock.Now())
	if !errors.Is(err, ErrPublishConflict) {
		t.Fatalf("PublishPetitionBody with a stale rev: err = %v, want ErrPublishConflict", err)
	}

	var versionsAfter int
	if err := db.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsAfter); err != nil {
		t.Fatal(err)
	}
	if versionsAfter != versionsBefore {
		t.Errorf("petition_versions count changed on conflict: before=%d after=%d, want no change", versionsBefore, versionsAfter)
	}

	var auditCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_published'`).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Errorf("petition_published audit entries = %d, want 0", auditCount)
	}
}

// TestPetitionStore_PublishPetitionBody_nothingToPublishWritesNoAudit
// verifies that publishing an up-to-date Petition mints no Version and
// writes no audit entry.
func TestPetitionStore_PublishPetitionBody_nothingToPublishWritesNoAudit(t *testing.T) {
	s, db, clock := newPetitionStagingTestStore(t)

	wc, err := s.GetPetitionWorkingCopy()
	if err != nil {
		t.Fatalf("GetPetitionWorkingCopy: %v", err)
	}

	var versionsBefore int
	if err := db.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsBefore); err != nil {
		t.Fatal(err)
	}

	versionID, err := s.PublishPetitionBody(wc.Rev, "admin@example.com", clock.Now())
	if err != nil {
		t.Fatalf("PublishPetitionBody: %v", err)
	}
	if versionID != 0 {
		t.Errorf("versionID = %d, want 0 (nothing minted)", versionID)
	}

	var versionsAfter int
	if err := db.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsAfter); err != nil {
		t.Fatal(err)
	}
	if versionsAfter != versionsBefore {
		t.Errorf("petition_versions count changed: before=%d after=%d, want no change", versionsBefore, versionsAfter)
	}

	var auditCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_published'`).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Errorf("petition_published audit entries = %d, want 0", auditCount)
	}
}

// TestPetitionStore_PublishPetitionBody_mintedWorkingCopyStamped verifies
// that the minted Version's Working Copy is stamped with the actor, the
// time and the digest of the stored bytes (#221), while its Published
// Copy stays unstamped.
func TestPetitionStore_PublishPetitionBody_mintedWorkingCopyStamped(t *testing.T) {
	s, db, clock := newPetitionStagingTestStore(t)

	wc, err := s.GetPetitionWorkingCopy()
	if err != nil {
		t.Fatalf("GetPetitionWorkingCopy: %v", err)
	}
	doc := blocks.PetitionBodyToDocument("Changed for publish")
	newRev, conflict, err := s.EditPetitionBodyOptimistic(doc, wc.Rev, "ignored-hash", "editor@example.com", clock.Now())
	if err != nil || conflict != nil {
		t.Fatalf("EditPetitionBodyOptimistic: rev=%d conflict=%v err=%v", newRev, conflict, err)
	}

	clock.t = clock.t.Add(time.Second)
	versionID, err := s.PublishPetitionBody(newRev, "admin@example.com", clock.Now())
	if err != nil {
		t.Fatalf("PublishPetitionBody: %v", err)
	}
	if versionID == 0 {
		t.Fatal("expected a minted version")
	}

	var workingRaw, workingHash, workingBy string
	var workingAt sql.NullTime
	if err := db.QueryRow(
		`SELECT document, last_saved_hash, last_saved_by, last_saved_at
		 FROM content_documents WHERE entity_type='petition_version' AND entity_id=? AND stage='working' AND locale='en'`,
		versionID,
	).Scan(&workingRaw, &workingHash, &workingBy, &workingAt); err != nil {
		t.Fatalf("read minted working copy: %v", err)
	}
	wantHash := blocks.DocumentDigest([]byte(workingRaw))
	if workingHash != wantHash {
		t.Errorf("minted working copy hash = %q, want digest of the stored bytes %q", workingHash, wantHash)
	}
	if workingBy != "admin@example.com" {
		t.Errorf("minted working copy last_saved_by = %q, want admin@example.com", workingBy)
	}
	if !workingAt.Valid || !workingAt.Time.Equal(clock.Now()) {
		t.Errorf("minted working copy last_saved_at = %v, want %v", workingAt, clock.Now())
	}

	var publishedHash, publishedBy sql.NullString
	if err := db.QueryRow(
		`SELECT last_saved_hash, last_saved_by
		 FROM content_documents WHERE entity_type='petition_version' AND entity_id=? AND stage='published' AND locale='en'`,
		versionID,
	).Scan(&publishedHash, &publishedBy); err != nil {
		t.Fatalf("read minted published copy: %v", err)
	}
	if publishedHash.Valid || publishedBy.Valid {
		t.Errorf("minted published copy should be unstamped, got hash=%v by=%v", publishedHash, publishedBy)
	}
}
