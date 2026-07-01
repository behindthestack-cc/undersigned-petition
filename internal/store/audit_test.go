package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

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
		return AuditEntry{}, nil // blank: zero Timestamp, empty Actor, empty Action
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
