#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage:
  scripts/create-dummy-admin.sh [create] [password]
  scripts/create-dummy-admin.sh hash [password]
  scripts/create-dummy-admin.sh verify '<argon2id hash>' [password]

Env:
  DB_PATH             SQLite DB path. Default: petition.db
  ADMIN_EMAIL         Admin email. Default: admin@example.com
  ADMIN_PASSWORD      Admin password. Default: admin123
  ALLOW_SECOND_ADMIN  Set to 1 to insert when another admin email already exists.

Hashes cannot be unhashed; verify checks a password against a stored hash.
USAGE
}

mode="${1:-create}"
if [[ "$mode" == "-h" || "$mode" == "--help" ]]; then
  usage
  exit 0
fi

if [[ "$mode" != "create" && "$mode" != "hash" && "$mode" != "verify" ]]; then
  if [[ $# -eq 1 ]]; then
    mode="create"
  else
    usage >&2
    exit 64
  fi
else
  shift || true
fi

DB_PATH="${DB_PATH:-petition.db}"
ADMIN_EMAIL="${ADMIN_EMAIL:-admin@example.com}"
ADMIN_PASSWORD="${ADMIN_PASSWORD:-admin123}"
VERIFY_HASH="${ADMIN_PASSWORD_HASH:-}"

case "$mode" in
  create|hash)
    if [[ $# -gt 0 ]]; then
      ADMIN_PASSWORD="$1"
    fi
    ;;
  verify)
    if [[ $# -lt 1 ]]; then
      usage >&2
      exit 64
    fi
    VERIFY_HASH="$1"
    if [[ $# -gt 1 ]]; then
      ADMIN_PASSWORD="$2"
    fi
    ;;
esac

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd -- "$script_dir/.." && pwd)"
tmpdir="$(mktemp -d "$repo_root/.tmp-admin.XXXXXX")"
cleanup() {
  rm -rf "$tmpdir"
}
trap cleanup EXIT

cat >"$tmpdir/main.go" <<'GO'
package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

func main() {
	log.SetFlags(0)

	mode := getenv("ADMIN_TOOL_MODE", "create")
	password := getenv("ADMIN_PASSWORD", "admin123")

	switch mode {
	case "create":
		if err := createAdmin(getenv("DB_PATH", "petition.db"), getenv("ADMIN_EMAIL", "admin@example.com"), password); err != nil {
			log.Fatal(err)
		}
	case "hash":
		hash, err := domain.HashPassword(password, domain.DefaultArgon2Params)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(hash)
	case "verify":
		ok, err := domain.VerifyPassword(password, os.Getenv("VERIFY_HASH"))
		if err != nil {
			log.Fatal(err)
		}
		if !ok {
			fmt.Println("password does not match")
			os.Exit(1)
		}
		fmt.Println("password matches")
	default:
		log.Fatalf("unknown mode %q", mode)
	}
}

func createAdmin(dsn, email, password string) error {
	if email == "" {
		return errors.New("ADMIN_EMAIL cannot be empty")
	}
	if password == "" {
		return errors.New("ADMIN_PASSWORD cannot be empty")
	}

	db, err := store.Open(dsn)
	if err != nil {
		return err
	}
	defer db.Close()

	if err := store.Migrate(db); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	hash, err := domain.HashPassword(password, domain.DefaultArgon2Params)
	if err != nil {
		return err
	}

	var id int64
	err = db.QueryRow(`SELECT id FROM admin_users WHERE email = ?`, email).Scan(&id)
	switch {
	case err == nil:
		if _, err := db.Exec(`UPDATE admin_users SET password_hash = ? WHERE id = ?`, hash, id); err != nil {
			return fmt.Errorf("update admin password: %w", err)
		}
		return verifyStoredPassword(db, dsn, email, password, "updated")
	case errors.Is(err, sql.ErrNoRows):
	default:
		return fmt.Errorf("lookup admin: %w", err)
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM admin_users`).Scan(&count); err != nil {
		return fmt.Errorf("count admin users: %w", err)
	}
	if count > 0 && os.Getenv("ALLOW_SECOND_ADMIN") != "1" {
		return fmt.Errorf("admin_users already has %d admin(s); set ADMIN_EMAIL to an existing email or ALLOW_SECOND_ADMIN=1", count)
	}

	if _, err := db.Exec(
		`INSERT INTO admin_users (email, password_hash, created_at) VALUES (?, ?, ?)`,
		email, hash, time.Now().UTC(),
	); err != nil {
		return fmt.Errorf("insert admin: %w", err)
	}
	return verifyStoredPassword(db, dsn, email, password, "created")
}

func verifyStoredPassword(db *sql.DB, dsn, email, password, action string) error {
	var storedHash string
	if err := db.QueryRow(`SELECT password_hash FROM admin_users WHERE email = ?`, email).Scan(&storedHash); err != nil {
		return fmt.Errorf("read stored password hash: %w", err)
	}
	ok, err := domain.VerifyPassword(password, storedHash)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("stored password hash did not verify")
	}
	fmt.Printf("dummy admin %s\nemail=%s\ndb=%s\npassword=%s\n", action, email, dsn, password)
	return nil
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
GO

(
  cd "$repo_root"
  ADMIN_TOOL_MODE="$mode" DB_PATH="$DB_PATH" ADMIN_EMAIL="$ADMIN_EMAIL" ADMIN_PASSWORD="$ADMIN_PASSWORD" VERIFY_HASH="$VERIFY_HASH" go run "$tmpdir/main.go"
)
