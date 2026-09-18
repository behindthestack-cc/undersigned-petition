package main

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

func TestReconcile_verifyDetectsMismatch(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")

	seedCorruptedDB(t, dbPath)

	out, err := runReconcile(t, dbPath, false)
	if err != nil {
		t.Fatalf("reconcile: %v\n%s", err, out)
	}
	if !strings.Contains(out, "✗") {
		t.Errorf("output should contain ✗ for mismatch:\n%s", out)
	}
	if !strings.Contains(out, "delta=2") || !strings.Contains(out, "actual=2") {
		t.Errorf("output should show delta=2 and actual=2:\n%s", out)
	}
}

func TestReconcile_fixRepairsCount(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")

	seedCorruptedDB(t, dbPath)

	out, err := runReconcile(t, dbPath, true)
	if err != nil {
		t.Fatalf("reconcile --fix: %v\n%s", err, out)
	}
	if !strings.Contains(out, "repair complete") {
		t.Errorf("output should contain 'repair complete':\n%s", out)
	}

	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	var cached int
	db.QueryRow(`SELECT confirmed_count FROM petitions ORDER BY id LIMIT 1`).Scan(&cached)
	if cached != 2 {
		t.Errorf("after fix: confirmed_count = %d, want 2", cached)
	}
}

func TestReconcile_verifyInSync(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")

	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{t: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	if err := store.Seed(db, clock); err != nil {
		t.Fatal(err)
	}
	ps := store.NewPetitionStore(db)
	_ = insertConfirmedSig(t, ps, db, clock)
	_ = insertConfirmedSig(t, ps, db, clock)
	db.Close()

	out, err := runReconcile(t, dbPath, false)
	if err != nil {
		t.Fatalf("reconcile: %v\n%s", err, out)
	}
	if !strings.Contains(out, "✓") {
		t.Errorf("output should contain ✓ for in-sync:\n%s", out)
	}
	if strings.Count(out, "✓") != 1 {
		t.Errorf("expected exactly one ✓, got:\n%s", out)
	}
}

func TestReconcile_helpExitsZero(t *testing.T) {
	bin := buildReconcile(t)
	cmd := exec.Command(bin, "--help")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("--help: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "-fix") {
		t.Errorf("usage should mention -fix:\n%s", out)
	}
}

func TestReconcile_noArgDefaultsToEnv(t *testing.T) {
	// With no args and no DB_PATH, it should fail trying to open petition.db
	bin := buildReconcile(t)
	cmd := exec.Command(bin)
	// Run in a temp dir so petition.db doesn't exist
	tmp := t.TempDir()
	cmd.Dir = tmp
	_ = os.Setenv("DB_PATH", filepath.Join(tmp, "custom.db"))
	defer os.Unsetenv("DB_PATH")
	out, err := cmd.CombinedOutput()
	// Should succeed because DB_PATH points to a non-existent file (will be created)
	if err != nil {
		t.Fatalf("reconcile with DB_PATH env: %v\n%s", err, out)
	}
}

// --- helpers ---

func runReconcile(t *testing.T, dbPath string, fix bool) (string, error) {
	t.Helper()
	bin := buildReconcile(t)
	args := []string{}
	if fix {
		args = append(args, "--fix")
	}
	args = append(args, dbPath)
	cmd := exec.Command(bin, args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func buildReconcile(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "reconcile.test")
	// resolve module root from cmd/reconcile/ -> workspace root
	modRoot := filepath.Join(".", "..", "..")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/reconcile/")
	cmd.Dir = modRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build reconcile: %v\n%s", err, out)
	}
	return bin
}

func seedCorruptedDB(t *testing.T, dbPath string) {
	t.Helper()
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// Don't close — the caller needs the DB, and we register cleanup for it.
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{t: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	if err := store.Seed(db, clock); err != nil {
		t.Fatal(err)
	}
	ps := store.NewPetitionStore(db)
	_ = insertConfirmedSig(t, ps, db, clock)
	_ = insertConfirmedSig(t, ps, db, clock)
	db.Exec(`UPDATE petitions SET confirmed_count = 0 WHERE id = (SELECT id FROM petitions ORDER BY id LIMIT 1)`)
}

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

var _ domain.Clock = (*fakeClock)(nil)

func insertConfirmedSig(t *testing.T, s *store.PetitionStore, db *sql.DB, clock *fakeClock) int64 {
	t.Helper()
	pid, vid, err := s.CurrentPetitionIDs()
	if err != nil {
		t.Fatalf("CurrentPetitionIDs: %v", err)
	}
	now := clock.Now()
	res, err := db.Exec(`INSERT INTO signatures (petition_id, petition_version_id, name, email, status, verification_method, created_at)
		VALUES (?, ?, 'Test', ?, 'confirmed', 'email', ?)`,
		pid, vid, "test@example.com", now)
	if err != nil {
		t.Fatalf("insert sig: %v", err)
	}
	sigID, _ := res.LastInsertId()
	db.Exec(`UPDATE petitions SET confirmed_count = confirmed_count + 1 WHERE id = ?`, pid)
	return sigID
}
