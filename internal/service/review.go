package service

import "petition/internal/store"

type reviewStore interface {
	ListSignatures(f store.SignatureFilter) ([]store.SignatureRow, int, error)
	GetSignatureStats() (store.SignatureStats, error)
	GetSignatureDetail(sigID int64) (*store.FullSignatureDetail, error)
}

// ReviewService exposes admin read-only views over signatures.
type ReviewService struct {
	store reviewStore
}

func NewReviewService(s reviewStore) *ReviewService {
	return &ReviewService{store: s}
}

func (s *ReviewService) ListSignatures(f store.SignatureFilter) ([]store.SignatureRow, int, error) {
	return s.store.ListSignatures(f)
}

func (s *ReviewService) GetSignatureStats() (store.SignatureStats, error) {
	return s.store.GetSignatureStats()
}

func (s *ReviewService) GetSignatureDetail(sigID int64) (*store.FullSignatureDetail, error) {
	return s.store.GetSignatureDetail(sigID)
}
