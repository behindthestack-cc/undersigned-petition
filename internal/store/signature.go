package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// EmailJob is the store-level representation of a queued email send.
type EmailJob struct {
	ID          int64
	Kind        string
	Address     string
	Payload     string
	Attempts    int
	NextAttempt time.Time
}

// ConfirmationPayload is the JSON payload stored in an email_jobs row of kind "confirmation".
type ConfirmationPayload struct {
	Token string `json:"token"`
}

// CreateSignatureInput bundles all data needed to atomically create a pending Signature,
// its ConfirmationToken, and the corresponding EmailJob.
type CreateSignatureInput struct {
	Name           string
	Email          string
	Country        string
	Profession     string
	Comment        string
	PublishConsent bool
	CreatedAt      time.Time

	TokenHash      string
	TokenExpiresAt time.Time
	PlainToken     string // goes into the email job payload; never stored directly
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
		        ORDER BY created_at DESC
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

// CreateSignaturePending atomically inserts a pending Signature, a ConfirmationToken
// (stored as a SHA-256 hash), and an email_jobs row — all in one transaction.
func (s *PetitionStore) CreateSignaturePending(input CreateSignatureInput) (sigID int64, err error) {
	petitionID, versionID, err := s.CurrentPetitionIDs()
	if err != nil {
		return 0, err
	}

	payload, err := json.Marshal(ConfirmationPayload{Token: input.PlainToken})
	if err != nil {
		return 0, fmt.Errorf("marshal email payload: %w", err)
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

	_, err = tx.Exec(`
		INSERT INTO email_jobs (kind, address, payload, attempts, next_attempt)
		VALUES ('confirmation', ?, ?, 0, ?)`,
		input.Email, string(payload), input.CreatedAt,
	)
	if err != nil {
		return 0, fmt.Errorf("insert email job: %w", err)
	}

	return sigID, tx.Commit()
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
		SELECT id, kind, address, payload, attempts, next_attempt
		FROM email_jobs
		WHERE done_at IS NULL AND next_attempt <= ?
		ORDER BY next_attempt
		LIMIT 1`,
		now,
	).Scan(&job.ID, &job.Kind, &job.Address, &job.Payload, &job.Attempts, &job.NextAttempt)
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

func nullableString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}
