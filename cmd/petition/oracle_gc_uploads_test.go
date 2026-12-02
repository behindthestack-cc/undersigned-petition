package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"petition/internal/blocks"
	"petition/internal/store"
)

// TestOracleGCUploads pins today's exact behaviour of `petition gc-uploads`
// through the built binary, before any refactor (spec #214, ticket #215).
// Every expected value below is a literal observed by running the current
// code.

// writeGCFixtureFile creates name under dir with the given content and sets
// its modification time to age before now.
func writeGCFixtureFile(t *testing.T, dir, name string, age time.Duration) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("data-"+name), 0644); err != nil {
		t.Fatal(err)
	}
	mt := time.Now().Add(-age)
	if err := os.Chtimes(filepath.Join(dir, name), mt, mt); err != nil {
		t.Fatal(err)
	}
}

// gcImageBlockDocJSON builds a valid Block Document JSON holding one Image
// Block per given src.
func gcImageBlockDocJSON(t *testing.T, srcs ...string) string {
	t.Helper()
	var blks []blocks.Block
	for _, s := range srcs {
		blks = append(blks, blocks.Block{
			ID:    blocks.NewBlockID(),
			Type:  blocks.BlockTypeImage,
			Image: &blocks.ImageFields{Src: s, Alt: "alt"},
		})
	}
	b, err := json.Marshal(&blocks.Document{Schema: 1, Blocks: blks})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// runGCUploads runs the built petition binary's gc-uploads subcommand
// against dbPath/uploadDir, with cmd.Dir set to workDir so no .env is picked
// up. It returns stdout, stderr and the exit code, captured separately.
func runGCUploads(t *testing.T, binary, workDir, dbPath, uploadDir string, apply bool) (stdout, stderr string, exitCode int) {
	t.Helper()
	args := []string{"gc-uploads", "--upload-dir", uploadDir}
	if apply {
		args = append(args, "--apply")
	}
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(), "DB_PATH="+dbPath)
	cmd.Dir = workDir

	var outBuf, errBuf []byte
	outBuf, err := cmd.Output()
	if ee, ok := err.(*exec.ExitError); ok {
		errBuf = ee.Stderr
	} else if err != nil {
		t.Fatalf("run gc-uploads: %v", err)
	}
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	return string(outBuf), string(errBuf), code
}

