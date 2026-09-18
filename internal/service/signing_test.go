package service_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"petition/internal/domain"
	"petition/internal/service"
	"petition/internal/testhelper"
)

func TestSigningService_Sign_createsPendingSignature(t *testing.T) {
	app := testhelper.NewApp(t)

	err := app.SigningService.Sign(signCmd())
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	// Signature row exists with status=pending
	var status, email string
	row := app.DB.QueryRow(`SELECT status, email FROM signatures WHERE email = ?`, "alice@example.com")
	if err := row.Scan(&status, &email); err != nil {
		t.Fatalf("query signature: %v", err)
	}
	if status != "pending" {
		t.Errorf("status = %q, want pending", status)
	}

	// Confirmation token stored (hashed, never plaintext)
	var tokenHash string
	row = app.DB.QueryRow(`
		SELECT ct.token_hash
		FROM confirmation_tokens ct
		JOIN signatures s ON s.id = ct.signature_id
		WHERE s.email = ?`, "alice@example.com")
	if err := row.Scan(&tokenHash); err != nil {
		t.Fatalf("query confirmation token: %v", err)
	}
	if len(tokenHash) != 64 { // 32-byte SHA-256 as hex
		t.Errorf("token_hash length = %d, want 64", len(tokenHash))
	}

	// EmailJob enqueued
	var jobCount int
	if err := app.DB.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE address = ?`, "alice@example.com").Scan(&jobCount); err != nil {
		t.Fatalf("query email jobs: %v", err)
	}
	if jobCount != 1 {
		t.Errorf("email jobs = %d, want 1", jobCount)
	}

	// Token TTL is ~7 days from Clock.Now()
	var expiresAt time.Time
	if err := app.DB.QueryRow(`
		SELECT ct.expires_at
		FROM confirmation_tokens ct
		JOIN signatures s ON s.id = ct.signature_id
		WHERE s.email = ?`, "alice@example.com").Scan(&expiresAt); err != nil {
		t.Fatalf("query token expiry: %v", err)
	}
	wantExpiry := app.Clock.Now().Add(7 * 24 * time.Hour)
	diff := expiresAt.Sub(wantExpiry)
	if diff < -time.Second || diff > time.Second {
		t.Errorf("token expires_at = %v, want ~%v", expiresAt, wantExpiry)
	}
}

func TestSigningService_Sign_stampsPetitionVersion(t *testing.T) {
	app := testhelper.NewApp(t)

	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}

	var versionID int64
	if err := app.DB.QueryRow(`
		SELECT petition_version_id FROM signatures WHERE email = ?`, "alice@example.com").Scan(&versionID); err != nil {
		t.Fatalf("query version_id: %v", err)
	}
	if versionID == 0 {
		t.Error("petition_version_id not stamped on signature")
	}
}

func TestSigningService_Sign_persistsOptionalFields(t *testing.T) {
	app := testhelper.NewApp(t)

	cmd := signCmd()
	cmd.Country = "DE"
	cmd.Profession = "Engineer"
	cmd.Comment = "I agree"
	cmd.PublishConsent = true

	if err := app.SigningService.Sign(cmd); err != nil {
		t.Fatalf("Sign: %v", err)
	}

	var country, profession, comment sql.NullString
	var publishConsent bool
	if err := app.DB.QueryRow(`
		SELECT country, profession, comment, publish_consent
		FROM signatures WHERE email = ?`, "alice@example.com").
		Scan(&country, &profession, &comment, &publishConsent); err != nil {
		t.Fatalf("query optional fields: %v", err)
	}
	if country.String != "DE" {
		t.Errorf("country = %q, want DE", country.String)
	}
	if profession.String != "Engineer" {
		t.Errorf("profession = %q, want Engineer", profession.String)
	}
	if comment.String != "I agree" {
		t.Errorf("comment = %q, want 'I agree'", comment.String)
	}
	if !publishConsent {
		t.Error("publish_consent = false, want true")
	}
}

func TestEmailWorker_sendsConfirmationEmail(t *testing.T) {
	app := testhelper.NewApp(t)

	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}

	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("Worker.Step: %v", err)
	}

	calls := app.Mailer.CallsTo("alice@example.com")
	if len(calls) != 1 {
		t.Fatalf("mailer calls = %d, want 1", len(calls))
	}
	if calls[0].Kind != domain.EmailConfirmation {
		t.Errorf("call kind = %q, want confirmation", calls[0].Kind)
	}
	if calls[0].Token == "" {
		t.Error("confirmation token in email is empty")
	}
}

func TestEmailWorker_retriesOnFailure(t *testing.T) {
	app := testhelper.NewApp(t)

	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}

	// First attempt fails
	app.Mailer.FailNext = true
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("Worker.Step (attempt 1): %v", err)
	}

	// No successful call recorded yet
	if got := len(app.Mailer.CallsTo("alice@example.com")); got != 0 {
		t.Errorf("calls after failed attempt = %d, want 0", got)
	}

	// Without advancing clock, job is not yet due (next_attempt is in the future)
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("Worker.Step (attempt 2 too early): %v", err)
	}
	if got := len(app.Mailer.CallsTo("alice@example.com")); got != 0 {
		t.Errorf("calls before retry window = %d, want 0", got)
	}

	// Advance past the retry delay (1 minute after attempt 1)
	app.Clock.Advance(2 * time.Minute)
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("Worker.Step (retry): %v", err)
	}
	if got := len(app.Mailer.CallsTo("alice@example.com")); got != 1 {
		t.Errorf("calls after retry = %d, want 1", got)
	}
}

func signCmd() service.SignCommand {
	return service.SignCommand{
		Name:  "Alice Supporter",
		Email: "alice@example.com",
	}
}

func TestEmailWorker_deadLettersAfterMaxAttempts(t *testing.T) {
	app := testhelper.NewApp(t)

	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}

	maxAttempts := 8

	for attempt := 0; attempt < maxAttempts; attempt++ {
		app.Mailer.FailNext = true

		// Needs a previous job claim (processingLease) to expire
		if attempt > 0 {
			app.Clock.Advance(35 * time.Minute)
		}

		if err := app.Worker.Step(context.Background()); err != nil {
			t.Fatalf("Worker.Step (attempt %d): %v", attempt+1, err)
		}
	}

	// After max attempts, the job should have failed_at set
	var failedAtIsNull bool
	err := app.DB.QueryRow(`SELECT failed_at IS NULL FROM email_jobs`).Scan(&failedAtIsNull)
	if err != nil {
		t.Fatalf("query failed_at: %v", err)
	}
	if failedAtIsNull {
		t.Error("job should have failed_at set after max attempts, but it's still NULL")
	}

	var lastError string
	err = app.DB.QueryRow(`SELECT COALESCE(last_error, '') FROM email_jobs`).Scan(&lastError)
	if err != nil {
		t.Fatalf("query last_error: %v", err)
	}
	if lastError == "" {
		t.Error("last_error should be set after max attempts")
	}

	// No more calls should have succeeded
	if len(app.Mailer.CallsTo("alice@example.com")) > 0 {
		t.Error("no successful call should be recorded after failures")
	}

	// Subsequent Step should not claim the dead-lettered job
	app.Clock.Advance(35 * time.Minute)
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("Worker.Step after dead-letter: %v", err)
	}
}

func TestEmailWorker_deadLettersImmediatelyOnPermanentError(t *testing.T) {
	app := testhelper.NewApp(t)

	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}

	// First attempt fails with a permanent SMTP error (550 = mailbox does not exist)
	app.Mailer.FailNextSMTPCode = 550
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("Worker.Step: %v", err)
	}

	// The job should now be dead-lettered (failed_at IS NOT NULL)
	var failedAtIsNull bool
	err := app.DB.QueryRow(`SELECT failed_at IS NULL FROM email_jobs`).Scan(&failedAtIsNull)
	if err != nil {
		t.Fatalf("query failed_at: %v", err)
	}
	if failedAtIsNull {
		t.Error("job should have failed_at set after permanent error, but it's still NULL")
	}

	var lastError string
	err = app.DB.QueryRow(`SELECT COALESCE(last_error, '') FROM email_jobs`).Scan(&lastError)
	if err != nil {
		t.Fatalf("query last_error: %v", err)
	}
	if lastError == "" {
		t.Error("last_error should be set after permanent error")
	}

	// Subsequent Step should not claim the dead-lettered job
	app.Clock.Advance(35 * time.Minute)
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("Worker.Step after dead-letter: %v", err)
	}
	// Should still have no successful mailer calls
	if len(app.Mailer.CallsTo("alice@example.com")) > 0 {
		t.Error("no successful call should be recorded after permanent error dead-letter")
	}
}
