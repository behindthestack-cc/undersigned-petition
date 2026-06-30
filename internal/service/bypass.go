package service

import (
	"time"

	"petition/internal/domain"
)

type bypassStoreIface interface {
	GetBypassVerification() (bool, error)
	SetBypassVerification(enabled bool, actor string, now time.Time) error
}

// BypassService manages the Verification Bypass toggle.
type BypassService struct {
	store bypassStoreIface
	clock domain.Clock
}

func NewBypassService(s bypassStoreIface, clock domain.Clock) *BypassService {
	return &BypassService{store: s, clock: clock}
}

func (s *BypassService) GetBypassVerification() (bool, error) {
	return s.store.GetBypassVerification()
}

// Toggle flips the bypass state and returns the new state.
func (s *BypassService) Toggle(actor string) (bool, error) {
	current, err := s.store.GetBypassVerification()
	if err != nil {
		return false, err
	}
	next := !current
	if err := s.store.SetBypassVerification(next, actor, s.clock.Now()); err != nil {
		return false, err
	}
	return next, nil
}

// Enable turns bypass on.
func (s *BypassService) Enable(actor string) error {
	return s.store.SetBypassVerification(true, actor, s.clock.Now())
}

// Disable turns bypass off.
func (s *BypassService) Disable(actor string) error {
	return s.store.SetBypassVerification(false, actor, s.clock.Now())
}
