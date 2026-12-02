package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"petition/internal/blocks"
	"petition/internal/domain"
)

func newTestStore(t *testing.T) (*PetitionStore, *sql.DB) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "audit_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	fakeClock := &fakeClock{t: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := Seed(db, fakeClock); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return NewPetitionStore(db), db
}

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

var _ domain.Clock = (*fakeClock)(nil)

var testNow = time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)

// TestAudited_happyPath verifies that the runner commits the work and writes
// exactly one audit row when the closure succeeds.
func TestAudited_happyPath(t *testing.T) {
	s, db := newTestStore(t)

	err := s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		if _, err := tx.Exec(`UPDATE petitions SET open = 0 WHERE id = (SELECT id FROM petitions ORDER BY id LIMIT 1)`); err != nil {
			return AuditEntry{}, err
		}
		return AuditEntry{
			Timestamp: testNow,
			Actor:     "admin@example.com",
			Action:    "petition_closed",
		}, nil
	})
	if err != nil {
		t.Fatalf("audited returned error: %v", err)
	}

	// State change persisted.
	var open int
	db.QueryRow(`SELECT open FROM petitions ORDER BY id LIMIT 1`).Scan(&open) //nolint:errcheck
	if open != 0 {
		t.Errorf("petition open = %d, want 0", open)
	}

	// Exactly one audit row written.
	var count int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_closed'`).Scan(&count) //nolint:errcheck
	if count != 1 {
		t.Errorf("audit_log rows = %d, want 1", count)
	}
}

// TestAudited_workReturnsError verifies that when the closure returns an error,
// the transaction is rolled back and no audit row is written.
func TestAudited_workReturnsError(t *testing.T) {
	s, db := newTestStore(t)

	workErr := errors.New("something went wrong")
	err := s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		// Mutate state inside the tx.
		tx.Exec(`UPDATE petitions SET open = 0 WHERE id = (SELECT id FROM petitions ORDER BY id LIMIT 1)`) //nolint:errcheck
		return AuditEntry{}, workErr
	})
	if err == nil {
		t.Fatal("audited expected error, got nil")
	}
	if !errors.Is(err, workErr) {
		t.Errorf("audited error = %v, want %v", err, workErr)
	}

	// State change rolled back.
	var open int
	db.QueryRow(`SELECT open FROM petitions ORDER BY id LIMIT 1`).Scan(&open) //nolint:errcheck
	if open != 1 {
		t.Errorf("petition open = %d, want 1 (rollback)", open)
	}

	// No audit row written.
	var count int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&count) //nolint:errcheck
	if count != 0 {
		t.Errorf("audit_log rows = %d, want 0", count)
	}
}

// TestAudited_blankEntry verifies that the entry guard rejects an incomplete
// AuditEntry (empty Action), rolls back the tx, and writes no audit row.
func TestAudited_blankEntry(t *testing.T) {
	s, db := newTestStore(t)

	err := s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		tx.Exec(`UPDATE petitions SET open = 0 WHERE id = (SELECT id FROM petitions ORDER BY id LIMIT 1)`) //nolint:errcheck
		return AuditEntry{}, nil                                                                           // blank: zero Timestamp, empty Actor, empty Action
	})
	if err == nil {
		t.Fatal("audited expected entry guard error, got nil")
	}

	// State change rolled back.
	var open int
	db.QueryRow(`SELECT open FROM petitions ORDER BY id LIMIT 1`).Scan(&open) //nolint:errcheck
	if open != 1 {
		t.Errorf("petition open = %d, want 1 (rollback)", open)
	}

	// No audit row written.
	var count int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&count) //nolint:errcheck
	if count != 0 {
		t.Errorf("audit_log rows = %d, want 0", count)
	}
}

