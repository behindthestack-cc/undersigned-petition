package service

import (
	"fmt"

	"petition/internal/domain"
	"petition/internal/store"
)

type reviewStore interface {
	ListSignatures(f store.SignatureFilter) ([]store.SignatureRow, int, error)
	GetSignatureStats() (store.SignatureStats, error)
	GetSignatureDetail(sigID int64) (*store.FullSignatureDetail, error)
	ExportSignatures() ([]store.SignatureRow, error)
	RecordReadOnlyAudit(entry store.AuditEntry) error
}

// ReviewService exposes admin read-only views over signatures.
type ReviewService struct {
	store reviewStore
	clock domain.Clock
}

func NewReviewService(s reviewStore, clock domain.Clock) *ReviewService {
	return &ReviewService{store: s, clock: clock}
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

// ExportSignatures returns the default CSV export scope (confirmed, email-verified)
// and writes an audit log entry recording the exported row count.
func (s *ReviewService) ExportSignatures(actor string) ([]store.SignatureRow, error) {
	rows, err := s.store.ExportSignatures()
	if err != nil {
		return nil, err
	}
	if err := s.store.RecordReadOnlyAudit(store.AuditEntry{
		Timestamp: s.clock.Now(),
		Actor:     actor,
		Action:    "csv_export",
		Detail:    fmt.Sprintf(`{"rows":%d}`, len(rows)),
	}); err != nil {
		return nil, err
	}
	return rows, nil
}
