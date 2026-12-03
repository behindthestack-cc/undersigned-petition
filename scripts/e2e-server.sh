#!/usr/bin/env bash
# Smoke Suite server: fresh binary + throwaway DB/uploads in a temp dir, minimal env (no .env).
# Foreground; stops (and cleans up) on SIGINT/SIGTERM. Port: E2E_PORT (default 19173).
set -euo pipefail

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
port="${E2E_PORT:-19173}"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/petition-e2e.XXXXXX")"
pid=""
cleanup() {
  [[ -n "$pid" ]] && kill "$pid" 2>/dev/null || true
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 0' INT TERM

cd "$repo_root"
go build -o "$tmp/petition" ./cmd/petition

# Minimal env: nothing leaks in from the caller's shell or .env.
run() { env -i PATH="$PATH" HOME="$HOME" DB_PATH="$tmp/e2e.db" "$@"; }

(cd "$tmp" && run ./petition migrate)
run ADMIN_EMAIL=admin@example.com ADMIN_PASSWORD=admin123 scripts/create-dummy-admin.sh create >/dev/null

cd "$tmp"
run ADDR="127.0.0.1:$port" SITE_URL=http://site.test CSRF_KEY=0123456789abcdef0123456789abcdef ./petition &
pid=$!
wait "$pid"