func TestOracleGCUploads(t *testing.T) {
	tmpDir := t.TempDir()
	binary := filepath.Join(tmpDir, "petition")
	buildBinary(t, ".", binary)

	t.Run("main_fixture", func(t *testing.T) {
		workDir := t.TempDir()
		uploadDir := filepath.Join(workDir, "uploads")
		if err := os.MkdirAll(uploadDir, 0755); err != nil {
			t.Fatal(err)
		}
		dbPath := filepath.Join(workDir, "test.db")

		writeGCFixtureFile(t, uploadDir, "img-block.jpg", 8*24*time.Hour)
		writeGCFixtureFile(t, uploadDir, "img-de.jpg", 8*24*time.Hour)
		writeGCFixtureFile(t, uploadDir, "hero-working.jpg", 8*24*time.Hour)
		writeGCFixtureFile(t, uploadDir, "hero-published.jpg", 8*24*time.Hour)
		writeGCFixtureFile(t, uploadDir, "orphan-old.png", 8*24*time.Hour)
		writeGCFixtureFile(t, uploadDir, "orphan-new.png", 1*24*time.Hour)

		db, err := store.Open(dbPath)
		if err != nil {
			t.Fatalf("open db: %v", err)
		}
		if err := store.Migrate(db); err != nil {
			t.Fatalf("migrate: %v", err)
		}

		now := time.Now()
		workingEnDoc := gcImageBlockDocJSON(t, "/uploads/img-block.jpg", "https://example.org/external.jpg")
		publishedDeDoc := gcImageBlockDocJSON(t, "/uploads/img-de.jpg")

		if _, err := db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			VALUES ('article', 1, 'working', 'en', ?, 1, ?)`, workingEnDoc, now); err != nil {
			t.Fatalf("insert working en doc: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			VALUES ('article', 1, 'published', 'de', ?, 1, ?)`, publishedDeDoc, now); err != nil {
			t.Fatalf("insert published de doc: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO articles (id, title, image_path, status, created_at, published_image_path)
			VALUES (1, 'Fixture', '/uploads/hero-working.jpg', 'draft', ?, '/uploads/hero-published.jpg')`, now); err != nil {
			t.Fatalf("insert article row: %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}

		remaining := func() []string {
			entries, err := os.ReadDir(uploadDir)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			return names
		}

		t.Run("dry_run", func(t *testing.T) {
			stdout, stderr, code := runGCUploads(t, binary, workDir, dbPath, uploadDir, false)
			if code != 0 {
				t.Fatalf("exit = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
			want := "gc-uploads (dry-run): 1 orphaned file(s)\n  orphan-old.png\n"
			if stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
			got := remaining()
			wantFiles := map[string]bool{
				"img-block.jpg": true, "img-de.jpg": true,
				"hero-working.jpg": true, "hero-published.jpg": true,
				"orphan-old.png": true, "orphan-new.png": true,
			}
			if len(got) != len(wantFiles) {
				t.Fatalf("files remaining = %v, want all 6 fixture files present", got)
			}
			for _, f := range got {
				if !wantFiles[f] {
					t.Errorf("unexpected file remaining: %q", f)
				}
			}
		})

		t.Run("apply", func(t *testing.T) {
			stdout, stderr, code := runGCUploads(t, binary, workDir, dbPath, uploadDir, true)
			if code != 0 {
				t.Fatalf("exit = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
			want := "gc-uploads (apply): 1 orphaned file(s)\n  orphan-old.png\n"
			if stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
			got := remaining()
			wantFiles := map[string]bool{
				"img-block.jpg": true, "img-de.jpg": true,
				"hero-working.jpg": true, "hero-published.jpg": true,
				"orphan-new.png": true,
			}
			if len(got) != len(wantFiles) {
				t.Fatalf("files remaining = %v, want exactly the 5 non-orphan files", got)
			}
			for _, f := range got {
				if !wantFiles[f] {
					t.Errorf("unexpected file remaining: %q", f)
				}
			}
			if _, err := os.Stat(filepath.Join(uploadDir, "orphan-old.png")); !os.IsNotExist(err) {
				t.Error("orphan-old.png should have been removed")
			}
		})

		t.Run("clean_dir", func(t *testing.T) {
			stdout, stderr, code := runGCUploads(t, binary, workDir, dbPath, uploadDir, false)
			if code != 0 {
				t.Fatalf("exit = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
			want := "no orphaned uploads found\n"
			if stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
		})
	})

	t.Run("undecodable_fixture", func(t *testing.T) {
		workDir := t.TempDir()
		uploadDir := filepath.Join(workDir, "uploads")
		if err := os.MkdirAll(uploadDir, 0755); err != nil {
			t.Fatal(err)
		}
		dbPath := filepath.Join(workDir, "test.db")

		writeGCFixtureFile(t, uploadDir, "kept-by-broken-doc.jpg", 8*24*time.Hour)
		writeGCFixtureFile(t, uploadDir, "orphan-old.png", 8*24*time.Hour)

		db, err := store.Open(dbPath)
		if err != nil {
			t.Fatalf("open db: %v", err)
		}
		if err := store.Migrate(db); err != nil {
			t.Fatalf("migrate: %v", err)
		}

		now := time.Now()
		dupID := "11111111-1111-4111-8111-111111111111"
		brokenDoc := fmt.Sprintf(
			`{"schema":1,"blocks":[{"id":%q,"type":"image","src":"/uploads/kept-by-broken-doc.jpg","alt":"a"},{"id":%q,"type":"rich_text","html":"<p>x</p>"}]}`,
			dupID, dupID,
		)
		if _, err := db.Exec(`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			VALUES ('article', 2, 'working', 'en', ?, 1, ?)`, brokenDoc, now); err != nil {
			t.Fatalf("insert broken doc: %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}

		t.Run("undecodable_document_dry_run", func(t *testing.T) {
			stdout, stderr, code := runGCUploads(t, binary, workDir, dbPath, uploadDir, false)
			if code != 1 {
				t.Fatalf("exit = %d, want 1\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			for _, want := range []string{"gc-uploads: content document article/2/working/en cannot be decoded", "duplicate block id"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr = %q, want it to contain %q", stderr, want)
				}
			}
			for _, name := range []string{"kept-by-broken-doc.jpg", "orphan-old.png"} {
				if _, err := os.Stat(filepath.Join(uploadDir, name)); err != nil {
					t.Errorf("%s should still exist after a refused dry run: %v", name, err)
				}
			}
		})

		t.Run("undecodable_document_apply", func(t *testing.T) {
			stdout, stderr, code := runGCUploads(t, binary, workDir, dbPath, uploadDir, true)
			if code != 1 {
				t.Fatalf("exit = %d, want 1\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			for _, want := range []string{"gc-uploads: content document article/2/working/en cannot be decoded", "duplicate block id"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr = %q, want it to contain %q", stderr, want)
				}
			}
			for _, name := range []string{"kept-by-broken-doc.jpg", "orphan-old.png"} {
				if _, err := os.Stat(filepath.Join(uploadDir, name)); err != nil {
					t.Errorf("%s should still exist after a refused apply: %v", name, err)
				}
			}
		})
	})
}
