package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"petition/internal/domain"
)

func newRejectionTestStore(t *testing.T) (*PetitionStore, *sql.DB, *fakeClock) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "rejection_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	clock := &fakeClock{t: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	if err := Seed(db, clock); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return NewPetitionStore(db), db, clock
}

// confirmedCount reads the confirmed_count from the petitions table.
func confirmedCount(db *sql.DB) int {
	var c int
	db.QueryRow(`SELECT confirmed_count FROM petitions ORDER BY id LIMIT 1`).Scan(&c)
	return c
}

// insertPendingSig inserts a bare pending signature with a confirmation token (no email job).
// Returns sigID + tokenHash.
func insertPendingSig(t *testing.T, s *PetitionStore, db *sql.DB, clock *fakeClock) (int64, string) {
	t.Helper()
	pid, vid, err := s.CurrentPetitionIDs()
	if err != nil {
		t.Fatalf("CurrentPetitionIDs: %v", err)
	}
	now := clock.Now()
	res, err := db.Exec(`
		INSERT INTO signatures (petition_id, petition_version_id, name, email, country, status, verification_method, created_at)
		VALUES (?, ?, 'Test', 'test@example.com', NULL, 'pending', 'email', ?)`,
		pid, vid, now,
	)
	if err != nil {
		t.Fatalf("insert sig: %v", err)
	}
	sigID, _ := res.LastInsertId()

	// Confirmation token
	plain, hashed, err := domain.GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	_ = plain
	if _, err := db.Exec(`
		INSERT INTO confirmation_tokens (signature_id, token_hash, expires_at)
		VALUES (?, ?, ?)`,
		sigID, hashed, now.Add(domain.TokenTTL),
	); err != nil {
		t.Fatalf("insert token: %v", err)
	}
	return sigID, hashed
}

// insertConfirmedSig inserts a confirmed signature with a used confirmation token.
func insertConfirmedSig(t *testing.T, s *PetitionStore, db *sql.DB, clock *fakeClock) int64 {
	t.Helper()
	sigID, tokenHash := insertPendingSig(t, s, db, clock)
	if err := s.ConfirmSignature(sigID, tokenHash, clock.Now()); err != nil {
		t.Fatalf("ConfirmSignature: %v", err)
	}
	return sigID
}

// insertBypassedSig inserts a signature created via bypass (confirmed, no tokens).
func insertBypassedSig(t *testing.T, s *PetitionStore, db *sql.DB, clock *fakeClock) int64 {
	t.Helper()
	pid, vid, err := s.CurrentPetitionIDs()
	if err != nil {
		t.Fatalf("CurrentPetitionIDs: %v", err)
	}
	now := clock.Now()
	input := CreateSignatureInput{
		Name:      "Bypassed",
		Email:     "bypassed@example.com",
		CreatedAt: now,
	}
	sigID, err := s.CreateSignatureBypassed(input)
	if err != nil {
		t.Fatalf("CreateSignatureBypassed: %v", err)
	}
	_ = pid
	_ = vid
	return sigID
}

// TestRejectedAt_bypassedSig_reject_unreject_restoresCountAndStatus asserts
// that a bypassed (confirmed) signature survives the reject→unreject cycle
// with status='confirmed' and count restored — the core bug fix (#97).
func TestRejectedAt_bypassedSig_reject_unreject_restoresCountAndStatus(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sigID := insertBypassedSig(t, s, db, clock)

	if c := confirmedCount(db); c != 1 {
		t.Fatalf("after bypass: confirmed_count = %d, want 1", c)
	}

	// Reject
	if err := s.RejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("RejectSignature: %v", err)
	}
	if c := confirmedCount(db); c != 0 {
		t.Errorf("after reject: confirmed_count = %d, want 0", c)
	}

	// Un-reject
	if err := s.UnrejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("UnrejectSignature: %v", err)
	}
	if c := confirmedCount(db); c != 1 {
		t.Errorf("after unreject: confirmed_count = %d, want 1", c)
	}

	// Status should be 'confirmed' (not 'pending')
	var status string
	var rejectedAt sql.NullTime
	db.QueryRow(`SELECT status, rejected_at FROM signatures WHERE id = ?`, sigID).Scan(&status, &rejectedAt)
	if status != "confirmed" {
		t.Errorf("status = %q, want 'confirmed'", status)
	}
	if rejectedAt.Valid {
		t.Errorf("rejected_at should be NULL after unreject, got %v", rejectedAt.Time)
	}
}

