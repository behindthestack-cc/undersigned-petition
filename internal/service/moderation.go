package service

import (
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

type moderationStore interface {
	PublishSignature(sigID int64, actor string, now time.Time) error
	UnpublishSignature(sigID int64, actor string, now time.Time) error
	RejectSignature(sigID int64, actor string, now time.Time) error
	UnrejectSignature(sigID int64, actor string, now time.Time) error
	ListPublishedNames(page, perPage int) ([]store.PublishedName, int, error)
}

// ModerationService exposes admin moderation actions on individual signatures.
type ModerationService struct {
	store moderationStore
	clock domain.Clock
}

func NewModerationService(s moderationStore, clock domain.Clock) *ModerationService {
	return &ModerationService{store: s, clock: clock}
}

func (s *ModerationService) Publish(sigID int64, actor string) error {
	return s.store.PublishSignature(sigID, actor, s.clock.Now())
}

func (s *ModerationService) Unpublish(sigID int64, actor string) error {
	return s.store.UnpublishSignature(sigID, actor, s.clock.Now())
}

func (s *ModerationService) Reject(sigID int64, actor string) error {
	return s.store.RejectSignature(sigID, actor, s.clock.Now())
}

func (s *ModerationService) Unreject(sigID int64, actor string) error {
	return s.store.UnrejectSignature(sigID, actor, s.clock.Now())
}

func (s *ModerationService) ListPublishedNames(page, perPage int) ([]store.PublishedName, int, error) {
	return s.store.ListPublishedNames(page, perPage)
}
