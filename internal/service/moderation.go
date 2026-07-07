package service

import (
	"errors"
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

type moderationStore interface {
	PublishSignature(sigID int64, actor string, now time.Time) error
	UnpublishSignature(sigID int64, actor string, now time.Time) error
	RejectSignature(sigID int64, actor string, now time.Time) error
	UnrejectSignature(sigID int64, actor string, now time.Time) error
	ListPublishedNames(page, perPage int) ([]domain.PublicSignature, int, error)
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

func (s *ModerationService) ListPublishedNames(page, perPage int) ([]domain.PublicSignature, int, error) {
	return s.store.ListPublishedNames(page, perPage)
}

// BulkPublish publishes all consenting IDs and returns (published, skipped) counts.
// Consent-less rows are skipped (not an error); other errors abort the remaining ids.
func (s *ModerationService) BulkPublish(ids []int64, actor string) (published, skipped int, err error) {
	now := s.clock.Now()
	for _, id := range ids {
		if e := s.store.PublishSignature(id, actor, now); e != nil {
			if errors.Is(e, store.ErrNoConsent) || errors.Is(e, store.ErrPending) || errors.Is(e, store.ErrRejected) || errors.Is(e, store.ErrSigNotFound) {
				skipped++
				continue
			}
			return published, skipped, e
		}
		published++
	}
	return
}

// BulkUnpublish clears published on all given IDs and returns (unpublished, skipped) counts.
func (s *ModerationService) BulkUnpublish(ids []int64, actor string) (processed, skipped int, err error) {
	now := s.clock.Now()
	for _, id := range ids {
		if e := s.store.UnpublishSignature(id, actor, now); e != nil {
			if errors.Is(e, store.ErrSigNotFound) {
				skipped++
				continue
			}
			return processed, skipped, e
		}
		processed++
	}
	return
}

// BulkReject rejects all given IDs and returns (processed, skipped) counts.
func (s *ModerationService) BulkReject(ids []int64, actor string) (processed, skipped int, err error) {
	now := s.clock.Now()
	for _, id := range ids {
		if e := s.store.RejectSignature(id, actor, now); e != nil {
			if errors.Is(e, store.ErrSigNotFound) {
				skipped++
				continue
			}
			return processed, skipped, e
		}
		processed++
	}
	return
}

// BulkUnreject un-rejects all given IDs and returns (processed, skipped) counts.
func (s *ModerationService) BulkUnreject(ids []int64, actor string) (processed, skipped int, err error) {
	now := s.clock.Now()
	for _, id := range ids {
		if e := s.store.UnrejectSignature(id, actor, now); e != nil {
			if errors.Is(e, store.ErrSigNotFound) {
				skipped++
				continue
			}
			return processed, skipped, e
		}
		processed++
	}
	return
}