// TestRejectedAt_emailConfirmedSig_reject_unreject_restoresCount asserts
// that an email-confirmed signature survives the cycle correctly.
func TestRejectedAt_emailConfirmedSig_reject_unreject_restoresCount(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sigID := insertConfirmedSig(t, s, db, clock)

	if c := confirmedCount(db); c != 1 {
		t.Fatalf("after confirm: confirmed_count = %d, want 1", c)
	}

	// Reject
	if err := s.RejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("RejectSignature: %v", err)
	}
	if c := confirmedCount(db); c != 0 {
		t.Errorf("after reject: confirmed_count = %d, want 0", c)
	}

	// Un-reject
	if err := s.UnrejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("UnrejectSignature: %v", err)
	}
	if c := confirmedCount(db); c != 1 {
		t.Errorf("after unreject: confirmed_count = %d, want 1", c)
	}

	// Status should still be 'confirmed'
	var status string
	db.QueryRow(`SELECT status FROM signatures WHERE id = ?`, sigID).Scan(&status)
	if status != "confirmed" {
		t.Errorf("status = %q, want 'confirmed'", status)
	}
}

// TestRejectedAt_pendingSig_reject_unreject_restoresToPending asserts
// that a pending sig stays pending after reject→unreject.
func TestRejectedAt_pendingSig_reject_unreject_restoresToPending(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sigID, _ := insertPendingSig(t, s, db, clock)

	if c := confirmedCount(db); c != 0 {
		t.Fatalf("initial confirmed_count = %d, want 0", c)
	}

	// Reject (no count change for pending)
	if err := s.RejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("RejectSignature: %v", err)
	}
	if c := confirmedCount(db); c != 0 {
		t.Errorf("after reject: confirmed_count = %d, want 0", c)
	}

	// Un-reject
	if err := s.UnrejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("UnrejectSignature: %v", err)
	}
	if c := confirmedCount(db); c != 0 {
		t.Errorf("after unreject: confirmed_count = %d, want 0", c)
	}

	var status string
	db.QueryRow(`SELECT status FROM signatures WHERE id = ?`, sigID).Scan(&status)
	if status != "pending" {
		t.Errorf("status = %q, want 'pending'", status)
	}
}

// TestRejectedAt_confirmOnRejectedPending_isNoOp asserts that clicking confirm
// on a rejected pending row does nothing; the token remains usable after un-reject.
func TestRejectedAt_confirmOnRejectedPending_isNoOp(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sigID, tokenHash := insertPendingSig(t, s, db, clock)

	// Reject the pending sig
	if err := s.RejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("RejectSignature: %v", err)
	}

	// Confirm — should fail (rejected)
	if err := s.ConfirmSignature(sigID, tokenHash, now); err == nil {
		t.Error("ConfirmSignature should error on rejected sig")
	}

	// Status unchanged
	var status string
	db.QueryRow(`SELECT status FROM signatures WHERE id = ?`, sigID).Scan(&status)
	if status != "pending" {
		t.Errorf("status = %q, want 'pending'", status)
	}

	// Count unchanged
	if c := confirmedCount(db); c != 0 {
		t.Errorf("confirmed_count = %d, want 0", c)
	}

	// Token should not be used yet
	var usedAt sql.NullTime
	db.QueryRow(`SELECT used_at FROM confirmation_tokens WHERE signature_id = ?`, sigID).Scan(&usedAt)
	if usedAt.Valid {
		t.Error("token should NOT be used — must survive for after un-reject")
	}

	// Un-reject, then confirm should work
	if err := s.UnrejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("UnrejectSignature: %v", err)
	}
	if err := s.ConfirmSignature(sigID, tokenHash, now); err != nil {
		t.Fatalf("ConfirmSignature after unreject: %v", err)
	}

	db.QueryRow(`SELECT status FROM signatures WHERE id = ?`, sigID).Scan(&status)
	if status != "confirmed" {
		t.Errorf("status after thaw = %q, want 'confirmed'", status)
	}
	if c := confirmedCount(db); c != 1 {
		t.Errorf("confirmed_count after thaw = %d, want 1", c)
	}
}

