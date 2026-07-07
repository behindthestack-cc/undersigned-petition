package store

import (
	"database/sql"
	"testing"
	"time"
)

func TestPublishable_consentOnly(t *testing.T) {
	pub, reason := Publishable(false, "confirmed", sql.NullTime{})
	if pub {
		t.Error("Publishable(false, confirmed, nil) should return false")
	}
	if reason != PublishReasonNoConsent {
		t.Errorf("reason = %q, want %q", reason, PublishReasonNoConsent)
	}
}

func TestPublishable_pendingStatus(t *testing.T) {
	pub, reason := Publishable(true, "pending", sql.NullTime{})
	if pub {
		t.Error("Publishable(true, pending, nil) should return false")
	}
	if reason != PublishReasonPending {
		t.Errorf("reason = %q, want %q", reason, PublishReasonPending)
	}
}

func TestPublishable_rejected(t *testing.T) {
	rejectedAt := sql.NullTime{Time: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC), Valid: true}
	pub, reason := Publishable(true, "confirmed", rejectedAt)
	if pub {
		t.Error("Publishable(true, confirmed, rejected_at) should return false")
	}
	if reason != PublishReasonRejected {
		t.Errorf("reason = %q, want %q", reason, PublishReasonRejected)
	}
}

func TestPublishable_allGood(t *testing.T) {
	pub, reason := Publishable(true, "confirmed", sql.NullTime{})
	if !pub {
		t.Error("Publishable(true, confirmed, nil) should return true")
	}
	if reason != "" {
		t.Errorf("reason = %q, want empty string", reason)
	}
}
