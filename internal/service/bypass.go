package service

import (
	"time"

	"petition/internal/domain"
)

type bypassStore interface {
	GetBypassVerification() (bool, error)
	SetBypassVerification(enabled bool, actor string, now time.Time) error
}

// BypassService manages the Verification Bypass toggle.
type BypassService struct {
	store bypassStore
	clock domain.Clock
}

func NewBypassService(s bypassStore, clock domain.Clock) *BypassService {
	return &BypassService{store: s, clock: clock}
}

func (s *BypassService) GetBypassVerification() (bool, error) {
	return s.store.GetBypassVerification()
}

func (s *BypassService) Enable(actor string) error {
	return s.store.SetBypassVerification(true, actor, s.clock.Now())
}

func (s *BypassService) Disable(actor string) error {
	return s.store.SetBypassVerification(false, actor, s.clock.Now())
}