// TestRejectedAt_withdraw_decrementsOnce asserts that withdraw decrements
// the count exactly once: once for the reject (which decrements) and not
// again for the withdraw (double-decrement guard).
func TestRejectedAt_withdraw_decrementsOnce(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sigID := insertConfirmedSig(t, s, db, clock)

	if c := confirmedCount(db); c != 1 {
		t.Fatalf("after confirm: confirmed_count = %d, want 1", c)
	}

	// Reject — decrements count
	if err := s.RejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("RejectSignature: %v", err)
	}
	if c := confirmedCount(db); c != 0 {
		t.Errorf("after reject: confirmed_count = %d, want 0", c)
	}

	// Now withdraw — should NOT decrement again (sig is confirmed but rejected)
	var petitionID int64
	db.QueryRow(`SELECT petition_id FROM signatures WHERE id = ?`, sigID).Scan(&petitionID)
	if err := s.WithdrawSignature(sigID, petitionID, true, now); err != nil {
		t.Fatalf("WithdrawSignature: %v", err)
	}
	if c := confirmedCount(db); c != 0 {
		t.Errorf("after withdraw: confirmed_count = %d, want 0 (no double-decrement)", c)
	}
}

// TestRejectedAt_listPublishedNames_excludesRejected asserts that the public
// names list excludes rejected signatures.
func TestRejectedAt_listPublishedNames_excludesRejected(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sigID := insertConfirmedSig(t, s, db, clock)

	// Publish
	db.Exec(`UPDATE signatures SET publish_consent = 1, published = 1 WHERE id = ?`, sigID)

	// Check list has it
	names, total, err := s.ListPublishedNames(1, 20)
	if err != nil {
		t.Fatalf("ListPublishedNames: %v", err)
	}
	if total != 1 {
		t.Errorf("before reject: published names total = %d, want 1", total)
	}
	_ = names

	// Reject
	if err := s.RejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("RejectSignature: %v", err)
	}

	// Check list no longer has it
	_, total, err = s.ListPublishedNames(1, 20)
	if err != nil {
		t.Fatalf("ListPublishedNames: %v", err)
	}
	if total != 0 {
		t.Errorf("after reject: published names total = %d, want 0", total)
	}

	// Un-reject — still not published (reject clears published=0)
	if err := s.UnrejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("UnrejectSignature: %v", err)
	}
	db.Exec(`UPDATE signatures SET published = 1 WHERE id = ?`, sigID)
	_, total, err = s.ListPublishedNames(1, 20)
	if err != nil {
		t.Fatalf("ListPublishedNames: %v", err)
	}
	if total != 1 {
		t.Errorf("after unreject+republish: published names total = %d, want 1", total)
	}
}