// TestRecordFailedLoginWithAudit verifies that a failed login writes exactly one
// login_attempt row and one login_failed audit entry in the same transaction.
func TestRecordFailedLoginWithAudit(t *testing.T) {
	s, db := newTestStore(t)

	err := s.RecordFailedLoginWithAudit("user@example.com", "1.2.3.4", testNow)
	if err != nil {
		t.Fatalf("RecordFailedLoginWithAudit: %v", err)
	}

	// One login_attempt row, succeeded = 0.
	var attempts int
	db.QueryRow(`SELECT COUNT(*) FROM login_attempts WHERE email = ? AND succeeded = 0`, "user@example.com").Scan(&attempts) //nolint:errcheck
	if attempts != 1 {
		t.Errorf("login_attempts rows = %d, want 1", attempts)
	}

	// Exactly one login_failed audit entry.
	var action, actor, detail string
	err = db.QueryRow(
		`SELECT action, actor, detail FROM audit_log WHERE action = 'login_failed'`,
	).Scan(&action, &actor, &detail)
	if err != nil {
		t.Fatalf("query audit_log: %v", err)
	}
	if actor != "user@example.com" {
		t.Errorf("actor = %q, want %q", actor, "user@example.com")
	}
	if detail != `{"ip":"1.2.3.4"}` {
		t.Errorf("detail = %q, want %q", detail, `{"ip":"1.2.3.4"}`)
	}
}

