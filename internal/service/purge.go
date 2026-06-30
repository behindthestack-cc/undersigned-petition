package service

import (
	"errors"
	"time"

	"petition/internal/domain"
)

// PurgeConfirmPhrase is the exact string the admin must type to authorise a purge.
const PurgeConfirmPhrase = "purge all signatures"

// ErrWrongConfirmPhrase is returned when the typed confirmation phrase does not match.
var ErrWrongConfirmPhrase = errors.New("wrong confirmation phrase")

type purgeStore interface {
	PurgeAllSignatures(actor string, now time.Time) (int, error)
}

// PurgeService provides the admin-initiated PII purge operation.
type PurgeService struct {
	store purgeStore
	clock domain.Clock
}

func NewPurgeService(s purgeStore, clock domain.Clock) *PurgeService {
	return &PurgeService{store: s, clock: clock}
}

// Purge destroys PII for all non-withdrawn signatures and reconciles confirmed counts.
// Returns ErrWrongConfirmPhrase when confirmPhrase != PurgeConfirmPhrase.
func (s *PurgeService) Purge(actor, confirmPhrase string) (int, error) {
	if confirmPhrase != PurgeConfirmPhrase {
		return 0, ErrWrongConfirmPhrase
	}
	return s.store.PurgeAllSignatures(actor, s.clock.Now())
}
