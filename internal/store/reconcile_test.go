package store

import (
	"database/sql"
	"encoding/json"
	"testing"
)

func TestVerifyConfirmedCount_detectMismatch(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)

	_ = insertConfirmedSig(t, s, db, clock)
	_ = insertBypassedSig(t, s, db, clock)

	// Corrupt the count: set it to 0 instead of 2
	db.Exec(`UPDATE petitions SET confirmed_count = 0 WHERE id = (SELECT id FROM petitions ORDER BY id LIMIT 1)`)

	results, err := s.VerifyConfirmedCount()
	if err != nil {
		t.Fatalf("VerifyConfirmedCount: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	r := results[0]
	if r.Cached != 0 {
		t.Errorf("cached = %d, want 0", r.Cached)
	}
	if r.Actual != 2 {
		t.Errorf("actual = %d, want 2", r.Actual)
	}
	if r.Delta != 2 {
		t.Errorf("delta = %d, want 2", r.Delta)
	}
}

func TestVerifyConfirmedCount_inSync(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)

	_ = insertConfirmedSig(t, s, db, clock)
	_ = insertBypassedSig(t, s, db, clock)

	results, err := s.VerifyConfirmedCount()
	if err != nil {
		t.Fatalf("VerifyConfirmedCount: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	r := results[0]
	if r.Cached != 2 {
		t.Errorf("cached = %d, want 2", r.Cached)
	}
	if r.Actual != 2 {
		t.Errorf("actual = %d, want 2", r.Actual)
	}
	if r.Delta != 0 {
		t.Errorf("delta = %d, want 0", r.Delta)
	}
}

func TestVerifyConfirmedCount_empty(t *testing.T) {
	s, db, _ := newRejectionTestStore(t)

	// No signatures at all
	db.QueryRow(`SELECT COUNT(*) FROM signatures`).Scan(new(int))

	results, err := s.VerifyConfirmedCount()
	if err != nil {
		t.Fatalf("VerifyConfirmedCount: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	r := results[0]
	if r.Cached != 0 {
		t.Errorf("cached = %d, want 0", r.Cached)
	}
	if r.Actual != 0 {
		t.Errorf("actual = %d, want 0", r.Actual)
	}
	if r.Delta != 0 {
		t.Errorf("delta = %d, want 0", r.Delta)
	}
}

func TestRepairConfirmedCount_fixesAndAudits(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)

	_ = insertConfirmedSig(t, s, db, clock)
	_ = insertBypassedSig(t, s, db, clock)

	// Corrupt the count
	db.Exec(`UPDATE petitions SET confirmed_count = 99 WHERE id = (SELECT id FROM petitions ORDER BY id LIMIT 1)`)

	actor := "reconcile@admin"
	err := s.RepairConfirmedCount(actor, clock.Now())
	if err != nil {
		t.Fatalf("RepairConfirmedCount: %v", err)
	}

	// Check count is fixed
	var fixed int
	db.QueryRow(`SELECT confirmed_count FROM petitions ORDER BY id LIMIT 1`).Scan(&fixed)
	if fixed != 2 {
		t.Errorf("after repair: confirmed_count = %d, want 2", fixed)
	}

	// Check audit entry
	var action, a string
	var detail sql.NullString
	err = db.QueryRow(
		`SELECT action, actor, detail FROM audit_log WHERE action = 'confirmed_count_repair'`,
	).Scan(&action, &a, &detail)
	if err != nil {
		t.Fatalf("query audit_log: %v", err)
	}
	if a != actor {
		t.Errorf("actor = %q, want %q", a, actor)
	}
	if !detail.Valid || detail.String == "" {
		t.Fatal("detail should be non-empty JSON")
	}
	var d map[string]int
	if err := json.Unmarshal([]byte(detail.String), &d); err != nil {
		t.Fatalf("unmarshal detail: %v", err)
	}
	if d["petition_id"] == 0 {
		t.Error("detail should contain petition_id")
	}
	if d["before"] != 99 {
		t.Errorf("detail before = %d, want 99", d["before"])
	}
	if d["after"] != 2 {
		t.Errorf("detail after = %d, want 2", d["after"])
	}
}

func TestRepairConfirmedCount_noOpWhenInSync(t *testing.T) {
	s, db, clock := newRejectionTestStore(t)

	_ = insertConfirmedSig(t, s, db, clock)
	_ = insertBypassedSig(t, s, db, clock)

	// Count is already correct (2)
	actor := "reconcile@admin"
	err := s.RepairConfirmedCount(actor, clock.Now())
	if err != nil {
		t.Fatalf("RepairConfirmedCount (no-op): %v", err)
	}

	// No audit entry for repair
	var count int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'confirmed_count_repair'`).Scan(&count)
	if count != 0 {
		t.Errorf("audit_log repair rows = %d, want 0 (no-op)", count)
	}
}