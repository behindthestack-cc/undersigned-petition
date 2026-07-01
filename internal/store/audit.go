package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// AuditEntry is a single row in the audit_log.
type AuditEntry struct {
	Timestamp time.Time
	Actor     string
	Action    string
	TargetID  *int64
	Detail    string // JSON string, may be empty
}

// sqlExecutor is satisfied by both *sql.Tx and *sql.DB.
type sqlExecutor interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// insertAudit is the single implementation of INSERT INTO audit_log.
// It works with both a *sql.Tx (audited mutations) and a *sql.DB (audited reads).
func insertAudit(exec sqlExecutor, e AuditEntry) error {
	_, err := exec.Exec(
		`INSERT INTO audit_log (timestamp, actor, action, target_id, detail) VALUES (?, ?, ?, ?, ?)`,
		e.Timestamp, e.Actor, e.Action, e.TargetID, e.Detail,
	)
	if err != nil {
		return fmt.Errorf("insert audit: %w", err)
	}
	return nil
}

// errBlankEntry is returned when the entry guard rejects an incomplete AuditEntry.
var errBlankEntry = errors.New("audit entry must have non-empty Action, non-empty Actor, and non-zero Timestamp")

// errNoOp is returned from an audited closure to signal that the operation was a
// no-op (idempotent guard, nothing to purge, etc.) — the runner rolls back (safe
// because no mutations were made) and the caller converts this to nil.
var errNoOp = errors.New("store: no-op, skip audit")

// audited runs fn inside a transaction, validates the returned AuditEntry, writes
// it via insertAudit, and commits — all atomically. If fn returns an error, or the
// entry is incomplete, the transaction is rolled back and no row is written.
func (s *PetitionStore) audited(fn func(*sql.Tx) (AuditEntry, error)) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	entry, err := fn(tx)
	if err != nil {
		return err
	}

	if entry.Action == "" || entry.Actor == "" || entry.Timestamp.Equal(time.Time{}) {
		return errBlankEntry
	}

	if err := insertAudit(tx, entry); err != nil {
		return err
	}

	return tx.Commit()
}
