package store

import (
	"database/sql"
	"fmt"
	"time"
)

const keyFallbackChain = "fallback_chain"

// GetFallbackChain returns the raw fallback chain value from settings,
// or an empty string if not set.
func (s *PetitionStore) GetFallbackChain() (string, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, keyFallbackChain).Scan(&value)
	if err != nil {
		return "", nil
	}
	return value, nil
}

// SetFallbackChain writes the raw chain value and an audit entry in one transaction.
func (s *PetitionStore) SetFallbackChain(value, actor string, now time.Time) error {
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		if _, err := tx.Exec(
			`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			keyFallbackChain, value,
		); err != nil {
			return AuditEntry{}, fmt.Errorf("set fallback chain: %w", err)
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: "fallback_chain_changed"}, nil
	})
}