// TestRejectedAt_publishGuard asserts that PublishSignature refuses
// pending and rejected rows.
func TestRejectedAt_publishGuard(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	// Pending sig — no consent
	sigID, _ := insertPendingSig(t, s, db, clock)

	// Enable consent so the only failure should be status/pending
	db.Exec(`UPDATE signatures SET publish_consent = 1 WHERE id = ?`, sigID)

	err := s.PublishSignature(sigID, actor, now)
	if err == nil {
		t.Error("PublishSignature on pending should return error")
	} else if err != ErrCannotPublish {
		t.Errorf("PublishSignature on pending: got %v, want ErrCannotPublish", err)
	}

	// Confirmed, not rejected — should work
	sigID2, tokenHash := insertPendingSig(t, s, db, clock)
	db.Exec(`UPDATE signatures SET publish_consent = 1 WHERE id = ?`, sigID2)
	if err := s.ConfirmSignature(sigID2, tokenHash, now); err != nil {
		t.Fatalf("ConfirmSignature: %v", err)
	}
	if err := s.PublishSignature(sigID2, actor, now); err != nil {
		t.Errorf("PublishSignature on confirmed should succeed, got: %v", err)
	}

	// Confirmed but rejected — should refuse
	if err := s.RejectSignature(sigID2, actor, now); err != nil {
		t.Fatalf("RejectSignature: %v", err)
	}
	err = s.PublishSignature(sigID2, actor, now)
	if err == nil {
		t.Error("PublishSignature on rejected should return error")
	} else if err != ErrCannotPublish {
		t.Errorf("PublishSignature on rejected: got %v, want ErrCannotPublish", err)
	}
}

// TestRejectedAt_getSignatureStats_excludesRejectedFromConfirmed asserts
// that GetSignatureStats correctly separates rejected from confirmed/pending.
func TestRejectedAt_getSignatureStats_excludesRejectedFromConfirmed(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	// Confirmed sig
	sigID := insertConfirmedSig(t, s, db, clock)

	stats, err := s.GetSignatureStats()
	if err != nil {
		t.Fatalf("GetSignatureStats: %v", err)
	}
	if stats.Confirmed != 1 {
		t.Errorf("before reject: Confirmed = %d, want 1", stats.Confirmed)
	}
	if stats.Rejected != 0 {
		t.Errorf("before reject: Rejected = %d, want 0", stats.Rejected)
	}

	// Reject
	if err := s.RejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("RejectSignature: %v", err)
	}

	stats, err = s.GetSignatureStats()
	if err != nil {
		t.Fatalf("GetSignatureStats: %v", err)
	}
	if stats.Confirmed != 0 {
		t.Errorf("after reject: Confirmed = %d, want 0", stats.Confirmed)
	}
	if stats.Rejected != 1 {
		t.Errorf("after reject: Rejected = %d, want 1", stats.Rejected)
	}
	if stats.Pending != 0 {
		t.Errorf("after reject: Pending = %d, want 0", stats.Pending)
	}

	// Un-reject
	if err := s.UnrejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("UnrejectSignature: %v", err)
	}

	stats, err = s.GetSignatureStats()
	if err != nil {
		t.Fatalf("GetSignatureStats: %v", err)
	}
	if stats.Confirmed != 1 {
		t.Errorf("after unreject: Confirmed = %d, want 1", stats.Confirmed)
	}
	if stats.Rejected != 0 {
		t.Errorf("after unreject: Rejected = %d, want 0", stats.Rejected)
	}
}

