package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"petition/internal/blocks"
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
	if err := migrateContentDocuments(db); err != nil {
		return fmt.Errorf("migrate content documents: %w", err)
	}
	if err := migrateArticleContentDocuments(db); err != nil {
		return fmt.Errorf("migrate article content documents: %w", err)
	}
	if err := migrateArticlesSourceLocale(db); err != nil {
		return fmt.Errorf("migrate articles source locale: %w", err)
	}
	if err := migrateContentDocumentsHash(db); err != nil {
		return fmt.Errorf("migrate content documents hash: %w", err)
	}
	return nil
}

// migrateArticlesStaging adds hero-image and date columns idempotently.
// The content_documents migration handles the body/title document storage.
func migrateArticlesStaging(db *sql.DB) error {
	migrations := []string{
		`ALTER TABLE articles ADD COLUMN published_image_path TEXT`,
		`ALTER TABLE articles ADD COLUMN last_published_at DATETIME`,
	}
	for _, m := range migrations {
		if _, err := db.Exec(m); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return err
		}
	}
	return nil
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

// migrateContentDocuments adds the content_documents table, seeds it from legacy
// petition_versions.body, adds source_locale to petition_versions, then drops
// the legacy body column. Idempotent: safe to run on every boot.
func migrateContentDocuments(db *sql.DB) error {
	// Add source_locale to petition_versions
	if _, err := db.Exec(`ALTER TABLE petition_versions ADD COLUMN source_locale TEXT NOT NULL DEFAULT 'en'`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return fmt.Errorf("add petition_versions.source_locale: %w", err)
	}

	// Check if body column still exists — skip backfill if already dropped
	var hasBody bool
	err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('petition_versions') WHERE name = 'body'`).Scan(&hasBody)
	if err != nil {
		return fmt.Errorf("check petition_versions.body exists: %w", err)
	}

	if hasBody {
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin tx for backfill: %w", err)
		}
		defer tx.Rollback() //nolint:errcheck

		// Backfill content_documents from legacy petition_versions.body — insert-or-do-nothing
		rows, err := tx.Query(`SELECT id, body, COALESCE(source_locale, 'en') FROM petition_versions`)
		if err != nil {
			return fmt.Errorf("query petition versions for backfill: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var id int64
			var body, locale string
			if err := rows.Scan(&id, &body, &locale); err != nil {
				return fmt.Errorf("scan petition version: %w", err)
			}

			doc := blocks.PetitionBodyToDocument(body)
			docJSON, err := json.Marshal(doc)
			if err != nil {
				return fmt.Errorf("marshal document for version %d: %w", id, err)
			}

			for _, stage := range []string{"working", "published"} {
				_, err := tx.Exec(`
					INSERT OR IGNORE INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
					VALUES (?, ?, ?, ?, ?, 1, CURRENT_TIMESTAMP)`,
					"petition_version", id, stage, locale, string(docJSON),
				)
				if err != nil {
					return fmt.Errorf("insert content_document %s for version %d: %w", stage, id, err)
				}
			}
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate petition versions: %w", err)
		}

		// Drop legacy petition_versions.body
		if _, err := tx.Exec(`ALTER TABLE petition_versions DROP COLUMN body`); err != nil && !strings.Contains(err.Error(), "no such column") {
			return fmt.Errorf("drop petition_versions.body: %w", err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit backfill: %w", err)
		}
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

	locale := "en"
	res, err = tx.Exec(
		"INSERT INTO petition_versions (petition_id, source_locale, created_at) VALUES (?, ?, ?)",
		petitionID, locale, clock.Now(),
	)
	if err != nil {
		return fmt.Errorf("seed petition version: %w", err)
	}
	versionID, err := res.LastInsertId()
	if err != nil {
		return err
	}

	doc := blocks.PetitionBodyToDocument(InitialPetitionBody)
	docJSON, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("marshal document: %w", err)
	}

	for _, stage := range []string{"working", "published"} {
		if _, err := tx.Exec(`
			INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			VALUES (?, ?, ?, ?, ?, 1, ?)`,
			"petition_version", versionID, stage, locale, string(docJSON), clock.Now(),
		); err != nil {
			return fmt.Errorf("seed content_document %s: %w", stage, err)
		}
	}

	return tx.Commit()
}

// migrateArticleContentDocuments seeds content_documents from legacy article
// columns, then drops the four legacy columns: body, published_title, published_body.
// Idempotent: safe to run on every boot.
func migrateArticleContentDocuments(db *sql.DB) error {
	var hasBody bool
	err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('articles') WHERE name = 'body'`).Scan(&hasBody)
	if err != nil {
		return fmt.Errorf("check articles.body exists: %w", err)
	}

	if hasBody {
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin tx for article backfill: %w", err)
		}
		defer tx.Rollback() //nolint:errcheck

		rows, err := tx.Query(`SELECT id, title, COALESCE(body,''), COALESCE(published_title,''), COALESCE(published_body,''), COALESCE(image_path,''), status FROM articles`)
		if err != nil {
			return fmt.Errorf("query articles for backfill: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var id int64
			var title, body, pubTitle, pubBody, imagePath, status string
			if err := rows.Scan(&id, &title, &body, &pubTitle, &pubBody, &imagePath, &status); err != nil {
				return fmt.Errorf("scan article: %w", err)
			}

			// Working row always — title and body from the working copy
			wDoc := blocks.ArticleBodyToDocument(title, body)
			wJSON, err := json.Marshal(wDoc)
			if err != nil {
				return fmt.Errorf("marshal working doc for article %d: %w", id, err)
			}
			if _, err := tx.Exec(`
				INSERT OR IGNORE INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
				VALUES (?, ?, ?, 'en', ?, 1, CURRENT_TIMESTAMP)`,
				"article", id, "working", string(wJSON),
			); err != nil {
				return fmt.Errorf("insert article working doc %d: %w", id, err)
			}

			// Published row only when status is published.
			// Legacy published_body might be empty (pre-staging columns did not exist);
			// in that case the working body IS the published body.
			if status == "published" {
				pubDocTitle := pubTitle
				if pubDocTitle == "" {
					pubDocTitle = title
				}
				pubDocBody := pubBody
				if pubDocBody == "" {
					pubDocBody = body
				}
				pDoc := blocks.ArticleBodyToDocument(pubDocTitle, pubDocBody)
				pJSON, err := json.Marshal(pDoc)
				if err != nil {
					return fmt.Errorf("marshal published doc for article %d: %w", id, err)
				}
				if _, err := tx.Exec(`
					INSERT OR IGNORE INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
					VALUES (?, ?, ?, 'en', ?, 1, CURRENT_TIMESTAMP)`,
					"article", id, "published", string(pJSON),
				); err != nil {
					return fmt.Errorf("insert article published doc %d: %w", id, err)
				}

				// Backfill published_image_path and last_published_at for legacy rows
				if _, err := tx.Exec(`
					UPDATE articles SET
						published_image_path = ?,
						last_published_at = COALESCE(last_published_at, published_at)
					WHERE id = ? AND (published_image_path IS NULL OR published_image_path = '')`,
					imagePath, id,
				); err != nil {
					return fmt.Errorf("backfill article %d meta: %w", id, err)
				}
			}
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate articles: %w", err)
		}

		// Drop legacy columns
		for _, col := range []string{"body", "published_title", "published_body"} {
			if _, err := tx.Exec(fmt.Sprintf("ALTER TABLE articles DROP COLUMN %s", col)); err != nil && !strings.Contains(err.Error(), "no such column") {
				return fmt.Errorf("drop articles.%s: %w", col, err)
			}
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit article backfill: %w", err)
		}
	}

	return nil
}

