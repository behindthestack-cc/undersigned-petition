package store

import (
	"database/sql"
	"fmt"
	"strings"

	"petition/internal/domain"

	_ "modernc.org/sqlite"
)

// InitialPetitionBody is the seeded Petition Body on a fresh database.
// Exported so tests can reference the expected value without hard-coding it.
const InitialPetitionBody = "We the undersigned call upon our leaders to act."

func Open(dsn string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// WAL allows many concurrent readers but only one writer at a time.
	// A single connection serialises all access within the process and prevents
	// SQLITE_BUSY (default busy_timeout is 0ms, so a second concurrent writer
	// fails immediately rather than waiting).
	db.SetMaxOpenConns(1)

	if err := enableWAL(db); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}
	return db, nil
}

// enableWAL switches journal_mode to WAL and verifies the mode actually took
// effect. SQLite silently falls back to DELETE mode on network filesystems.
func enableWAL(db *sql.DB) error {
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return fmt.Errorf("enable WAL: %w", err)
	}
	if mode != "wal" {
		return fmt.Errorf("enable WAL: SQLite reported mode %q (network filesystem?)", mode)
	}
	return nil
}

func Migrate(db *sql.DB) error {
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("exec schema: %w", err)
	}
	if err := migrateArticlesStaging(db); err != nil {
		return fmt.Errorf("migrate articles staging: %w", err)
	}
	if err := migrateEmailJobsLocale(db); err != nil {
		return fmt.Errorf("migrate email jobs locale: %w", err)
	}
	if err := migrateEmailJobsFailedAt(db); err != nil {
		return fmt.Errorf("migrate email jobs failed_at: %w", err)
	}
	return nil
}

// migrateArticlesStaging adds Working Copy / Published Copy columns idempotently
// and backfills existing published Articles so they read as up-to-date.
func migrateArticlesStaging(db *sql.DB) error {
	migrations := []string{
		`ALTER TABLE articles ADD COLUMN published_title TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE articles ADD COLUMN published_body TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE articles ADD COLUMN published_image_path TEXT`,
		`ALTER TABLE articles ADD COLUMN last_published_at DATETIME`,
	}
	for _, m := range migrations {
		if _, err := db.Exec(m); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return err
		}
	}

	// Backfill existing published Articles so their Published Copy reflects
	// their current content (reads as "published, up to date").
	_, err := db.Exec(`
		UPDATE articles SET
			published_title = title,
			published_body = body,
			published_image_path = image_path,
			last_published_at = published_at
		WHERE status = 'published' AND (published_title = '' OR published_title IS NULL)`)
	return err
}

// migrateEmailJobsLocale adds the locale column to email_jobs idempotently.
func migrateEmailJobsLocale(db *sql.DB) error {
	_, err := db.Exec(`ALTER TABLE email_jobs ADD COLUMN locale TEXT NOT NULL DEFAULT 'en'`)
	if err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return err
	}
	return nil
}

// migrateEmailJobsFailedAt adds the failed_at and last_error columns to email_jobs idempotently.
func migrateEmailJobsFailedAt(db *sql.DB) error {
	_, err := db.Exec(`ALTER TABLE email_jobs ADD COLUMN failed_at DATETIME`)
	if err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return err
	}
	_, err = db.Exec(`ALTER TABLE email_jobs ADD COLUMN last_error TEXT`)
	if err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return err
	}
	return nil
}

// Seed inserts exactly one Petition and one initial PetitionVersion if the DB is empty.
func Seed(db *sql.DB, clock domain.Clock) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	var count int
	if err := tx.QueryRow("SELECT COUNT(*) FROM petitions").Scan(&count); err != nil {
		return fmt.Errorf("count petitions: %w", err)
	}
	if count > 0 {
		return nil
	}

	res, err := tx.Exec("INSERT INTO petitions (open) VALUES (1)")
	if err != nil {
		return fmt.Errorf("seed petition: %w", err)
	}
	petitionID, err := res.LastInsertId()
	if err != nil {
		return err
	}

	_, err = tx.Exec(
		"INSERT INTO petition_versions (petition_id, body, created_at) VALUES (?, ?, ?)",
		petitionID, InitialPetitionBody, clock.Now(),
	)
	if err != nil {
		return fmt.Errorf("seed petition version: %w", err)
	}

	return tx.Commit()
}

