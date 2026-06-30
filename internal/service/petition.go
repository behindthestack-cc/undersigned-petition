package service

import (
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

// petitionStore is the store-layer dependency the service needs.
type petitionStore interface {
	PublicData() (store.PublicData, error)
	CreatePetitionVersion(body, actor string, now time.Time) (int64, error)
}

type PetitionService struct {
	store petitionStore
	clock domain.Clock
}

func NewPetitionService(s petitionStore, clock domain.Clock) *PetitionService {
	return &PetitionService{store: s, clock: clock}
}

// PublicView is what the public petition page renders.
type PublicView struct {
	Body           string
	ConfirmedCount int
}

func (s *PetitionService) GetPublicView() (PublicView, error) {
	d, err := s.store.PublicData()
	if err != nil {
		return PublicView{}, err
	}
	return PublicView{Body: d.Body, ConfirmedCount: d.ConfirmedCount}, nil
}

// EditBody creates a new immutable Petition Version and advances the current pointer.
func (s *PetitionService) EditBody(body, actor string) error {
	_, err := s.store.CreatePetitionVersion(body, actor, s.clock.Now())
	return err
}
