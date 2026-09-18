package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"petition/internal/domain"
)

// MaxEmailAttempts is the maximum number of attempts before a job is dead-lettered.
const MaxEmailAttempts = 8

// EmailJob is the store-level representation of a queued email send.
type EmailJob struct {
	ID          int64
	Kind        domain.EmailKind
	Address     string
	Payload     string
	Locale      string
	Attempts    int
	NextAttempt time.Time
	FailedAt    *time.Time
	LastError   string
}

// CreateSignatureInput bundles all data needed to atomically create a pending Signature,
// its ConfirmationToken, its WithdrawalToken, and the corresponding EmailJob.
type CreateSignatureInput struct {
	Name           string
	Email          string
	Country        string
	Profession     string
	Comment        string
	PublishConsent bool
	Locale         string
	CreatedAt      time.Time

	TokenHash            string
	TokenExpiresAt       time.Time
	PlainToken           string // goes into the email job payload; never stored directly
	WithdrawalTokenHash  string
	PlainWithdrawalToken string // goes into the email job payload; never stored directly
}

// CurrentPetitionIDs returns the ID of the single Petition and the ID of its current PetitionVersion.
func (s *PetitionStore) CurrentPetitionIDs() (petitionID, versionID int64, err error) {
	const q = `
		SELECT p.id, pv.id
		FROM petitions p
		JOIN petition_versions pv
		  ON pv.petition_id = p.id
		  AND pv.id = (
		        SELECT id FROM petition_versions
		        WHERE petition_id = p.id
		        ORDER BY created_at DESC, id DESC
		        LIMIT 1
		      )
		ORDER BY p.id
		LIMIT 1
	`
	if err := s.db.QueryRow(q).Scan(&petitionID, &versionID); err != nil {
		return 0, 0, fmt.Errorf("current petition IDs: %w", err)
	}
	return petitionID, versionID, nil
}

