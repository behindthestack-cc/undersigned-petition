package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMigrateSubcommand(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	binary := filepath.Join(tmpDir, "petition")

	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = "."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	cmd := exec.Command(binary, "migrate")
	cmd.Env = append(os.Environ(), "DB_PATH="+dbPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("migrate: %v\n%s", err, out)
	}

	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("database was not created: %v", err)
	}
}

func TestUnknownSubcommandExitsNonZero(t *testing.T) {
	tmpDir := t.TempDir()
	binary := filepath.Join(tmpDir, "petition")

	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = "."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	cmd := exec.Command(binary, "unknown")
	out, _ := cmd.CombinedOutput()

	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() == 0 {
		t.Errorf("expected non-zero exit for unknown subcommand, got exit code 0\nstdout/stderr: %s", out)
	}
}