// migrateArticlesSourceLocale adds source_locale to articles idempotently.
func migrateArticlesSourceLocale(db *sql.DB) error {
	_, err := db.Exec(`ALTER TABLE articles ADD COLUMN source_locale TEXT NOT NULL DEFAULT 'en'`)
	if err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return fmt.Errorf("add articles.source_locale: %w", err)
	}
	return nil
}

// migrateContentDocumentsHash adds the last_saved_hash column to content_documents idempotently.
func migrateContentDocumentsHash(db *sql.DB) error {
	_, err := db.Exec(`ALTER TABLE content_documents ADD COLUMN last_saved_hash TEXT`)
	if err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return fmt.Errorf("add content_documents.last_saved_hash: %w", err)
	}
	return nil
}

const schema = `
CREATE TABLE IF NOT EXISTS petitions (
    id              INTEGER PRIMARY KEY,
    goal            INTEGER,
    open            INTEGER NOT NULL DEFAULT 1,
    confirmed_count INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS petition_versions (
    id            INTEGER PRIMARY KEY,
    petition_id   INTEGER NOT NULL REFERENCES petitions(id),
    body          TEXT    NOT NULL DEFAULT '',
    source_locale TEXT    NOT NULL DEFAULT 'en',
    created_at    DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS content_documents (
    entity_type  TEXT    NOT NULL,
    entity_id    INTEGER NOT NULL,
    stage        TEXT    NOT NULL,
    locale       TEXT    NOT NULL,
    document     TEXT    NOT NULL,
    rev          INTEGER NOT NULL DEFAULT 1,
    last_saved_by TEXT,
    last_saved_at DATETIME,
    updated_at   DATETIME NOT NULL,
    PRIMARY KEY (entity_type, entity_id, stage, locale)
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
    image_path          TEXT,
    status              TEXT     NOT NULL DEFAULT 'draft',
    created_at          DATETIME NOT NULL,
    published_at        DATETIME,
    published_image_path TEXT,
    last_published_at   DATETIME
);
`
