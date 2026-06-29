package service

import "petition/internal/store"

// petitionStore is the store-layer dependency the service needs.
type petitionStore interface {
	PublicData() (store.PublicData, error)
}

type PetitionService struct {
	store petitionStore
}

func NewPetitionService(s petitionStore) *PetitionService {
	return &PetitionService{store: s}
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
