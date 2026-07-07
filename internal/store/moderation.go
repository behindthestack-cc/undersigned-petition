package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"petition/internal/domain"
)

var ErrNoConsent = errors.New("signature lacks publish consent")
var ErrSigNotFound = errors.New("signature not found")
var ErrPending = errors.New("signature is not yet confirmed")
var ErrRejected = errors.New("signature is rejected")

type PublishReason string

const (
	PublishReasonNoConsent PublishReason = "no-consent"
	PublishReasonPending   PublishReason = "pending"
	PublishReasonRejected  PublishReason = "rejected"
)

// Publishable returns true if the signature meets all publish conditions,
// plus a machine-readable reason when it does not.
func Publishable(consent bool, status string, rejectedAt sql.NullTime) (bool, PublishReason) {
	if !consent {
		return false, PublishReasonNoConsent
	}
	if status != "confirmed" {
		return false, PublishReasonPending
	}
	if rejectedAt.Valid {
		return false, PublishReasonRejected
	}
	return true, ""
}

// PublishSignature sets published=1 iff Publishable returns true,
// and writes an audit entry.
func (s *PetitionStore) PublishSignature(sigID int64, actor string, now time.Time) error {
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		var consent bool
		var status string
		var rejectedAt sql.NullTime
		err := tx.QueryRow(
			`SELECT publish_consent, status, rejected_at
			 FROM signatures WHERE id = ? AND email IS NOT NULL`, sigID,
		).Scan(&consent, &status, &rejectedAt)
		if err == sql.ErrNoRows {
			return AuditEntry{}, ErrSigNotFound
		}
		if err != nil {
			return AuditEntry{}, fmt.Errorf("publish: check consent: %w", err)
		}
		pub, reason := Publishable(consent, status, rejectedAt)
		if !pub {
			switch reason {
			case PublishReasonNoConsent:
				return AuditEntry{}, ErrNoConsent
			case PublishReasonPending:
				return AuditEntry{}, ErrPending
			case PublishReasonRejected:
				return AuditEntry{}, ErrRejected
			}
		}
		if _, err := tx.Exec(`UPDATE signatures SET published = 1 WHERE id = ?`, sigID); err != nil {
			return AuditEntry{}, fmt.Errorf("publish: update: %w", err)
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: "sig_published", TargetID: &sigID}, nil
	})
}

// UnpublishSignature clears published and writes an audit entry.
func (s *PetitionStore) UnpublishSignature(sigID int64, actor string, now time.Time) error {
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		res, err := tx.Exec(`UPDATE signatures SET published = 0 WHERE id = ? AND email IS NOT NULL`, sigID)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("unpublish: update: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return AuditEntry{}, ErrSigNotFound
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: "sig_unpublished", TargetID: &sigID}, nil
	})
}

// RejectSignature soft-deletes the signature: sets rejected_at, clears published,
// decrements confirmed_count if the signature was confirmed (and not already rejected),
// and writes an audit entry.
func (s *PetitionStore) RejectSignature(sigID int64, actor string, now time.Time) error {
	err := s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		var currentStatus string
		var petitionID int64
		var rejectedAt sql.NullTime
		err := tx.QueryRow(
			`SELECT status, petition_id, rejected_at
			 FROM signatures WHERE id = ? AND email IS NOT NULL`, sigID,
		).Scan(&currentStatus, &petitionID, &rejectedAt)
		if err == sql.ErrNoRows {
			return AuditEntry{}, ErrSigNotFound
		}
		if err != nil {
			return AuditEntry{}, fmt.Errorf("reject: query: %w", err)
		}
		if rejectedAt.Valid {
			return AuditEntry{}, errNoOp
		}
		if _, err := tx.Exec(`UPDATE signatures SET rejected_at = ?, published = 0 WHERE id = ?`, now, sigID); err != nil {
			return AuditEntry{}, fmt.Errorf("reject: update: %w", err)
		}
		if currentStatus == "confirmed" {
			if _, err := tx.Exec(
				`UPDATE petitions SET confirmed_count = MAX(0, confirmed_count - 1) WHERE id = ?`, petitionID,
			); err != nil {
				return AuditEntry{}, fmt.Errorf("reject: decrement count: %w", err)
			}
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: "sig_rejected", TargetID: &sigID}, nil
	})
	if errors.Is(err, errNoOp) {
		return nil
	}
	return err
}

// UnrejectSignature reverses a rejection: clears rejected_at, restores published=0,
// increments confirmed_count iff the signature was confirmed (status = 'confirmed'),
// and writes an audit entry.
func (s *PetitionStore) UnrejectSignature(sigID int64, actor string, now time.Time) error {
	err := s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		var currentStatus string
		var petitionID int64
		var rejectedAt sql.NullTime
		err := tx.QueryRow(
			`SELECT status, petition_id, rejected_at FROM signatures WHERE id = ? AND email IS NOT NULL`, sigID,
		).Scan(&currentStatus, &petitionID, &rejectedAt)
		if err == sql.ErrNoRows {
			return AuditEntry{}, ErrSigNotFound
		}
		if err != nil {
			return AuditEntry{}, fmt.Errorf("unreject: query: %w", err)
		}
		if !rejectedAt.Valid {
			return AuditEntry{}, errNoOp
		}

		if _, err := tx.Exec(`UPDATE signatures SET rejected_at = NULL WHERE id = ?`, sigID); err != nil {
			return AuditEntry{}, fmt.Errorf("unreject: update: %w", err)
		}
		if currentStatus == "confirmed" {
			if _, err := tx.Exec(
				`UPDATE petitions SET confirmed_count = confirmed_count + 1 WHERE id = ?`, petitionID,
			); err != nil {
				return AuditEntry{}, fmt.Errorf("unreject: increment count: %w", err)
			}
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: "sig_unrejected", TargetID: &sigID}, nil
	})
	if errors.Is(err, errNoOp) {
		return nil
	}
	return err
}

// ListPublishedNames returns the paginated public names list (consent + published + confirmed).
func (s *PetitionStore) ListPublishedNames(page, perPage int) ([]domain.PublicSignature, int, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}

	const base = `FROM signatures WHERE publish_consent = 1 AND published = 1 AND status = 'confirmed' AND rejected_at IS NULL AND email IS NOT NULL`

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

	var names []domain.PublicSignature
	for rows.Next() {
		var n domain.PublicSignature
		if err := rows.Scan(&n.Name, &n.Country, &n.Profession, &n.Comment); err != nil {
			return nil, 0, fmt.Errorf("scan published name: %w", err)
		}
		names = append(names, n)
	}
	return names, total, rows.Err()
}
