package uploads

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, dir, name string, age time.Duration, now time.Time) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}
	modTime := now.Add(-age)
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSweep(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	t.Run("referenced vs unreferenced", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "referenced.jpg", 8*24*time.Hour, now)
		writeFile(t, dir, "orphan.jpg", 8*24*time.Hour, now)

		orphans, err := New(dir).Sweep([]string{URLPrefix + "referenced.jpg"}, now, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := orphans; len(got) != 1 || got[0] != "orphan.jpg" {
			t.Errorf("orphans = %v, want [orphan.jpg]", got)
		}
	})

	t.Run("exactly 7 days is an orphan, just under is not", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "exactly7.jpg", 7*24*time.Hour, now)
		writeFile(t, dir, "under7.jpg", 7*24*time.Hour-time.Second, now)

		orphans, err := New(dir).Sweep(nil, now, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := orphans; len(got) != 1 || got[0] != "exactly7.jpg" {
			t.Errorf("orphans = %v, want [exactly7.jpg]", got)
		}
	})

	t.Run("non-prefix refs are ignored", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "orphan.jpg", 8*24*time.Hour, now)

		orphans, err := New(dir).Sweep([]string{"https://example.com/orphan.jpg"}, now, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := orphans; len(got) != 1 || got[0] != "orphan.jpg" {
			t.Errorf("orphans = %v, want [orphan.jpg]", got)
		}
	})

	t.Run("dry run deletes nothing", func(t *testing.T) {
		dir := t.TempDir()
		path := writeFile(t, dir, "orphan.jpg", 8*24*time.Hour, now)

		if _, err := New(dir).Sweep(nil, now, true); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("dry run deleted the file: %v", err)
		}
	})

	t.Run("apply deletes only the orphans", func(t *testing.T) {
		dir := t.TempDir()
		orphanPath := writeFile(t, dir, "orphan.jpg", 8*24*time.Hour, now)
		keptPath := writeFile(t, dir, "kept.jpg", 8*24*time.Hour, now)

		orphans, err := New(dir).Sweep([]string{URLPrefix + "kept.jpg"}, now, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(orphans) != 1 || orphans[0] != "orphan.jpg" {
			t.Errorf("orphans = %v, want [orphan.jpg]", orphans)
		}
		if _, err := os.Stat(orphanPath); !os.IsNotExist(err) {
			t.Errorf("orphan file not deleted")
		}
		if _, err := os.Stat(keptPath); err != nil {
			t.Errorf("kept file was deleted: %v", err)
		}
	})

	t.Run("name order", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "c.jpg", 8*24*time.Hour, now)
		writeFile(t, dir, "a.jpg", 8*24*time.Hour, now)
		writeFile(t, dir, "b.jpg", 8*24*time.Hour, now)

		orphans, err := New(dir).Sweep(nil, now, true)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"a.jpg", "b.jpg", "c.jpg"}
		if len(orphans) != len(want) {
			t.Fatalf("orphans = %v, want %v", orphans, want)
		}
		for i := range want {
			if orphans[i] != want[i] {
				t.Errorf("orphans = %v, want %v", orphans, want)
				break
			}
		}
	})

	t.Run("missing directory gives nil, nil", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "does-not-exist")

		orphans, err := New(dir).Sweep(nil, now, true)
		if err != nil {
			t.Errorf("err = %v, want nil", err)
		}
		if orphans != nil {
			t.Errorf("orphans = %v, want nil", orphans)
		}
	})

	t.Run("subdirectories are skipped", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "subdir"), 0755); err != nil {
			t.Fatal(err)
		}
		oldTime := now.Add(-8 * 24 * time.Hour)
		if err := os.Chtimes(filepath.Join(dir, "subdir"), oldTime, oldTime); err != nil {
			t.Fatal(err)
		}

		orphans, err := New(dir).Sweep(nil, now, true)
		if err != nil {
			t.Fatal(err)
		}
		if orphans != nil {
			t.Errorf("orphans = %v, want nil", orphans)
		}
	})
}
