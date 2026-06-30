package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var ErrNoConsent = errors.New("signature lacks publish consent")
var ErrSigNotFound = errors.New("signature not found")

// PublishedName is a row in the public names list.
type PublishedName struct {
	Name       string
	Country    string
	Profession string
	Comment    string
}

// PublishSignature sets published=1 iff publish_consent=1 and writes an audit entry.
func (s *PetitionStore) PublishSignature(sigID int64, actor string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	var consent int
	err = tx.QueryRow(`SELECT publish_consent FROM signatures WHERE id = ? AND email IS NOT NULL`, sigID).Scan(&consent)
	if err == sql.ErrNoRows {
		return ErrSigNotFound
	}
	if err != nil {
		return fmt.Errorf("publish: check consent: %w", err)
	}
	if consent == 0 {
		return ErrNoConsent
	}

	if _, err := tx.Exec(`UPDATE signatures SET published = 1 WHERE id = ?`, sigID); err != nil {
		return fmt.Errorf("publish: update: %w", err)
	}
	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: "sig_published", TargetID: &sigID}); err != nil {
		return err
	}
	return tx.Commit()
}

// UnpublishSignature clears published and writes an audit entry.
func (s *PetitionStore) UnpublishSignature(sigID int64, actor string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	res, err := tx.Exec(`UPDATE signatures SET published = 0 WHERE id = ? AND email IS NOT NULL`, sigID)
	if err != nil {
		return fmt.Errorf("unpublish: update: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSigNotFound
	}
	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: "sig_unpublished", TargetID: &sigID}); err != nil {
		return err
	}
	return tx.Commit()
}

// RejectSignature soft-deletes the signature: sets status='rejected', clears published,
// decrements confirmed_count if the signature was confirmed, and writes an audit entry.
func (s *PetitionStore) RejectSignature(sigID int64, actor string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	var currentStatus string
	var petitionID int64
	err = tx.QueryRow(
		`SELECT status, petition_id FROM signatures WHERE id = ? AND email IS NOT NULL`, sigID,
	).Scan(&currentStatus, &petitionID)
	if err == sql.ErrNoRows {
		return ErrSigNotFound
	}
	if err != nil {
		return fmt.Errorf("reject: query: %w", err)
	}
	if currentStatus == "rejected" {
		return nil // idempotent
	}

	if _, err := tx.Exec(`UPDATE signatures SET status = 'rejected', published = 0 WHERE id = ?`, sigID); err != nil {
		return fmt.Errorf("reject: update: %w", err)
	}
	if currentStatus == "confirmed" {
		if _, err := tx.Exec(
			`UPDATE petitions SET confirmed_count = MAX(0, confirmed_count - 1) WHERE id = ?`, petitionID,
		); err != nil {
			return fmt.Errorf("reject: decrement count: %w", err)
		}
	}
	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: "sig_rejected", TargetID: &sigID}); err != nil {
		return err
	}
	return tx.Commit()
}

// UnrejectSignature reverses a rejection. It infers the pre-rejection status from
// whether a used confirmation token exists (confirmed) or not (pending).
func (s *PetitionStore) UnrejectSignature(sigID int64, actor string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	var currentStatus string
	var petitionID int64
	err = tx.QueryRow(
		`SELECT status, petition_id FROM signatures WHERE id = ? AND email IS NOT NULL`, sigID,
	).Scan(&currentStatus, &petitionID)
	if err == sql.ErrNoRows {
		return ErrSigNotFound
	}
	if err != nil {
		return fmt.Errorf("unreject: query: %w", err)
	}
	if currentStatus != "rejected" {
		return nil // idempotent
	}

	// Infer pre-rejection status from confirmation history.
	var usedTokens int
	if err := tx.QueryRow(
		`SELECT COUNT(*) FROM confirmation_tokens WHERE signature_id = ? AND used_at IS NOT NULL`, sigID,
	).Scan(&usedTokens); err != nil {
		return fmt.Errorf("unreject: check tokens: %w", err)
	}

	restoreStatus := "pending"
	if usedTokens > 0 {
		restoreStatus = "confirmed"
	}

	if _, err := tx.Exec(`UPDATE signatures SET status = ? WHERE id = ?`, restoreStatus, sigID); err != nil {
		return fmt.Errorf("unreject: update: %w", err)
	}
	if restoreStatus == "confirmed" {
		if _, err := tx.Exec(
			`UPDATE petitions SET confirmed_count = confirmed_count + 1 WHERE id = ?`, petitionID,
		); err != nil {
			return fmt.Errorf("unreject: increment count: %w", err)
		}
	}
	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: "sig_unrejected", TargetID: &sigID}); err != nil {
		return err
	}
	return tx.Commit()
}

// ListPublishedNames returns the paginated public names list (consent + published + confirmed).
func (s *PetitionStore) ListPublishedNames(page, perPage int) ([]PublishedName, int, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}

	const base = `FROM signatures WHERE publish_consent = 1 AND published = 1 AND status = 'confirmed' AND email IS NOT NULL`

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) ` + base).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count published names: %w", err)
	}

	rows, err := s.db.Query(
		`SELECT COALESCE(name,''), COALESCE(country,''), COALESCE(profession,''), COALESCE(comment,'') `+
			base+` ORDER BY id DESC LIMIT ? OFFSET ?`,
		perPage, (page-1)*perPage,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list published names: %w", err)
	}
	defer rows.Close()

	var names []PublishedName
	for rows.Next() {
		var n PublishedName
		if err := rows.Scan(&n.Name, &n.Country, &n.Profession, &n.Comment); err != nil {
			return nil, 0, fmt.Errorf("scan published name: %w", err)
		}
		names = append(names, n)
	}
	return names, total, rows.Err()
}

// writeAuditTx writes a single audit_log entry inside an existing transaction.
func writeAuditTx(tx *sql.Tx, e AuditEntry) error {
	_, err := tx.Exec(
		`INSERT INTO audit_log (timestamp, actor, action, target_id, detail) VALUES (?, ?, ?, ?, ?)`,
		e.Timestamp, e.Actor, e.Action, e.TargetID, e.Detail,
	)
	if err != nil {
		return fmt.Errorf("write audit: %w", err)
	}
	return nil
}
