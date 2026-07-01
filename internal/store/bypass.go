package store

import (
	"database/sql"
	"fmt"
	"time"
)

const keyBypassVerification = "bypass_verification"

// GetBypassVerification returns whether the bypass verification feature is enabled.
func (s *PetitionStore) GetBypassVerification() (bool, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, keyBypassVerification).Scan(&value)
	if err != nil {
		return false, nil // not set → disabled
	}
	return value == "1", nil
}

// SetBypassVerification updates the bypass flag and writes an audit log entry.
func (s *PetitionStore) SetBypassVerification(enabled bool, actor string, now time.Time) error {
	value := "0"
	if enabled {
		value = "1"
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	_, err = tx.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		keyBypassVerification, value,
	)
	if err != nil {
		return fmt.Errorf("set bypass: %w", err)
	}

	action := "bypass_enabled"
	if !enabled {
		action = "bypass_disabled"
	}
	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: action}); err != nil {
		return err
	}

	return tx.Commit()
}

// CreateSignatureBypassed creates a confirmed Signature with verification_method='bypassed',
// immediately increments the confirmed_count, and writes a sig_bypassed audit entry — all
// atomically in the same transaction. No tokens or email jobs are created.
func (s *PetitionStore) CreateSignatureBypassed(input CreateSignatureInput) (sigID int64, err error) {
	petitionID, versionID, err := s.CurrentPetitionIDs()
	if err != nil {
		return 0, err
	}

	publishConsent := 0
	if input.PublishConsent {
		publishConsent = 1
	}

	err = s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		res, err := tx.Exec(`
			INSERT INTO signatures
			  (petition_id, petition_version_id, name, email, country, profession, comment,
			   publish_consent, status, verification_method, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'confirmed', 'bypassed', ?)`,
			petitionID, versionID,
			input.Name, input.Email,
			nullableString(input.Country), nullableString(input.Profession), nullableString(input.Comment),
			publishConsent,
			input.CreatedAt,
		)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("insert bypassed signature: %w", err)
		}
		sigID, err = res.LastInsertId()
		if err != nil {
			return AuditEntry{}, err
		}

		if _, err := tx.Exec(
			`UPDATE petitions SET confirmed_count = confirmed_count + 1 WHERE id = ?`, petitionID,
		); err != nil {
			return AuditEntry{}, fmt.Errorf("increment confirmed count: %w", err)
		}

		return AuditEntry{Timestamp: input.CreatedAt, Actor: input.Email, Action: "sig_bypassed", TargetID: &sigID}, nil
	})
	return sigID, err
}
