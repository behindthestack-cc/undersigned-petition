package store

import (
	"errors"
	"fmt"
	"time"

	"database/sql"
)

// PurgeAllSignatures purges PII from all non-withdrawn signatures atomically.
// For each eligible signature it: clears name/email/country/profession/comment, inserts a Tombstone,
// and decrements the petition's confirmed_count if the signature was confirmed.
// A single audit_log entry with the purge row count is written at the end.
// Returns the number of signatures purged.
func (s *PetitionStore) PurgeAllSignatures(actor string, now time.Time) (int, error) {
	var count int
	err := s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		type sigRow struct {
			id         int64
			petitionID int64
			status     string
		}

		rows, err := tx.Query(`SELECT id, petition_id, status FROM signatures WHERE email IS NOT NULL`)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("purge: select eligible: %w", err)
		}
		var eligible []sigRow
		for rows.Next() {
			var r sigRow
			if err := rows.Scan(&r.id, &r.petitionID, &r.status); err != nil {
				rows.Close()
				return AuditEntry{}, fmt.Errorf("purge: scan: %w", err)
			}
			eligible = append(eligible, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return AuditEntry{}, fmt.Errorf("purge: rows: %w", err)
		}

		if len(eligible) == 0 {
			return AuditEntry{}, errNoOp
		}

		confirmedDecrement := map[int64]int{}

		for _, r := range eligible {
			if _, err := tx.Exec(`
				UPDATE signatures SET
					name = '', email = NULL, country = NULL, profession = NULL, comment = NULL,
					publish_consent = 0, published = 0
				WHERE id = ?`, r.id,
			); err != nil {
				return AuditEntry{}, fmt.Errorf("purge: update sig %d: %w", r.id, err)
			}

			if _, err := tx.Exec(
				`INSERT INTO tombstones (petition_id, removed_at) VALUES (?, ?)`, r.petitionID, now,
			); err != nil {
				return AuditEntry{}, fmt.Errorf("purge: insert tombstone: %w", err)
			}

			if r.status == "confirmed" {
				confirmedDecrement[r.petitionID]++
			}
		}

		for petitionID, dec := range confirmedDecrement {
			if _, err := tx.Exec(
				`UPDATE petitions SET confirmed_count = MAX(0, confirmed_count - ?) WHERE id = ?`, dec, petitionID,
			); err != nil {
				return AuditEntry{}, fmt.Errorf("purge: decrement count: %w", err)
			}
		}

		count = len(eligible)
		detail := fmt.Sprintf(`{"purged":%d}`, count)
		return AuditEntry{Timestamp: now, Actor: actor, Action: "purge_pii", Detail: detail}, nil
	})
	if errors.Is(err, errNoOp) {
		return 0, nil
	}
	return count, err
}
