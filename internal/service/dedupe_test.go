package service_test

import (
	"context"
	"testing"
	"time"

	"petition/internal/domain"
	"petition/internal/service"
	"petition/internal/testhelper"
)

func TestSign_dedupeConfirmed_sendsAlreadySignedNotice(t *testing.T) {
	app := testhelper.NewApp(t)

	// Sign and confirm
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step 1: %v", err)
	}
	token := app.Mailer.CallsTo("alice@example.com")[0].Token
	if _, err := app.ConfirmationService.Confirm(token); err != nil {
		t.Fatalf("Confirm: %v", err)
	}

	// Re-submit with same email
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("second Sign: %v", err)
	}

	// Only 1 signature row (not 2)
	var count int
	if err := app.DB.QueryRow(`SELECT COUNT(*) FROM signatures WHERE email = ?`, "alice@example.com").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("signature rows = %d, want 1 (no duplicate)", count)
	}

	// Worker sends already_signed notice
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step 2: %v", err)
	}
	notices := app.Mailer.CallsOfKindTo(domain.EmailAlreadySigned, "alice@example.com")
	if len(notices) != 1 {
		t.Errorf("already_signed notices = %d, want 1", len(notices))
	}
}

func TestSign_dedupeConfirmed_noDBChange(t *testing.T) {
	app := testhelper.NewApp(t)

	// Sign, confirm, then re-submit
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	token := app.Mailer.CallsTo("alice@example.com")[0].Token
	if _, err := app.ConfirmationService.Confirm(token); err != nil {
		t.Fatalf("Confirm: %v", err)
	}

	// Count before
	var countBefore int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countBefore) //nolint:errcheck

	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("second Sign: %v", err)
	}

	// Count unchanged
	var countAfter int
	app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&countAfter) //nolint:errcheck
	if countAfter != countBefore {
		t.Errorf("confirmed_count changed: %d → %d", countBefore, countAfter)
	}
}

func TestSign_dedupePending_resendsConfirmation(t *testing.T) {
	app := testhelper.NewApp(t)

	// Sign (now pending)
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step 1: %v", err)
	}

	// Re-submit with same email (pending)
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("second Sign: %v", err)
	}

	// Worker sends another confirmation (resend)
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step 2: %v", err)
	}
	calls := app.Mailer.CallsOfKindTo(domain.EmailConfirmation, "alice@example.com")
	if len(calls) != 2 {
		t.Errorf("confirmation emails = %d, want 2 (original + resend)", len(calls))
	}

	// Still only 1 signature row
	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM signatures WHERE email = ?`, "alice@example.com").Scan(&count) //nolint:errcheck
	if count != 1 {
		t.Errorf("signature rows = %d, want 1", count)
	}
}

func TestSign_dedupeRejected_sendsAlreadyOnFileNotice(t *testing.T) {
	app := testhelper.NewApp(t)

	// Sign and drain the initial confirmation job
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker (drain confirmation): %v", err)
	}

	// Manually reject the signature (simulating admin rejection)
	now := app.Clock.Now()
	if _, err := app.DB.Exec(`UPDATE signatures SET rejected_at = ? WHERE email = ?`, now, "alice@example.com"); err != nil {
		t.Fatalf("reject: %v", err)
	}

	// Re-submit
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("second Sign (rejected): %v", err)
	}

	// No new signature row
	var count int
	app.DB.QueryRow(`SELECT COUNT(*) FROM signatures WHERE email = ?`, "alice@example.com").Scan(&count) //nolint:errcheck
	if count != 1 {
		t.Errorf("signature rows = %d, want 1 (no resurrection)", count)
	}

	// Worker sends already_on_file notice
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	notices := app.Mailer.CallsOfKindTo(domain.EmailAlreadyOnFile, "alice@example.com")
	if len(notices) != 1 {
		t.Errorf("already_on_file notices = %d, want 1", len(notices))
	}
}

func TestSign_noticeSuppressionCooldown(t *testing.T) {
	app := testhelper.NewApp(t)

	// Sign and confirm
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	token := app.Mailer.CallsTo("alice@example.com")[0].Token
	if _, err := app.ConfirmationService.Confirm(token); err != nil {
		t.Fatalf("Confirm: %v", err)
	}

	// Re-submit twice in quick succession — only one notice should be sent
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("second Sign: %v", err)
	}
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("third Sign: %v", err)
	}

	// Drain the worker
	for i := 0; i < 3; i++ {
		app.Worker.Step(context.Background()) //nolint:errcheck
	}

	notices := app.Mailer.CallsOfKindTo(domain.EmailAlreadySigned, "alice@example.com")
	if len(notices) != 1 {
		t.Errorf("already_signed notices = %d, want 1 (suppressed)", len(notices))
	}

	// After cooldown expires, another notice is sent
	app.Clock.Advance(service.NoticeCooldown + time.Second)
	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign after cooldown: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker after cooldown: %v", err)
	}
	notices2 := app.Mailer.CallsOfKindTo(domain.EmailAlreadySigned, "alice@example.com")
	if len(notices2) != 2 {
		t.Errorf("already_signed notices after cooldown = %d, want 2", len(notices2))
	}
}
