package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"petition/internal/blocks"
	"petition/internal/domain"
	"petition/internal/store"
)

// petitionStore is the store-layer dependency the service needs.
type petitionStore interface {
	PublicData() (store.PublicData, error)
	PublicDataByLocale(requestedLocale string, chain []string) (store.PublicData, error)
	EditPetitionBody(doc *blocks.Document, hash, actor string, now time.Time) (int, error)
	EditPetitionBodyOptimistic(doc *blocks.Document, rev int, hash, actor string, now time.Time) (int, *store.RevInfo, error)
	GetPetitionWorkingCopy() (*store.PetitionWorkingCopy, error)
	PublishPetitionBody(rev int, actor string, now time.Time) (int64, error)
	GetPetitionContentDocumentRev() (*store.RevInfo, error)
	GetPetitionBodyInfo() (*store.PetitionBodyInfo, error)
	HasUnpublishedPetitionBodyChanges() (bool, error)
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
	Summary        string
	ConfirmedCount int
	Goal           *int64
	Open           bool
	ResolvedLocale string
	Stale          bool
}

func storeToView(d store.PublicData) PublicView {
	return PublicView{
		Body:           d.Body,
		Summary:        d.Summary,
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

// EditBody saves a Block Document to the Working Copy without minting a
// Version and without writing an audit entry. This is the autosave path.
func (s *PetitionService) EditBody(doc *blocks.Document, actor string) error {
	docJSON, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("marshal document: %w", err)
	}
	hash := blocks.DocumentDigest(docJSON)
	_, err = s.store.EditPetitionBody(doc, hash, actor, s.clock.Now())
	return err
}

// AutosaveEdit updates the Working Copy with optimistic concurrency checking.
// Returns the new rev on success, or conflict info on rev mismatch.
func (s *PetitionService) AutosaveEdit(doc *blocks.Document, rev int, hash string, actor string) (int, *store.RevInfo, error) {
	return s.store.EditPetitionBodyOptimistic(doc, rev, hash, actor, s.clock.Now())
}

// PublishPetition runs the Petition Publish operation: it loads the latest
// Version's Working Copy and checks the posted rev against it, decodes the
// document and applies the Publish rules without the title rule, then
// calls the store with the rev. Returns nil when published or when there
// was nothing to publish, ErrPublishConflict on a rev mismatch (here, or
// re-checked inside the store's transaction), or a PublishRefusalError.
// See ADR-0043.
func (s *PetitionService) PublishPetition(rev int, actor string) error {
	wc, err := s.store.GetPetitionWorkingCopy()
	if err != nil {
		return err
	}
	if wc == nil {
		return fmt.Errorf("petition has no working copy")
	}
	if wc.Rev != rev {
		return ErrPublishConflict
	}

	var doc blocks.Document
	if err := json.Unmarshal([]byte(wc.Raw), &doc); err != nil {
		return fmt.Errorf("decode working copy: %w", err)
	}

	if reason := blocks.CheckPublish(&doc, false); reason != "" {
		return PublishRefusalError{Reason: reason}
	}

	_, err = s.store.PublishPetitionBody(rev, actor, s.clock.Now())
	if errors.Is(err, store.ErrPublishConflict) {
		return ErrPublishConflict
	}
	return err
}

// GetContentDocumentRev returns the current revision info for the petition
// working copy. Returns nil if no working copy exists.
func (s *PetitionService) GetContentDocumentRev() (*store.RevInfo, error) {
	return s.store.GetPetitionContentDocumentRev()
}

// HasUnpublishedChanges returns true when the Working Copy differs from the
// Published Copy.
func (s *PetitionService) HasUnpublishedChanges() (bool, error) {
	return s.store.HasUnpublishedPetitionBodyChanges()
}

// GetBodyInfo returns both Working and Published copies of the Petition Body.
func (s *PetitionService) GetBodyInfo() (*store.PetitionBodyInfo, error) {
	return s.store.GetPetitionBodyInfo()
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