// CreateSignaturePending atomically inserts a pending Signature, a ConfirmationToken,
// a WithdrawalToken (both stored as SHA-256 hashes), and an email_jobs row.
func (s *PetitionStore) CreateSignaturePending(input CreateSignatureInput) (sigID int64, err error) {
	petitionID, versionID, err := s.CurrentPetitionIDs()
	if err != nil {
		return 0, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck

	publishConsent := 0
	if input.PublishConsent {
		publishConsent = 1
	}

	res, err := tx.Exec(`
		INSERT INTO signatures
		  (petition_id, petition_version_id, name, email, country, profession, comment,
		   publish_consent, status, verification_method, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending', 'email', ?)`,
		petitionID, versionID,
		input.Name, input.Email,
		nullableString(input.Country), nullableString(input.Profession), nullableString(input.Comment),
		publishConsent,
		input.CreatedAt,
	)
	if err != nil {
		return 0, fmt.Errorf("insert signature: %w", err)
	}
	sigID, err = res.LastInsertId()
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(`
		INSERT INTO confirmation_tokens (signature_id, token_hash, expires_at)
		VALUES (?, ?, ?)`,
		sigID, input.TokenHash, input.TokenExpiresAt,
	)
	if err != nil {
		return 0, fmt.Errorf("insert confirmation token: %w", err)
	}

	if input.WithdrawalTokenHash != "" {
		_, err = tx.Exec(`
			INSERT INTO withdrawal_tokens (signature_id, token_hash, created_at)
			VALUES (?, ?, ?)`,
			sigID, input.WithdrawalTokenHash, input.CreatedAt,
		)
		if err != nil {
			return 0, fmt.Errorf("insert withdrawal token: %w", err)
		}
	}

	if err := enqueueConfirmation(tx, input.Email, domain.ConfirmationPayload{
		Token:           input.PlainToken,
		WithdrawalToken: input.PlainWithdrawalToken,
	}, input.Locale, input.CreatedAt); err != nil {
		return 0, err
	}

	return sigID, tx.Commit()
}

// WithdrawalLookup is the result of looking up a withdrawal token.
type WithdrawalLookup struct {
	Found       bool
	SignatureID int64
	PetitionID  int64
	SigStatus   string
	AlreadyGone bool // true if PII was already purged
}

// LookupWithdrawalToken finds a withdrawal token by its SHA-256 hash.
func (s *PetitionStore) LookupWithdrawalToken(tokenHash string) (WithdrawalLookup, error) {
	var result WithdrawalLookup
	var emailNull sql.NullString
	err := s.db.QueryRow(`
		SELECT wt.signature_id, sig.petition_id, sig.status, sig.email
		FROM withdrawal_tokens wt
		JOIN signatures sig ON sig.id = wt.signature_id
		WHERE wt.token_hash = ?`, tokenHash,
	).Scan(&result.SignatureID, &result.PetitionID, &result.SigStatus, &emailNull)
	if err == sql.ErrNoRows {
		return WithdrawalLookup{}, nil
	}
	if err != nil {
		return WithdrawalLookup{}, fmt.Errorf("lookup withdrawal token: %w", err)
	}
	result.Found = true
	result.AlreadyGone = !emailNull.Valid // NULL email = PII already purged
	return result, nil
}

// WithdrawSignature purges PII from the signature and inserts a Tombstone.
// If the signature was confirmed, it also decrements the petition's confirmed_count.
// This is irreversible.
func (s *PetitionStore) WithdrawSignature(sigID, petitionID int64, wasConfirmed bool, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	// Purge all PII fields
	if _, err = tx.Exec(`
		UPDATE signatures SET
			name = '', email = NULL, country = NULL, profession = NULL, comment = NULL,
			publish_consent = 0, published = 0
		WHERE id = ?`, sigID,
	); err != nil {
		return fmt.Errorf("purge signature PII: %w", err)
	}

	// Insert Tombstone
	if _, err = tx.Exec(
		`INSERT INTO tombstones (petition_id, removed_at) VALUES (?, ?)`,
		petitionID, now,
	); err != nil {
		return fmt.Errorf("insert tombstone: %w", err)
	}

	// Decrement count if it was a confirmed, non-rejected signature
	if wasConfirmed {
		var rejectedAt sql.NullTime
		if err := tx.QueryRow(
			`SELECT rejected_at FROM signatures WHERE id = ?`, sigID,
		).Scan(&rejectedAt); err != nil {
			return fmt.Errorf("check rejected status: %w", err)
		}
		if !rejectedAt.Valid {
			if _, err = tx.Exec(
				`UPDATE petitions SET confirmed_count = confirmed_count - 1 WHERE id = ?`,
				petitionID,
			); err != nil {
				return fmt.Errorf("decrement confirmed count: %w", err)
			}
		}
	}

	return tx.Commit()
}

// processingLease is how far into the future next_attempt is pushed when a job is claimed.
// It acts as a soft processing lease: if the worker dies before marking the job done or
// failed, the job becomes re-claimable after this window rather than immediately.
const processingLease = 30 * time.Minute

// ClaimEmailJob returns the next due email job (next_attempt <= now, done_at IS NULL),
// increments its attempt count, and bumps next_attempt by processingLease so a crash
// or MarkEmailJobDone failure does not cause an immediate re-send.
// Returns nil, nil when the queue is empty.
func (s *PetitionStore) ClaimEmailJob(now time.Time) (*EmailJob, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	var job EmailJob
	err = tx.QueryRow(`
		SELECT id, kind, address, payload, locale, attempts, next_attempt
		FROM email_jobs
		WHERE done_at IS NULL AND failed_at IS NULL AND next_attempt <= ?
		ORDER BY next_attempt
		LIMIT 1`,
		now,
	).Scan(&job.ID, &job.Kind, &job.Address, &job.Payload, &job.Locale, &job.Attempts, &job.NextAttempt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim email job query: %w", err)
	}

	_, err = tx.Exec(`
		UPDATE email_jobs SET attempts = attempts + 1, next_attempt = ? WHERE id = ?`,
		now.Add(processingLease), job.ID,
	)
	if err != nil {
		return nil, fmt.Errorf("increment attempts: %w", err)
	}
	job.Attempts++

	return &job, tx.Commit()
}

// MarkEmailJobDone marks an email job as successfully completed.
func (s *PetitionStore) MarkEmailJobDone(id int64, now time.Time) error {
	_, err := s.db.Exec(`UPDATE email_jobs SET done_at = ? WHERE id = ?`, now, id)
	if err != nil {
		return fmt.Errorf("mark email job done: %w", err)
	}
	return nil
}

// FailEmailJob schedules an email job for a retry at nextAttempt.
func (s *PetitionStore) FailEmailJob(id int64, nextAttempt time.Time) error {
	_, err := s.db.Exec(`UPDATE email_jobs SET next_attempt = ? WHERE id = ?`, nextAttempt, id)
	if err != nil {
		return fmt.Errorf("fail email job: %w", err)
	}
	return nil
}

// DeadLetterEmailJob marks an email job as permanently failed with a last_error.
func (s *PetitionStore) DeadLetterEmailJob(id int64, lastError string, now time.Time) error {
	_, err := s.db.Exec(`UPDATE email_jobs SET failed_at = ?, last_error = ? WHERE id = ?`, now, lastError, id)
	if err != nil {
		return fmt.Errorf("dead-letter email job: %w", err)
	}
	return nil
}

// FailedEmailJobsCount returns the count of dead-lettered email jobs.
func (s *PetitionStore) FailedEmailJobsCount() (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE failed_at IS NOT NULL`).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count failed email jobs: %w", err)
	}
	return count, nil
}

// TokenLookup is the result of looking up a confirmation token by hash.
type TokenLookup struct {
	Found       bool
	SignatureID int64
	UsedAt      sql.NullTime
	ExpiresAt   time.Time
	SigStatus   string
	SigEmail    string
	RejectedAt  sql.NullTime
}

// LookupConfirmationToken finds a confirmation token row by its hash.
// Returns an empty TokenLookup (Found=false) when the hash is unknown.
func (s *PetitionStore) LookupConfirmationToken(tokenHash string) (TokenLookup, error) {
	var result TokenLookup
	err := s.db.QueryRow(`
		SELECT ct.signature_id, ct.used_at, ct.expires_at, sig.status, sig.email, sig.rejected_at
		FROM confirmation_tokens ct
		JOIN signatures sig ON sig.id = ct.signature_id
		WHERE ct.token_hash = ?`, tokenHash).
		Scan(&result.SignatureID, &result.UsedAt, &result.ExpiresAt, &result.SigStatus, &result.SigEmail, &result.RejectedAt)
	if err == sql.ErrNoRows {
		return TokenLookup{}, nil
	}
	if err != nil {
		return TokenLookup{}, fmt.Errorf("lookup confirmation token: %w", err)
	}
	result.Found = true
	return result, nil
}

// ConfirmSignature atomically marks the confirmation token used, sets the signature to
// confirmed, and increments the petition's cached confirmed_count.
// Returns an error if the signature is rejected (rejected_at IS NOT NULL).
func (s *PetitionStore) ConfirmSignature(sigID int64, tokenHash string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	// Check rejection status before confirming
	var rejectedAt sql.NullTime
	if err := tx.QueryRow(
		`SELECT rejected_at FROM signatures WHERE id = ?`, sigID,
	).Scan(&rejectedAt); err != nil {
		return fmt.Errorf("confirm: check rejected: %w", err)
	}
	if rejectedAt.Valid {
		return fmt.Errorf("confirm: signature is rejected")
	}

	if _, err = tx.Exec(
		`UPDATE confirmation_tokens SET used_at = ? WHERE token_hash = ?`, now, tokenHash,
	); err != nil {
		return fmt.Errorf("mark token used: %w", err)
	}

	if _, err = tx.Exec(
		`UPDATE signatures SET status = 'confirmed', verification_method = 'email' WHERE id = ?`, sigID,
	); err != nil {
		return fmt.Errorf("confirm signature: %w", err)
	}

	if _, err = tx.Exec(`
		UPDATE petitions SET confirmed_count = confirmed_count + 1
		WHERE id = (SELECT petition_id FROM signatures WHERE id = ?)`, sigID,
	); err != nil {
		return fmt.Errorf("increment confirmed count: %w", err)
	}

	return tx.Commit()
}

// ReissueConfirmation inserts a new confirmation token and email job for a signature.
// Used when the original token was expired.
// Returns an error if the signature is rejected.
func (s *PetitionStore) ReissueConfirmation(sigID int64, email, newTokenHash, newPlainToken string, expiresAt, now time.Time, locale string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	// Check rejection status
	var rejectedAt sql.NullTime
	if err := tx.QueryRow(
		`SELECT rejected_at FROM signatures WHERE id = ?`, sigID,
	).Scan(&rejectedAt); err != nil {
		return fmt.Errorf("reissue: check rejected: %w", err)
	}
	if rejectedAt.Valid {
		return fmt.Errorf("reissue: signature is rejected")
	}

	if _, err = tx.Exec(
		`INSERT INTO confirmation_tokens (signature_id, token_hash, expires_at) VALUES (?, ?, ?)`,
		sigID, newTokenHash, expiresAt,
	); err != nil {
		return fmt.Errorf("insert new confirmation token: %w", err)
	}

	if err := enqueueConfirmation(tx, email, domain.ConfirmationPayload{Token: newPlainToken}, locale, now); err != nil {
		return err
	}

	return tx.Commit()
}

// SignatureSummary is the minimal signature data needed for dedupe decisions.
type SignatureSummary struct {
	ID         int64
	Email      string
	Status     string
	RejectedAt sql.NullTime
}

// FindSignatureByEmail returns the active (non-tombstoned) signature for an email, or nil if not found.
func (s *PetitionStore) FindSignatureByEmail(email string) (*SignatureSummary, error) {
	var sig SignatureSummary
	err := s.db.QueryRow(
		`SELECT id, email, status, rejected_at FROM signatures WHERE email = ? LIMIT 1`, email,
	).Scan(&sig.ID, &sig.Email, &sig.Status, &sig.RejectedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find signature by email: %w", err)
	}
	return &sig, nil
}

// isNoticeSuppressed returns true if a notice of the given kind was sent to email within the cooldown window.
// Must be called within a transaction (uses tx).
func isNoticeSuppressed(tx *sql.Tx, email, kind string, cooldownSince time.Time) (bool, error) {
	var count int
	if err := tx.QueryRow(
		`SELECT COUNT(*) FROM notice_suppression WHERE email = ? AND kind = ? AND sent_at > ?`,
		email, kind, cooldownSince,
	).Scan(&count); err != nil {
		return false, fmt.Errorf("check notice suppression: %w", err)
	}
	return count > 0, nil
}

// upsertSuppression updates the sent_at for this email+kind in notice_suppression.
func upsertSuppression(tx *sql.Tx, email, kind string, now time.Time) error {
	_, err := tx.Exec(
		`INSERT INTO notice_suppression (email, kind, sent_at) VALUES (?, ?, ?)
		 ON CONFLICT(email, kind) DO UPDATE SET sent_at = excluded.sent_at`,
		email, kind, now,
	)
	return err
}

// ResendPendingConfirmation atomically checks suppression, generates a new confirmation token,
// inserts it and an email job, and updates notice_suppression. Returns true if the email was sent.
// Returns an error if the signature is rejected.
func (s *PetitionStore) ResendPendingConfirmation(sigID int64, email, newTokenHash, newPlainToken string, expiresAt, cooldownSince, now time.Time, locale string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck

	// Check rejection status
	var rejectedAt sql.NullTime
	if err := tx.QueryRow(
		`SELECT rejected_at FROM signatures WHERE id = ?`, sigID,
	).Scan(&rejectedAt); err != nil {
		return false, fmt.Errorf("resend: check rejected: %w", err)
	}
	if rejectedAt.Valid {
		return false, fmt.Errorf("resend: signature is rejected")
	}

	suppressed, err := isNoticeSuppressed(tx, email, "confirmation_resend", cooldownSince)
	if err != nil {
		return false, err
	}
	if suppressed {
		return false, tx.Commit()
	}

	if _, err = tx.Exec(
		`INSERT INTO confirmation_tokens (signature_id, token_hash, expires_at) VALUES (?, ?, ?)`,
		sigID, newTokenHash, expiresAt,
	); err != nil {
		return false, fmt.Errorf("insert confirmation token (resend): %w", err)
	}

	if err := enqueueConfirmation(tx, email, domain.ConfirmationPayload{Token: newPlainToken}, locale, now); err != nil {
		return false, err
	}

	if err := upsertSuppression(tx, email, "confirmation_resend", now); err != nil {
		return false, fmt.Errorf("upsert suppression (resend): %w", err)
	}

	return true, tx.Commit()
}

// EnqueueNoticeSuppressed atomically checks suppression and enqueues an already_signed or
// already_on_file notice job. Returns true if the notice was enqueued.
func (s *PetitionStore) EnqueueNoticeSuppressed(email string, kind domain.EmailKind, cooldownSince, now time.Time, locale string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck

	suppressionKey := string(kind)
	suppressed, err := isNoticeSuppressed(tx, email, suppressionKey, cooldownSince)
	if err != nil {
		return false, err
	}
	if suppressed {
		return false, tx.Commit()
	}

	if err := enqueueNotice(tx, kind, email, locale, now); err != nil {
		return false, err
	}

	if err := upsertSuppression(tx, email, suppressionKey, now); err != nil {
		return false, fmt.Errorf("upsert suppression (notice): %w", err)
	}

	return true, tx.Commit()
}

func nullableString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

func enqueueEmailJob(tx *sql.Tx, kind domain.EmailKind, address string, payload string, locale string, now time.Time) error {
	localeVal := locale
	if localeVal == "" {
		localeVal = "en"
	}
	_, err := tx.Exec(
		`INSERT INTO email_jobs (kind, address, payload, locale, attempts, next_attempt) VALUES (?, ?, ?, ?, 0, ?)`,
		kind, address, payload, localeVal, now,
	)
	if err != nil {
		return fmt.Errorf("insert email job: %w", err)
	}
	return nil
}

func enqueueConfirmation(tx *sql.Tx, address string, p domain.ConfirmationPayload, locale string, now time.Time) error {
	payload, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("marshal confirmation payload: %w", err)
	}
	if err := enqueueEmailJob(tx, domain.EmailConfirmation, address, string(payload), locale, now); err != nil {
		return fmt.Errorf("enqueue confirmation: %w", err)
	}
	return nil
}

func enqueueNotice(tx *sql.Tx, kind domain.EmailKind, address string, locale string, now time.Time) error {
	if err := enqueueEmailJob(tx, kind, address, "{}", locale, now); err != nil {
		return fmt.Errorf("enqueue notice: %w", err)
	}
	return nil
}
