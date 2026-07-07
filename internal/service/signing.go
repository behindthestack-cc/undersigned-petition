package service

import (
	"fmt"
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

// NoticeCooldown is how long to wait before sending another duplicate-submission notice to an email.
const NoticeCooldown = 24 * time.Hour

type signingStore interface {
	CreateSignaturePending(input store.CreateSignatureInput) (sigID int64, err error)
	CreateSignatureBypassed(input store.CreateSignatureInput) (sigID int64, err error)
	FindSignatureByEmail(email string) (*store.SignatureSummary, error)
	ResendPendingConfirmation(sigID int64, email, newTokenHash, newPlainToken string, expiresAt, cooldownSince, now time.Time, locale string) (bool, error)
	EnqueueNoticeSuppressed(email string, kind domain.EmailKind, cooldownSince, now time.Time, locale string) (bool, error)
	GetBypassVerification() (bool, error)
}

type SignCommand struct {
	Name           string
	Email          string
	Country        string
	Profession     string
	Comment        string
	PublishConsent bool
	Locale         string
}

type SigningService struct {
	store signingStore
	clock domain.Clock
}

func NewSigningService(s signingStore, clock domain.Clock) *SigningService {
	return &SigningService{store: s, clock: clock}
}

// Sign creates a new pending Signature or handles duplicate submissions transparently.
// All outcomes return nil (Uniform Sign Response — the page looks identical in every case).
func (s *SigningService) Sign(cmd SignCommand) error {
	now := s.clock.Now()

	existing, err := s.store.FindSignatureByEmail(cmd.Email)
	if err != nil {
		return fmt.Errorf("sign: lookup existing: %w", err)
	}

	if existing != nil {
		return s.handleDuplicate(existing, now, cmd.Locale)
	}

	bypass, err := s.store.GetBypassVerification()
	if err != nil {
		return fmt.Errorf("sign: check bypass: %w", err)
	}
	if bypass {
		return s.createBypassed(cmd, now)
	}

	return s.createPending(cmd, now)
}

func (s *SigningService) createPending(cmd SignCommand, now time.Time) error {
	plain, hashed, err := domain.GenerateToken()
	if err != nil {
		return fmt.Errorf("sign: generate confirmation token: %w", err)
	}
	wPlain, wHashed, err := domain.GenerateToken()
	if err != nil {
		return fmt.Errorf("sign: generate withdrawal token: %w", err)
	}
	_, err = s.store.CreateSignaturePending(store.CreateSignatureInput{
		Name:                 cmd.Name,
		Email:                cmd.Email,
		Country:              cmd.Country,
		Profession:           cmd.Profession,
		Comment:              cmd.Comment,
		PublishConsent:       cmd.PublishConsent,
		Locale:               cmd.Locale,
		CreatedAt:            now,
		TokenHash:            hashed,
		TokenExpiresAt:       now.Add(domain.TokenTTL),
		PlainToken:           plain,
		WithdrawalTokenHash:  wHashed,
		PlainWithdrawalToken: wPlain,
	})
	if err != nil {
		return fmt.Errorf("sign: create pending: %w", err)
	}
	return nil
}

func (s *SigningService) createBypassed(cmd SignCommand, now time.Time) error {
	_, err := s.store.CreateSignatureBypassed(store.CreateSignatureInput{
		Name:           cmd.Name,
		Email:          cmd.Email,
		Country:        cmd.Country,
		Profession:     cmd.Profession,
		Comment:        cmd.Comment,
		PublishConsent: cmd.PublishConsent,
		CreatedAt:      now,
	})
	if err != nil {
		return fmt.Errorf("sign: create bypassed: %w", err)
	}
	return nil
}

func (s *SigningService) handleDuplicate(existing *store.SignatureSummary, now time.Time, locale string) error {
	cooldownSince := now.Add(-NoticeCooldown)

	switch {
	case existing.RejectedAt.Valid:
		if _, err := s.store.EnqueueNoticeSuppressed(existing.Email, domain.EmailAlreadyOnFile, cooldownSince, now, locale); err != nil {
			return fmt.Errorf("sign: enqueue already-on-file: %w", err)
		}

	case existing.Status == string(domain.StatusPending):
		// Resend the confirmation email (new token, suppressed within cooldown).
		plain, hashed, err := domain.GenerateToken()
		if err != nil {
			return fmt.Errorf("sign: generate resend token: %w", err)
		}
		if _, err := s.store.ResendPendingConfirmation(
			existing.ID, existing.Email, hashed, plain,
			now.Add(domain.TokenTTL), cooldownSince, now, locale,
		); err != nil {
			return fmt.Errorf("sign: resend pending: %w", err)
		}

	case existing.Status == string(domain.StatusConfirmed):
		if _, err := s.store.EnqueueNoticeSuppressed(existing.Email, domain.EmailAlreadySigned, cooldownSince, now, locale); err != nil {
			return fmt.Errorf("sign: enqueue already-signed: %w", err)
		}
	}

	return nil // Uniform Sign Response: always return nil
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
