package service

import (
	"fmt"
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

type confirmationStore interface {
	LookupConfirmationToken(tokenHash string) (store.TokenLookup, error)
	ConfirmSignature(sigID int64, tokenHash string, now time.Time) error
	ReissueConfirmation(sigID int64, email, newTokenHash, newPlainToken string, expiresAt, now time.Time, locale string) error
}

// ConfirmOutcome describes the result of a Confirm call.
type ConfirmOutcome int

const (
	ConfirmOutcomeSuccess          ConfirmOutcome = iota
	ConfirmOutcomeAlreadyConfirmed                // token was already used; sig is confirmed
	ConfirmOutcomeExpired                         // token expired or signature not confirmable
	ConfirmOutcomeInvalid                         // token not found
)

type ConfirmationService struct {
	store confirmationStore
	clock domain.Clock
}

func NewConfirmationService(s confirmationStore, clock domain.Clock) *ConfirmationService {
	return &ConfirmationService{store: s, clock: clock}
}

// Confirm processes a plaintext confirmation token. It returns the outcome so the
// caller can render the correct page.
func (s *ConfirmationService) Confirm(plainToken string) (ConfirmOutcome, error) {
	tokenHash := domain.HashToken(plainToken)
	now := s.clock.Now()

	lookup, err := s.store.LookupConfirmationToken(tokenHash)
	if err != nil {
		return ConfirmOutcomeInvalid, fmt.Errorf("confirm lookup: %w", err)
	}
	if !lookup.Found {
		return ConfirmOutcomeInvalid, nil
	}
	if lookup.UsedAt.Valid {
		if lookup.SigStatus == string(domain.StatusConfirmed) {
			return ConfirmOutcomeAlreadyConfirmed, nil
		}
		return ConfirmOutcomeExpired, nil
	}
	if now.After(lookup.ExpiresAt) {
		return ConfirmOutcomeExpired, nil
	}
	// Rejected signatures are inert — confirm is a no-op that preserves the token
	// so it works after un-reject.
	if lookup.RejectedAt.Valid {
		return ConfirmOutcomeAlreadyConfirmed, nil
	}

	if err := s.store.ConfirmSignature(lookup.SignatureID, tokenHash, now); err != nil {
		return ConfirmOutcomeInvalid, fmt.Errorf("confirm: %w", err)
	}
	return ConfirmOutcomeSuccess, nil
}

// Resend issues a new confirmation token and email for the signature associated with
// the given (expired) token. Returns nil silently for unknown tokens, already-confirmed
// signatures, or rejected signatures to avoid enumeration.
func (s *ConfirmationService) Resend(plainToken string, locale string) error {
	tokenHash := domain.HashToken(plainToken)
	now := s.clock.Now()

	lookup, err := s.store.LookupConfirmationToken(tokenHash)
	if err != nil {
		return fmt.Errorf("resend lookup: %w", err)
	}
	if !lookup.Found || lookup.SigStatus == string(domain.StatusConfirmed) || lookup.RejectedAt.Valid {
		return nil
	}

	newPlain, newHashed, err := domain.GenerateToken()
	if err != nil {
		return fmt.Errorf("resend generate token: %w", err)
	}
	return s.store.ReissueConfirmation(
		lookup.SignatureID,
		lookup.SigEmail,
		newHashed,
		newPlain,
		now.Add(domain.TokenTTL),
		now,
		locale,
	)
}