// TestRejectedAt_invariant holds the invariant confirmed_count == COUNT(status='confirmed' AND rejected_at IS NULL)
// after every step of a complex sequence.
func TestRejectedAt_invariant(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	assertInvariant := func(step string) {
		t.Helper()
		var expected int
		if err := db.QueryRow(
			`SELECT COUNT(*) FROM signatures WHERE status = 'confirmed' AND rejected_at IS NULL AND email IS NOT NULL`,
		).Scan(&expected); err != nil {
			t.Fatalf("count expected: %v", err)
		}
		actual := confirmedCount(db)
		if expected != actual {
			t.Fatalf("invariant broken at step %q: expected %d (from COUNT), got %d (from confirmed_count)", step, expected, actual)
		}
	}

	sig1 := insertConfirmedSig(t, s, db, clock)
	assertInvariant("insert confirmed sig1")

	sig2 := insertBypassedSig(t, s, db, clock)
	assertInvariant("insert bypassed sig2")

	sig3, _ := insertPendingSig(t, s, db, clock)
	assertInvariant("insert pending sig3")

	// Reject sig1 (confirmed via email)
	if err := s.RejectSignature(sig1, actor, now); err != nil {
		t.Fatalf("Reject sig1: %v", err)
	}
	assertInvariant("reject sig1 (confirmed)")

	// Reject sig2 (bypassed confirmed)
	if err := s.RejectSignature(sig2, actor, now); err != nil {
		t.Fatalf("Reject sig2: %v", err)
	}
	assertInvariant("reject sig2 (bypassed)")

	// Reject sig3 (pending)
	if err := s.RejectSignature(sig3, actor, now); err != nil {
		t.Fatalf("Reject sig3: %v", err)
	}
	assertInvariant("reject sig3 (pending)")

	// Re-reject sig1 (no-op)
	if err := s.RejectSignature(sig1, actor, now); err != nil {
		t.Fatalf("Re-reject sig1: %v", err)
	}
	assertInvariant("re-reject sig1 (no-op)")

	// Un-reject sig1 (was confirmed)
	if err := s.UnrejectSignature(sig1, actor, now); err != nil {
		t.Fatalf("Unreject sig1: %v", err)
	}
	assertInvariant("unreject sig1 (confirmed)")

	// Un-reject sig2 (was bypassed-confirmed)
	if err := s.UnrejectSignature(sig2, actor, now); err != nil {
		t.Fatalf("Unreject sig2: %v", err)
	}
	assertInvariant("unreject sig2 (bypassed)")

	// Un-reject sig3 (was pending)
	if err := s.UnrejectSignature(sig3, actor, now); err != nil {
		t.Fatalf("Unreject sig3: %v", err)
	}
	assertInvariant("unreject sig3 (pending)")

	// Confirm sig3 (pending → confirmed)
	sig3TokenHash := ""
	db.QueryRow(`SELECT token_hash FROM confirmation_tokens WHERE signature_id = ?`, sig3).Scan(&sig3TokenHash)
	if err := s.ConfirmSignature(sig3, sig3TokenHash, now); err != nil {
		t.Fatalf("Confirm sig3: %v", err)
	}
	assertInvariant("confirm sig3")

	// Withdraw sig1 (confirmed, not rejected)
	if err := s.WithdrawSignature(sig1, s.getPetitionID(sig1, db), true, now); err != nil {
		t.Fatalf("Withdraw sig1: %v", err)
	}
	assertInvariant("withdraw sig1")

	// Final count check
	finalCount := confirmedCount(db)
	if finalCount != 2 {
		t.Errorf("final confirmed_count = %d, want 2 (sig2 + sig3)", finalCount)
	}
}

func (s *PetitionStore) getPetitionID(sigID int64, db *sql.DB) int64 {
	var pid int64
	db.QueryRow(`SELECT petition_id FROM signatures WHERE id = ?`, sigID).Scan(&pid)
	return pid
}

// TestRejectedAt_listSignatures_filterByRejected asserts that the admin
// ListSignatures with Status="rejected" correctly maps to rejected_at IS NOT NULL.
func TestRejectedAt_listSignatures_filterByRejected(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sig1 := insertConfirmedSig(t, s, db, clock) // confirmed, not rejected
	sig2 := insertBypassedSig(t, s, db, clock)   // confirmed, not rejected
	// Reject sig1
	if err := s.RejectSignature(sig1, actor, now); err != nil {
		t.Fatalf("Reject sig1: %v", err)
	}

	rows, total, err := s.ListSignatures(SignatureFilter{Status: "rejected"})
	if err != nil {
		t.Fatalf("ListSignatures(rejected): %v", err)
	}
	if total != 1 {
		t.Errorf("total rejected = %d, want 1", total)
	}
	if len(rows) != 1 || rows[0].ID != sig1 {
		t.Errorf("rejected list should contain sig1 (rejected), got IDs: %v", func() []int64 {
			var ids []int64
			for _, r := range rows {
				ids = append(ids, r.ID)
			}
			return ids
		}())
	}
	_ = sig2
}

