#!/usr/bin/env bash
# Behaviour Diff: the observable difference between two commits.
#
#   scripts/behaviour-diff.sh <commit-a> <commit-b> [port]
#
# Prints a unified diff on stdout; exits 0 if there is none, 1 otherwise
# (2 on usage/setup errors). It is the Oracle for "byte-identical" refactors.
#
# Each commit is built from `git archive` into a temp dir (no git worktrees).
# One fixture DB is built once (commit-a migrate + seed + dummy admin +
# scripts/behaviour-diff/fixture.sql); both runs get a copy of it, so commit-b
# migrates forward on start. Never reads the repo's petition.db or uploads/.
# Capture dirs are kept; their path is printed to stderr.
set -euo pipefail
export LC_ALL=C

usage() { echo "usage: $0 <commit-a> <commit-b> [port]" >&2; exit 2; }
[ $# -ge 2 ] && [ $# -le 3 ] || usage
for tool in go curl sqlite3 git tar; do
  command -v "$tool" >/dev/null 2>&1 || { echo "behaviour-diff: required tool '$tool' not found on PATH" >&2; exit 2; }
done
if command -v sha256sum >/dev/null 2>&1; then sha256() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
else echo "behaviour-diff: need sha256sum or shasum" >&2; exit 2; fi

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
FIXDIR="$HERE/behaviour-diff"
REPO="$(git -C "$HERE" rev-parse --show-toplevel)"
SHA_A="$(git -C "$REPO" rev-parse --verify "$1^{commit}")"
SHA_B="$(git -C "$REPO" rev-parse --verify "$2^{commit}")"
PORT="${3:-18281}"

T="$(mktemp -d "${TMPDIR:-/tmp}/behaviour-diff.XXXXXX")"
echo "behaviour-diff: captures kept in $T (a=$SHA_A b=$SHA_B)" >&2
PID=""
# Per-commit build/archive dirs go on any exit (incl. a failed build); captures stay.
cleanup() {
  [ -n "$PID" ] && kill "$PID" 2>/dev/null || true
  rm -rf "$T/a-src" "$T/b-src" "$T/a-bin" "$T/b-bin" "$T/fixture.db"
}
trap cleanup EXIT

build() { # build <sha> <name>: archive + go build into $T/<name>-bin
  mkdir -p "$T/$2-src"
  git -C "$REPO" archive "$1" | tar -x -C "$T/$2-src"
  ( cd "$T/$2-src" && go build -buildvcs=false -o "$T/$2-bin" ./cmd/petition )
}
build "$SHA_A" a
build "$SHA_B" b

# --- fixture DB, built once from commit-a ---
FIX="$T/fixture.db"
UPSHA="$(sha256 "$FIXDIR/pixel.png")"
( cd "$T" && env -i PATH="$PATH" HOME="$HOME" DB_PATH="$FIX" "$T/a-bin" migrate >/dev/null )
( cd "$T/a-src" && env -i PATH="$PATH" HOME="$HOME" GOFLAGS=-buildvcs=false DB_PATH="$FIX" ADMIN_PASSWORD=admin123 scripts/create-dummy-admin.sh create >/dev/null )
sqlite3 "$FIX" < "$FIXDIR/fixture.sql"

norm() { sed -E \
  -e "s/127\.0\.0\.1:$PORT/HOST/g" \
  -e 's/(csrf_token"? ?(value|content)?=?"?)[A-Za-z0-9_=+\/-]{16,}/\1TOKEN/g' \
  -e 's/name="csrf-token" content="[^"]*"/name="csrf-token" content="TOKEN"/g' \
  -e 's/"X-CSRF-Token": ?"[^"]*"/"X-CSRF-Token":"TOKEN"/g' \
  -e 's/[0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9]{2}:[0-9]{2}(:[0-9]{2}(\.[0-9]+)?)?(Z|[+-][0-9:]{4,5})?/TIMESTAMP/g' \
  -e 's/(session|csrf_token)=[^;]*/\1=VAL/g' \
  -e 's/data-csrf="[0-9a-f]+"/data-csrf="TOKEN"/g' \
  -e 's/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/UUID/g' \
  -e 's/^(Date|Expires|Last-Modified): .*/\1: X/I' ; }

PATHS=(/ /de/ /en/ /fr/ /pl/ /xx/ /news /de/news /en/news /fr/news /pl/news
  /news/alpha /news/beta /news/gamma /news/delta /news/nope
  /en/news/alpha /de/news/alpha /fr/news/alpha /pl/news/alpha
  /en/news/beta /de/news/beta /fr/news/beta /pl/news/beta
  /en/news/gamma /de/news/gamma /fr/news/gamma /pl/news/gamma
  /en/news/delta /de/news/delta /fr/news/delta /pl/news/delta
  /de/news/nope /contact /de/contact /fr/contact /privacy /en/privacy /de/privacy /count /de/count
  /confirm "/confirm?token=bad" /withdraw "/withdraw?token=bad"
  /robots.txt /sitemap.xml /nope /de/nope /static/css/app.css /static/js/boost.js /static/nope.js
  "/uploads/$UPSHA.png" /uploads/nope.png /healthz
  /admin /admin/ /admin/login /admin/articles /admin/articles/new
  /admin/articles/1/edit /admin/articles/2/edit /admin/articles/3/edit /admin/articles/4/edit /admin/articles/5/edit /admin/articles/999/edit
  /admin/petition /admin/purge /admin/settings /admin/signatures "/admin/signatures?status=pending" "/admin/signatures?page=2"
  /admin/signatures/1 /admin/signatures/2 /admin/signatures/999 /admin/signatures/export.csv /admin/nope
  /sign /admin/logout /admin/uploads /admin/signatures/bulk)

capture() ( # capture <name> : run <name>-bin on a copy of the fixture, capture into $T/<name> (subshell: cwd does not leak)
  local name="$1" out="$T/$1" rt="$T/$1-rt" B="http://127.0.0.1:$PORT" jar tok i=0 who p m f c x
  mkdir -p "$out" "$rt/uploads"
  cp "$FIX" "$rt/p.db"; cp "$FIXDIR/pixel.png" "$rt/uploads/$UPSHA.png"
  cp "$T/$name-bin" "$rt/petition"
  trap '[ -n "${PID:-}" ] && kill "$PID" 2>/dev/null || true' EXIT   # subshell: PID is not seen by the parent trap
  cd "$rt"   # no .env here: no SMTP, no OpenRouter
  env -i PATH="$PATH" HOME="$HOME" DB_PATH="$rt/p.db" ADDR="127.0.0.1:$PORT" SITE_URL="http://site.test" \
    CSRF_KEY=0123456789abcdef0123456789abcdef ./petition >"$rt/server.log" 2>&1 & PID=$!
  local up=""
  for _ in $(seq 1 100); do curl -s -o /dev/null "$B/robots.txt" && { up=1; break; }; sleep 0.1; done
  [ -n "$up" ] || { echo "behaviour-diff: server for $name did not start; see $rt/server.log" >&2; exit 2; }
  jar="$rt/jar"; curl -s -c "$jar" -b "$jar" "$B/admin/login" -o "$rt/login.html"
  tok=$(grep -o 'name="csrf_token" value="[^"]*"' "$rt/login.html" | head -1 | sed 's/.*value="//;s/"//')
  curl -s -c "$jar" -b "$jar" -o /dev/null -w '%{http_code}\n' --data-urlencode "csrf_token=$tok" \
    --data-urlencode email=admin@example.com --data-urlencode password=admin123 "$B/admin/login" > "$out/login-status"
  for who in anon admin; do
    mkdir -p "$out/$who"
    for p in "${PATHS[@]}"; do
      for m in GET HEAD OPTIONS DELETE; do
        i=$((i+1)); f="$out/$who/$(printf '%s_%s' "$m" "$p" | tr '/?=&' '____')"
        if [ $who = admin ]; then c=(-b "$jar"); else c=(); fi
        if [ $m = HEAD ]; then x=(-I); else x=(-X $m); fi
        curl -s -D "$f.h" -o "$f.b" ${c[@]+"${c[@]}"} "${x[@]}" "$B$p" || true
        norm < "$f.h" | grep -viE '^(content-length|date):' | tr -d '\r' | sort > "$f.headers"; rm -f "$f.h"
        norm < "$f.b" > "$f.body"; rm -f "$f.b"
      done
    done
  done
  kill "$PID"; wait "$PID" 2>/dev/null || true; PID=""
  ( DB_PATH="$rt/p.db" ./petition gc-uploads --upload-dir "$rt/uploads" 2>&1 | norm > "$out/cli-gc-uploads.txt" ) || true
  sqlite3 "$rt/p.db" .schema > "$out/schema.sql"
  cd "$T"
  rm -rf "$rt"
  echo "behaviour-diff: captured $i requests for $name" >&2
)

capture a
capture b

# Fixture self-check: Article 3's de copy must render the Stale notice (de
# i18n content.stale_notice), and the fresh de copy of Article 1 must not.
for n in a b; do
  grep -q "Das Original wurde" "$T/$n/anon/GET__de_news_gamma.body" \
    || { echo "behaviour-diff: fixture broken: /de/news/gamma shows no stale notice in $n" >&2; exit 2; }
  ! grep -q "Das Original wurde" "$T/$n/anon/GET__de_news_alpha.body" \
    || { echo "behaviour-diff: fixture broken: /de/news/alpha unexpectedly stale in $n" >&2; exit 2; }
done
rm -rf "$T/a-src" "$T/b-src" "$T/a-bin" "$T/b-bin" "$T/fixture.db"

cd "$T"
find a b -exec touch -t 200001010000 {} +   # stable diff headers
if diff -ru a b; then exit 0; else exit 1; fi
