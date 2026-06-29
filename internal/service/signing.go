package service

import (
	"fmt"
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

type signingStore interface {
	CurrentPetitionIDs() (petitionID, versionID int64, err error)
	CreateSignaturePending(input store.CreateSignatureInput) (sigID int64, err error)
}

type SignCommand struct {
	Name           string
	Email          string
	Country        string
	Profession     string
	Comment        string
	PublishConsent bool
}

type SigningService struct {
	store signingStore
	clock domain.Clock
}

func NewSigningService(s signingStore, clock domain.Clock) *SigningService {
	return &SigningService{store: s, clock: clock}
}

func (s *SigningService) Sign(cmd SignCommand) error {
	plain, hashed, err := domain.GenerateToken()
	if err != nil {
		return fmt.Errorf("sign: %w", err)
	}

	now := s.clock.Now()
	_, err = s.store.CreateSignaturePending(store.CreateSignatureInput{
		Name:           cmd.Name,
		Email:          cmd.Email,
		Country:        cmd.Country,
		Profession:     cmd.Profession,
		Comment:        cmd.Comment,
		PublishConsent: cmd.PublishConsent,
		CreatedAt:      now,
		TokenHash:      hashed,
		TokenExpiresAt: now.Add(domain.TokenTTL),
		PlainToken:     plain,
	})
	if err != nil {
		return fmt.Errorf("sign: %w", err)
	}
	return nil
}

// RetryDelay returns the delay before the next retry attempt based on attempt count.
func RetryDelay(attempts int) time.Duration {
	switch {
	case attempts <= 1:
		return time.Minute
	case attempts <= 3:
		return 5 * time.Minute
	default:
		return 30 * time.Minute
	}
}
