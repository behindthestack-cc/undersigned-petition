# Undersigned

**Undersigned** is a self-hosted platform for running one public petition, built for European
data-protection standards. A signature reveals a political opinion, which the GDPR treats as
special-category data, so privacy is designed in, not added on: every signature is confirmed by
email, the sign form never reveals whether an address has already signed, names appear publicly
only with the supporter's consent *and* the organiser's approval, supporters can withdraw and be
erased, and administrative actions are written to an audit log. Organisers write the petition and
news articles in a block editor. It ships as a single Go binary with SQLite and runs on one small,
inexpensive server, which makes it practical for grassroots organisations and small initiatives.
Each deployment runs one petition. The public interface is available in English, German and French;
writing the content itself in several languages, machine translation and a per-deployment look are
planned, not built (see Status).

## Status

Shipped:

- **Email confirmation**: a new signature stays `pending` and is not counted until the link in the
  confirmation email is followed.
- **Uniform sign response**: the sign form shows the same result for a new signer, an existing
  signer and a rate-limited request; an existing signer is told by email instead.
- **Consent and approval gate**: a name is shown publicly only if the supporter consented and an
  admin published it.
- **Withdrawal**: every confirmation email carries a withdrawal link that erases the signature's
  name, email and other personal fields and adjusts the count.
- **Audit log**: admin logins, publishing, signature moderation, CSV exports, data purges and
  settings changes are recorded.
- **Block editor** for the petition and news articles, with an autosaved working copy and an
  explicit publish step.
- **Interface languages** en/de/fr with URL prefixes (`/en/`, `/de/`, `/fr/`), language switch,
  hreflang links and sitemap.
- **Admin**: signature list and moderation, CSV export, purge of personal data, and a Verification
  Bypass toggle for testing.
- **Single binary**: templates, CSS and JS are embedded; SQLite is pure Go (no cgo). Uploaded images
  are stored on disk in `./uploads`.

Planned:

- **Content in several languages.** Content is stored per language and public pages fall back
  along a language chain the admin orders in Settings, but the editor writes English only; there
  is no way yet to author or review a translation.
- **Machine translation** of content ([ADR-0035](docs/adr/0035-machine-translation-per-slot-openrouter.md)).
  No translation provider is integrated.
- **Per-deployment look** (the *Child Theme* in [CONTEXT.md](CONTEXT.md): colours, site name, logo,
  template overrides). Every deployment currently uses the built-in look.

## Quickstart

Prerequisites: Go 1.26.1 or newer (see `go.mod`), Node.js 22 with npm.

```
npm ci            # Tailwind CLI and the test tooling
make admin        # create admin@example.com / admin123 in petition.db
make dev          # build CSS, run the server on http://localhost:8080
```

Sign in at <http://localhost:8080/admin/login>. For other credentials:
`ADMIN_EMAIL=you@example.org ADMIN_PASSWORD='...' make admin` (rerunning with an existing email
resets its password; `ALLOW_SECOND_ADMIN=1` adds another admin).

Without SMTP settings no mail is sent: emails are only logged, without their links. To try signing
locally, turn on the Verification Bypass on the admin dashboard; signatures are then confirmed
immediately and marked as bypassed.

For a server, `make build` produces `./petition`. Its subcommands are `serve` (default), `migrate`
(apply migrations and exit) and `gc-uploads [--apply]` (list or delete unreferenced uploads). Every
start applies migrations first. The first admin can be created from the environment instead of
the script; see `ADMIN_EMAIL` below.

## Configuration

All configuration comes from environment variables. At startup the server also reads a `.env` file
from the working directory if one exists; it only fills variables that are not already set, so the
real environment always wins ([ADR-0025](docs/adr/0025-dotenv-loading-godotenv-non-override.md)).
`.env.example` lists every key. `make dev` and `make run` pass `ADDR` and `DB_PATH` themselves; override
them on the command line (`make dev ADDR=:9090 DB_PATH=/tmp/dev.db`).

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `DB_PATH` | no | `petition.db` | SQLite database file. |
| `ADDR` | no | `:8080` | Address the HTTP server listens on. |
| `SITE_URL` | with SMTP; set it in production | empty | Public base URL, no trailing slash. Used for email links, canonical and OpenGraph URLs, `robots.txt` and the sitemap. |
| `APP_ENV` | no | empty | `development` makes a missing UI translation key panic instead of logging and returning 500. |
| `ADMIN_EMAIL` | no | empty | With `ADMIN_PASSWORD_HASH`: creates this admin at startup if no admin exists yet. Set without the hash, startup fails. |
| `ADMIN_PASSWORD_HASH` | with `ADMIN_EMAIL` | empty | Argon2id hash of the admin password: `scripts/create-dummy-admin.sh hash '<password>'`. |
| `CSRF_KEY` | no | random | Read at startup but currently unused: CSRF protection uses a per-browser cookie token and needs no key. |
| `SMTP_HOST` | SMTP group | empty | SMTP server, e.g. Amazon SES `email-smtp.<region>.amazonaws.com`. |
| `SMTP_PORT` | SMTP group | empty | `587` (or `2587`). STARTTLS only; `465` is rejected. |
| `SMTP_USERNAME` | SMTP group | empty | SMTP user. |
| `SMTP_PASSWORD` | SMTP group | empty | SMTP password. Keep it in the environment or `.env`, never in the repo. |
| `SMTP_FROM` | SMTP group | empty | Sender address, also the envelope sender. |
| `SMTP_FROM_NAME` | no | empty | Display name; the sender becomes `Name <address>`. |
| `SMTP_REPLY_TO` | no | empty | `Reply-To` header; omitted when empty. |

The five SMTP group variables are all-or-nothing
([ADR-0024](docs/adr/0024-ses-smtp-mailer-env-configured.md)): none set means emails are only
logged; all five set enables sending; anything in between, a non-numeric or `465` port, or SMTP
without `SITE_URL` stops the server at startup. Note that `.env.example` presets `SMTP_PORT=587`:
clear it if you copy the file and leave the other SMTP fields empty.

## Development workflow

Server-rendered Go + SQLite + Alpine.js. Run `make` for every target.

```
make dev          # build CSS, run the server on :8080
make check        # the gate before every commit: fmt, vet, JS + Go tests, stale CSS, Playwright pin
make e2e          # browser smoke test of the editors (once: npx playwright install chromium)
```

npm is the package manager (not pnpm). The served CSS is generated by Tailwind (`make css`) and
committed; `make check` fails if it is stale.

- Domain terms: [CONTEXT.md](CONTEXT.md)
- Decisions: [docs/adr/](docs/adr/)
- Delivery terms (spec, ticket, oracle, ...): [docs/agents/delivery.md](docs/agents/delivery.md)
- Specs are implemented by AI agents with Sandcastle: `make sandcastle SPEC=<n>`; see
  [docs/agents/sandcastle.md](docs/agents/sandcastle.md).

## License

MIT; see [LICENSE](LICENSE).