const schema = `
CREATE TABLE IF NOT EXISTS petitions (
    id              INTEGER PRIMARY KEY,
    goal            INTEGER,
    open            INTEGER NOT NULL DEFAULT 1,
    confirmed_count INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS petition_versions (
    id          INTEGER PRIMARY KEY,
    petition_id INTEGER NOT NULL REFERENCES petitions(id),
    body        TEXT    NOT NULL,
    created_at  DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS signatures (
    id                  INTEGER PRIMARY KEY,
    petition_id         INTEGER NOT NULL REFERENCES petitions(id),
    petition_version_id INTEGER NOT NULL REFERENCES petition_versions(id),
    name                TEXT,
    email               TEXT,
    country             TEXT,
    profession          TEXT,
    comment             TEXT,
    publish_consent     INTEGER NOT NULL DEFAULT 0,
    published           INTEGER NOT NULL DEFAULT 0,
    status              TEXT    NOT NULL DEFAULT 'pending',
    rejected_at         DATETIME,
    verification_method TEXT    NOT NULL DEFAULT 'email',
    created_at          DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS withdrawal_tokens (
    id           INTEGER PRIMARY KEY,
    signature_id INTEGER NOT NULL REFERENCES signatures(id),
    token_hash   TEXT    NOT NULL UNIQUE,
    created_at   DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS tombstones (
    id          INTEGER PRIMARY KEY,
    petition_id INTEGER NOT NULL REFERENCES petitions(id),
    removed_at  DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS confirmation_tokens (
    id           INTEGER PRIMARY KEY,
    signature_id INTEGER NOT NULL REFERENCES signatures(id),
    token_hash   TEXT    NOT NULL UNIQUE,
    expires_at   DATETIME NOT NULL,
    used_at      DATETIME
);

CREATE TABLE IF NOT EXISTS email_jobs (
    id           INTEGER PRIMARY KEY,
    kind         TEXT    NOT NULL,
    address      TEXT    NOT NULL,
    payload      TEXT    NOT NULL,
    locale       TEXT    NOT NULL DEFAULT 'en',
    attempts     INTEGER NOT NULL DEFAULT 0,
    next_attempt DATETIME NOT NULL,
    done_at      DATETIME,
    failed_at    DATETIME,
    last_error   TEXT
);

CREATE TABLE IF NOT EXISTS admin_users (
    id            INTEGER PRIMARY KEY,
    email         TEXT    NOT NULL UNIQUE,
    password_hash TEXT    NOT NULL,
    created_at    DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
    id          INTEGER PRIMARY KEY,
    admin_id    INTEGER NOT NULL REFERENCES admin_users(id),
    token_hash  TEXT    NOT NULL UNIQUE,
    created_at  DATETIME NOT NULL,
    expires_at  DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS login_attempts (
    id           INTEGER PRIMARY KEY,
    email        TEXT    NOT NULL,
    ip           TEXT    NOT NULL,
    succeeded    INTEGER NOT NULL DEFAULT 0,
    attempted_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_log (
    id        INTEGER PRIMARY KEY,
    timestamp DATETIME NOT NULL,
    actor     TEXT     NOT NULL,
    action    TEXT     NOT NULL,
    target_id INTEGER,
    detail    TEXT
);

CREATE TABLE IF NOT EXISTS notice_suppression (
    email   TEXT     NOT NULL,
    kind    TEXT     NOT NULL,
    sent_at DATETIME NOT NULL,
    PRIMARY KEY (email, kind)
);

CREATE TABLE IF NOT EXISTS settings (
    key   TEXT NOT NULL PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS articles (
    id                  INTEGER PRIMARY KEY,
    title               TEXT     NOT NULL,
    slug                TEXT     UNIQUE,
    body                TEXT     NOT NULL DEFAULT '',
    image_path          TEXT,
    status              TEXT     NOT NULL DEFAULT 'draft',
    created_at          DATETIME NOT NULL,
    published_at        DATETIME,
    published_title     TEXT     NOT NULL DEFAULT '',
    published_body      TEXT     NOT NULL DEFAULT '',
    published_image_path TEXT,
    last_published_at   DATETIME
);
`