// TestCreateSessionWithAudit verifies that a successful login writes a session row,
// a login_attempt row (succeeded=1), and exactly one login_success audit entry.
func TestCreateSessionWithAudit(t *testing.T) {
	s, db := newTestStore(t)

	// Need a real admin_users row so the sessions FK constraint is satisfied.
	var adminID int64
	err := db.QueryRow(
		`INSERT INTO admin_users (email, password_hash, created_at) VALUES (?, ?, ?) RETURNING id`,
		"admin@example.com", "hash", testNow,
	).Scan(&adminID)
	if err != nil {
		t.Fatalf("insert admin user: %v", err)
	}

	expiresAt := testNow.Add(24 * 3600 * 1e9)
	err = s.CreateSessionWithAudit(adminID, "admin@example.com", "5.6.7.8", "tokenhash", expiresAt, testNow)
	if err != nil {
		t.Fatalf("CreateSessionWithAudit: %v", err)
	}

	// One session row.
	var sessions int
	db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE token_hash = ?`, "tokenhash").Scan(&sessions) //nolint:errcheck
	if sessions != 1 {
		t.Errorf("sessions rows = %d, want 1", sessions)
	}

	// One login_attempt row, succeeded = 1.
	var attempts int
	db.QueryRow(`SELECT COUNT(*) FROM login_attempts WHERE email = ? AND succeeded = 1`, "admin@example.com").Scan(&attempts) //nolint:errcheck
	if attempts != 1 {
		t.Errorf("login_attempts rows = %d, want 1", attempts)
	}

	// Exactly one login_success audit entry.
	var action, actor, detail string
	err = db.QueryRow(
		`SELECT action, actor, detail FROM audit_log WHERE action = 'login_success'`,
	).Scan(&action, &actor, &detail)
	if err != nil {
		t.Fatalf("query audit_log: %v", err)
	}
	if actor != "admin@example.com" {
		t.Errorf("actor = %q, want %q", actor, "admin@example.com")
	}
	if detail != `{"ip":"5.6.7.8"}` {
		t.Errorf("detail = %q, want %q", detail, `{"ip":"5.6.7.8"}`)
	}
}

// TestPublishPetitionBody_targetID verifies that petition publish records the
// new Petition Version id as TargetID in the audit entry.
func TestPublishPetitionBody_targetID(t *testing.T) {
	s, db := newTestStore(t)

	// First save the working copy (no version mint), through the optimistic
	// autosave operation rather than the non-optimistic EditPetitionBody —
	// this test's subject is PublishPetitionBody's audit target_id, not the
	// save path. See #230/#232.
	h := "test-hash"
	newRev, conflict, err := s.EditPetitionBodyOptimistic(blocks.PetitionBodyToDocument("new body text"), 1, h, "admin@example.com", testNow)
	if err != nil {
		t.Fatalf("EditPetitionBodyOptimistic: %v", err)
	}
	if conflict != nil {
		t.Fatalf("EditPetitionBodyOptimistic: unexpected conflict")
	}

	// Now publish (mints a version)
	versionID, err := s.PublishPetitionBody(newRev, "admin@example.com", testNow)
	if err != nil {
		t.Fatalf("PublishPetitionBody: %v", err)
	}
	if versionID == 0 {
		t.Fatal("versionID must be non-zero")
	}

	var action, actor string
	var targetID sql.NullInt64
	err = db.QueryRow(
		`SELECT action, actor, target_id FROM audit_log WHERE action = 'petition_published'`,
	).Scan(&action, &actor, &targetID)
	if err != nil {
		t.Fatalf("query audit_log: %v", err)
	}
	if actor != "admin@example.com" {
		t.Errorf("actor = %q, want %q", actor, "admin@example.com")
	}
	if !targetID.Valid || targetID.Int64 != versionID {
		t.Errorf("target_id = %v, want %d", targetID, versionID)
	}
}

// TestPurgeAllSignatures_writesAuditEntry verifies that PurgeAllSignatures writes
// a single purge_pii audit entry with the purge count in the detail JSON.
func TestPurgeAllSignatures_writesAuditEntry(t *testing.T) {
	s, db := newTestStore(t)

	// Insert a signature with PII so there is something to purge.
	var petitionID int64
	db.QueryRow(`SELECT id FROM petitions ORDER BY id LIMIT 1`).Scan(&petitionID) //nolint:errcheck
	var versionID int64
	db.QueryRow(`SELECT id FROM petition_versions WHERE petition_id = ? ORDER BY id LIMIT 1`, petitionID).Scan(&versionID) //nolint:errcheck

	_, err := db.Exec(`
		INSERT INTO signatures (petition_id, petition_version_id, name, email, country, profession, comment,
		    publish_consent, status, verification_method, created_at)
		VALUES (?, ?, 'Alice', 'alice@example.com', NULL, NULL, NULL, 0, 'confirmed', 'email', ?)`,
		petitionID, versionID, testNow,
	)
	if err != nil {
		t.Fatalf("insert sig: %v", err)
	}
	// Seed the confirmed_count so decrement has something to work with.
	db.Exec(`UPDATE petitions SET confirmed_count = 1 WHERE id = ?`, petitionID) //nolint:errcheck

	purged, err := s.PurgeAllSignatures("admin@example.com", testNow)
	if err != nil {
		t.Fatalf("PurgeAllSignatures: %v", err)
	}
	if purged != 1 {
		t.Errorf("purged = %d, want 1", purged)
	}

	var action, actor, detail string
	err = db.QueryRow(
		`SELECT action, actor, detail FROM audit_log WHERE action = 'purge_pii'`,
	).Scan(&action, &actor, &detail)
	if err != nil {
		t.Fatalf("query audit_log: %v", err)
	}
	if actor != "admin@example.com" {
		t.Errorf("actor = %q, want %q", actor, "admin@example.com")
	}
	want := fmt.Sprintf(`{"purged":%d}`, purged)
	if detail != want {
		t.Errorf("detail = %q, want %q", detail, want)
	}
}

// TestPurgeAllSignatures_zeroEligible verifies that PurgeAllSignatures returns (0, nil)
// and writes no audit entry when there are no signatures with PII.
func TestPurgeAllSignatures_zeroEligible(t *testing.T) {
	s, db := newTestStore(t)

	purged, err := s.PurgeAllSignatures("admin@example.com", testNow)
	if err != nil {
		t.Fatalf("PurgeAllSignatures: %v", err)
	}
	if purged != 0 {
		t.Errorf("purged = %d, want 0", purged)
	}

	var count int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&count) //nolint:errcheck
	if count != 0 {
		t.Errorf("audit_log rows = %d, want 0", count)
	}
}