// TestRejectedAt_exportSignatures_excludesRejected asserts that CSV export
// excludes rejected-but-confirmed signatures.
func TestRejectedAt_exportSignatures_excludesRejected(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sig1 := insertConfirmedSig(t, s, db, clock) // email, confirmed

	// Reject sig1
	if err := s.RejectSignature(sig1, actor, now); err != nil {
		t.Fatalf("Reject sig1: %v", err)
	}

	rows, err := s.ExportSignatures()
	if err != nil {
		t.Fatalf("ExportSignatures: %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("export rows = %d, want 0 (rejected sig excluded)", len(rows))
	}

	// Un-reject
	if err := s.UnrejectSignature(sig1, actor, now); err != nil {
		t.Fatalf("Unreject sig1: %v", err)
	}

	rows, err = s.ExportSignatures()
	if err != nil {
		t.Fatalf("ExportSignatures: %v", err)
	}
	if len(rows) != 1 {
		t.Errorf("export rows after unreject = %d, want 1", len(rows))
	}
}

// TestRejectedAt_reject_idempotent asserts that rejecting an already-rejected
// sig is a no-op (doesn't error and doesn't double-decrement).
func TestRejectedAt_reject_idempotent(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sigID := insertConfirmedSig(t, s, db, clock)

	if err := s.RejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("first RejectSignature: %v", err)
	}
	if c := confirmedCount(db); c != 0 {
		t.Errorf("after first reject: confirmed_count = %d, want 0", c)
	}

	// Second reject should be a no-op (nil error)
	if err := s.RejectSignature(sigID, actor, now); err != nil {
		t.Errorf("second RejectSignature should be no-op, got: %v", err)
	}
	if c := confirmedCount(db); c != 0 {
		t.Errorf("after second reject: confirmed_count = %d, want 0", c)
	}
}

// TestRejectedAt_unreject_idempotent asserts that un-rejecting a non-rejected
// sig is a no-op.
func TestRejectedAt_unreject_idempotent(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sigID := insertConfirmedSig(t, s, db, clock)

	// Un-reject on non-rejected sig should be no-op
	if err := s.UnrejectSignature(sigID, actor, now); err != nil {
		t.Errorf("UnrejectSignature on non-rejected should be no-op, got: %v", err)
	}

	var status string
	db.QueryRow(`SELECT status FROM signatures WHERE id = ?`, sigID).Scan(&status)
	if status != "confirmed" {
		t.Errorf("status = %q, want 'confirmed'", status)
	}
	if c := confirmedCount(db); c != 1 {
		t.Errorf("confirmed_count = %d, want 1", c)
	}
}

// TestRejectedAt_publishQueue_excludesRejected asserts that the publish queue
// filter excludes confirmed+rejected sigs.
func TestRejectedAt_publishQueue_excludesRejected(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)
	actor := "admin@example.com"
	now := clock.Now()

	sigID := insertConfirmedSig(t, s, db, clock)
	db.Exec(`UPDATE signatures SET publish_consent = 1 WHERE id = ?`, sigID)

	rows, total, err := s.ListSignatures(SignatureFilter{PublishQueue: true})
	if err != nil {
		t.Fatalf("ListSignatures(publishQueue): %v", err)
	}
	if total != 1 {
		t.Errorf("before reject: publish queue total = %d, want 1", total)
	}
	_ = rows

	// Reject
	if err := s.RejectSignature(sigID, actor, now); err != nil {
		t.Fatalf("RejectSignature: %v", err)
	}

	rows, total, err = s.ListSignatures(SignatureFilter{PublishQueue: true})
	if err != nil {
		t.Fatalf("ListSignatures(publishQueue): %v", err)
	}
	if total != 0 {
		t.Errorf("after reject: publish queue total = %d, want 0", total)
	}
}