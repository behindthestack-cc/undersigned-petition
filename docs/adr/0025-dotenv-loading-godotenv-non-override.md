# Config loads from a .env file via godotenv (non-override)

Introduced alongside the real SMTP Mailer (ADR-0024), which adds five-plus new environment variables
including a secret. Until now every config value (`DB_PATH`, `ADDR`, `CSRF_KEY`, `ADMIN_*`,
`SITE_URL`) was read straight from the process environment via `os.Getenv`, with no file loader.

## Decision

**Load a `.env` file into the environment at startup with `godotenv.Load()` (non-override), then read
everything via `os.Getenv` as before.**

- **Non-override precedence: the real process environment wins.** `.env` only fills variables that
  are unset. A value set by systemd/Caddy in production is never silently overridden by a file left
  on the box; `.env` is a **local-dev convenience** that production env transparently supersedes.
- **`.env` is optional.** A missing file is not an error — dev has one, prod need not.
- **`.env` is git-ignored; a `.env.example` is committed instead.** This keeps the SMTP password (and
  any future secret) out of the repo while still documenting the required keys.
- **It loads *all* config, not just SMTP.** The loader runs once before any `os.Getenv`, so the whole
  config surface benefits and there is one config story, not a split one.

## Considered options

- **Process env only (no loader) — rejected.** Consistent with today and dependency-free, but the
  operator preferred the local-dev ergonomics of a `.env` file over `export`/`direnv` for the growing
  set of vars.
- **`godotenv.Overload` (file wins) — rejected.** A stray `.env` on the server would silently
  override production config; non-override is the safe default.

## Consequences

- Adds a single small dependency (`github.com/joho/godotenv`).
- `.env` must be added to `.gitignore`; `.env.example` lists every key (SMTP + existing).
- Because real env wins, ADR-0024's "0-of-5 / 5-of-5 / partial → fatal" SMTP validation runs on the
  merged result and behaves identically whether values came from the file or the real environment.
