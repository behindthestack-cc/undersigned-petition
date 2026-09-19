package service

import (
	"time"

	"petition/internal/blocks"
	"petition/internal/domain"
	"petition/internal/store"
)

// petitionStore is the store-layer dependency the service needs.
type petitionStore interface {
	PublicData() (store.PublicData, error)
	PublicDataByLocale(requestedLocale string, chain []string) (store.PublicData, error)
	CreatePetitionVersion(doc *blocks.Document, actor string, now time.Time) (int64, error)
	SetPetitionGoal(goal *int64, actor string, now time.Time) error
	SetPetitionOpen(open bool, actor string, now time.Time) error
	FailedEmailJobsCount() (int, error)
	VerifyConfirmedCount() ([]store.ConfirmedCountResult, error)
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
	Goal           *int64
	Open           bool
	ResolvedLocale string
	Stale          bool
}

func storeToView(d store.PublicData) PublicView {
	return PublicView{
		Body:           d.Body,
		ConfirmedCount: d.ConfirmedCount,
		Goal:           d.Goal,
		Open:           d.Open,
		ResolvedLocale: d.ResolvedLocale,
		Stale:          d.Stale,
	}
}

func (s *PetitionService) GetPublicView() (PublicView, error) {
	d, err := s.store.PublicData()
	if err != nil {
		return PublicView{}, err
	}
	return storeToView(d), nil
}

func (s *PetitionService) GetPublicViewByLocale(requestedLocale string, chain []string) (PublicView, error) {
	d, err := s.store.PublicDataByLocale(requestedLocale, chain)
	if err != nil {
		return PublicView{}, err
	}
	return storeToView(d), nil
}

// IsPetitionOpen returns whether new signatures can be submitted.
func (s *PetitionService) IsPetitionOpen() (bool, error) {
	d, err := s.store.PublicData()
	if err != nil {
		return false, err
	}
	return d.Open, nil
}

// EditBody creates a new immutable Petition Version from a Block Document and
// advances the current pointer.
func (s *PetitionService) EditBody(doc *blocks.Document, actor string) error {
	_, err := s.store.CreatePetitionVersion(doc, actor, s.clock.Now())
	return err
}

// SetGoal sets the optional signature goal.
func (s *PetitionService) SetGoal(goal int64, actor string) error {
	return s.store.SetPetitionGoal(&goal, actor, s.clock.Now())
}

// ClearGoal removes the optional signature goal.
func (s *PetitionService) ClearGoal(actor string) error {
	return s.store.SetPetitionGoal(nil, actor, s.clock.Now())
}

// ClosePetition freezes signing and shows the closed state to visitors.
func (s *PetitionService) ClosePetition(actor string) error {
	return s.store.SetPetitionOpen(false, actor, s.clock.Now())
}

// OpenPetition restores signing.
func (s *PetitionService) OpenPetition(actor string) error {
	return s.store.SetPetitionOpen(true, actor, s.clock.Now())
}

// FailedEmailJobsCount returns the number of dead-lettered email jobs.
func (s *PetitionService) FailedEmailJobsCount() (int, error) {
	return s.store.FailedEmailJobsCount()
}

// VerifyConfirmedCount returns the cached vs actual confirmed count per petition.
func (s *PetitionService) VerifyConfirmedCount() ([]store.ConfirmedCountResult, error) {
	return s.store.VerifyConfirmedCount()
}
