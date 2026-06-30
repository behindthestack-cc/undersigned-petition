package store

import (
	"database/sql"
	"fmt"
	"time"
)

// AdminUser represents a row in admin_users.
type AdminUser struct {
	ID           int64
	Email        string
	PasswordHash string
	CreatedAt    time.Time
}

// AuditEntry is a single row in the audit_log.
type AuditEntry struct {
	Timestamp time.Time
	Actor     string
	Action    string
	TargetID  *int64
	Detail    string // JSON string, may be empty
}

// GetAdminByEmail returns the AdminUser for the given email, or nil if not found.
func (s *PetitionStore) GetAdminByEmail(email string) (*AdminUser, error) {
	var u AdminUser
	err := s.db.QueryRow(
		`SELECT id, email, password_hash, created_at FROM admin_users WHERE email = ?`, email,
	).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get admin by email: %w", err)
	}
	return &u, nil
}

// SeedAdmin inserts a single admin user if the table is empty.
// Called on startup with credentials from the environment.
func SeedAdmin(db *sql.DB, email, passwordHash string, now time.Time) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM admin_users`).Scan(&count); err != nil {
		return fmt.Errorf("count admin users: %w", err)
	}
	if count > 0 {
		return nil
	}

	_, err = tx.Exec(
		`INSERT INTO admin_users (email, password_hash, created_at) VALUES (?, ?, ?)`,
		email, passwordHash, now,
	)
	if err != nil {
		return fmt.Errorf("seed admin user: %w", err)
	}
	return tx.Commit()
}

// RecentFailedLoginInfo returns the count of failed logins since `since` and the time of the most recent one.
// lastAttempt is zero-value if there are no failures in that window.
func (s *PetitionStore) RecentFailedLoginInfo(email string, since time.Time) (count int, lastAttempt time.Time, err error) {
	// Fetch the most recent failed attempt separately to avoid aggregate datetime scan issues.
	if err := s.db.QueryRow(`
		SELECT COUNT(*) FROM login_attempts
		WHERE email = ? AND succeeded = 0 AND attempted_at > ?`,
		email, since,
	).Scan(&count); err != nil {
		return 0, time.Time{}, fmt.Errorf("count failed logins: %w", err)
	}
	if count == 0 {
		return 0, time.Time{}, nil
	}
	if err := s.db.QueryRow(`
		SELECT attempted_at FROM login_attempts
		WHERE email = ? AND succeeded = 0 AND attempted_at > ?
		ORDER BY attempted_at DESC LIMIT 1`,
		email, since,
	).Scan(&lastAttempt); err != nil {
		return 0, time.Time{}, fmt.Errorf("last failed login: %w", err)
	}
	return count, lastAttempt, nil
}

// RecordFailedLoginWithAudit records a failed login attempt and writes an audit entry in one transaction.
func (s *PetitionStore) RecordFailedLoginWithAudit(email, ip string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if _, err = tx.Exec(
		`INSERT INTO login_attempts (email, ip, succeeded, attempted_at) VALUES (?, ?, 0, ?)`,
		email, ip, now,
	); err != nil {
		return fmt.Errorf("record failed login: %w", err)
	}

	if _, err = tx.Exec(
		`INSERT INTO audit_log (timestamp, actor, action, target_id, detail) VALUES (?, ?, 'login_failed', NULL, ?)`,
		now, email, `{"ip":"`+ip+`"}`,
	); err != nil {
		return fmt.Errorf("audit failed login: %w", err)
	}

	return tx.Commit()
}

// CreateSessionWithAudit creates a session and records a successful login in the audit log, atomically.
func (s *PetitionStore) CreateSessionWithAudit(adminID int64, email, ip, tokenHash string, expiresAt, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if _, err = tx.Exec(
		`INSERT INTO sessions (admin_id, token_hash, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		adminID, tokenHash, now, expiresAt,
	); err != nil {
		return fmt.Errorf("create session: %w", err)
	}

	if _, err = tx.Exec(
		`INSERT INTO login_attempts (email, ip, succeeded, attempted_at) VALUES (?, ?, 1, ?)`,
		email, ip, now,
	); err != nil {
		return fmt.Errorf("record successful login: %w", err)
	}

	if _, err = tx.Exec(
		`INSERT INTO audit_log (timestamp, actor, action, target_id, detail) VALUES (?, ?, 'login_success', NULL, ?)`,
		now, email, `{"ip":"`+ip+`"}`,
	); err != nil {
		return fmt.Errorf("audit login success: %w", err)
	}

	return tx.Commit()
}

// ValidateSession returns the admin email for a valid, unexpired session token hash.
// Returns empty string if the session is not found or expired.
func (s *PetitionStore) ValidateSession(tokenHash string, now time.Time) (string, error) {
	var email string
	err := s.db.QueryRow(`
		SELECT u.email
		FROM sessions s
		JOIN admin_users u ON u.id = s.admin_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, now,
	).Scan(&email)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("validate session: %w", err)
	}
	return email, nil
}

// DeleteSession removes a session by token hash (logout).
func (s *PetitionStore) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// WriteAuditLog appends a single audit entry (for use outside of login flows).
func (s *PetitionStore) WriteAuditLog(entry AuditEntry) error {
	_, err := s.db.Exec(
		`INSERT INTO audit_log (timestamp, actor, action, target_id, detail) VALUES (?, ?, ?, ?, ?)`,
		entry.Timestamp, entry.Actor, entry.Action, entry.TargetID, entry.Detail,
	)
	if err != nil {
		return fmt.Errorf("write audit log: %w", err)
	}
	return nil
}

// AuditLogsForActor returns all audit log entries for a given actor, newest first.
func (s *PetitionStore) AuditLogsForActor(actor string) ([]AuditEntry, error) {
	rows, err := s.db.Query(
		`SELECT timestamp, actor, action, target_id, detail FROM audit_log WHERE actor = ? ORDER BY id DESC`,
		actor,
	)
	if err != nil {
		return nil, fmt.Errorf("audit logs for actor: %w", err)
	}
	defer rows.Close()

	var entries []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var targetID sql.NullInt64
		var detail sql.NullString
		if err := rows.Scan(&e.Timestamp, &e.Actor, &e.Action, &targetID, &detail); err != nil {
			return nil, fmt.Errorf("scan audit entry: %w", err)
		}
		if targetID.Valid {
			v := targetID.Int64
			e.TargetID = &v
		}
		e.Detail = detail.String
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
