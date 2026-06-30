package service

import (
	"fmt"
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

type withdrawalStore interface {
	LookupWithdrawalToken(tokenHash string) (store.WithdrawalLookup, error)
	WithdrawSignature(sigID, petitionID int64, wasConfirmed bool, now time.Time) error
}

// WithdrawOutcome describes the result of a Withdraw call.
type WithdrawOutcome int

const (
	WithdrawOutcomeSuccess   WithdrawOutcome = iota
	WithdrawOutcomeAlready                   // already withdrawn (PII already gone)
	WithdrawOutcomeInvalid                   // unknown token
)

type WithdrawalService struct {
	store withdrawalStore
	clock domain.Clock
}

func NewWithdrawalService(s withdrawalStore, clock domain.Clock) *WithdrawalService {
	return &WithdrawalService{store: s, clock: clock}
}

// Withdraw purges the PII for the signature associated with the given plaintext withdrawal token.
func (s *WithdrawalService) Withdraw(plainToken string) (WithdrawOutcome, error) {
	tokenHash := domain.HashToken(plainToken)
	now := s.clock.Now()

	lookup, err := s.store.LookupWithdrawalToken(tokenHash)
	if err != nil {
		return WithdrawOutcomeInvalid, fmt.Errorf("withdraw lookup: %w", err)
	}
	if !lookup.Found {
		return WithdrawOutcomeInvalid, nil
	}
	if lookup.AlreadyGone {
		return WithdrawOutcomeAlready, nil
	}

	wasConfirmed := lookup.SigStatus == string(domain.StatusConfirmed)
	if err := s.store.WithdrawSignature(lookup.SignatureID, lookup.PetitionID, wasConfirmed, now); err != nil {
		return WithdrawOutcomeInvalid, fmt.Errorf("withdraw: %w", err)
	}
	return WithdrawOutcomeSuccess, nil
}
