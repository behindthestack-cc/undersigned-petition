package service_test

import (
	"context"
	"testing"
	"time"

	"petition/internal/service"
	"petition/internal/testhelper"
)

func TestConfirmationService_Confirm_success(t *testing.T) {
	app := testhelper.NewApp(t)

	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker: %v", err)
	}

	token := app.Mailer.CallsTo("alice@example.com")[0].Token

	outcome, err := app.ConfirmationService.Confirm(token)
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if outcome != service.ConfirmOutcomeSuccess {
		t.Errorf("outcome = %v, want ConfirmOutcomeSuccess", outcome)
	}

	// Signature is confirmed
	var status string
	if err := app.DB.QueryRow(
		`SELECT status FROM signatures WHERE email = ?`, "alice@example.com",
	).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "confirmed" {
		t.Errorf("status = %q, want confirmed", status)
	}

	// confirmed_count incremented
	var count int
	if err := app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("confirmed_count = %d, want 1", count)
	}
}

func TestConfirmationService_Confirm_singleUse(t *testing.T) {
	app := testhelper.NewApp(t)

	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	token := app.Mailer.CallsTo("alice@example.com")[0].Token

	// First confirm
	if _, err := app.ConfirmationService.Confirm(token); err != nil {
		t.Fatalf("first Confirm: %v", err)
	}

	// Second confirm returns AlreadyConfirmed
	outcome, err := app.ConfirmationService.Confirm(token)
	if err != nil {
		t.Fatalf("second Confirm: %v", err)
	}
	if outcome != service.ConfirmOutcomeAlreadyConfirmed {
		t.Errorf("outcome = %v, want ConfirmOutcomeAlreadyConfirmed", outcome)
	}

	// Count still 1
	var count int
	if err := app.DB.QueryRow(`SELECT confirmed_count FROM petitions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("confirmed_count = %d after double confirm, want 1", count)
	}
}

func TestConfirmationService_Confirm_expired(t *testing.T) {
	app := testhelper.NewApp(t)

	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	token := app.Mailer.CallsTo("alice@example.com")[0].Token

	// Advance past TTL
	app.Clock.Advance(8 * 24 * time.Hour)

	outcome, err := app.ConfirmationService.Confirm(token)
	if err != nil {
		t.Fatalf("Confirm expired: %v", err)
	}
	if outcome != service.ConfirmOutcomeExpired {
		t.Errorf("outcome = %v, want ConfirmOutcomeExpired", outcome)
	}

	// Signature still pending
	var status string
	if err := app.DB.QueryRow(
		`SELECT status FROM signatures WHERE email = ?`, "alice@example.com",
	).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "pending" {
		t.Errorf("status = %q after expired confirm, want pending", status)
	}
}

func TestConfirmationService_Resend_issuesnewToken(t *testing.T) {
	app := testhelper.NewApp(t)

	if err := app.SigningService.Sign(signCmd()); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	oldToken := app.Mailer.CallsTo("alice@example.com")[0].Token

	// Expire and resend
	app.Clock.Advance(8 * 24 * time.Hour)
	if err := app.ConfirmationService.Resend(oldToken, "en"); err != nil {
		t.Fatalf("Resend: %v", err)
	}

	if err := app.Worker.Step(context.Background()); err != nil {
		t.Fatalf("worker step 2: %v", err)
	}

	calls := app.Mailer.CallsTo("alice@example.com")
	if len(calls) < 2 {
		t.Fatalf("expected 2 emails (original + resend), got %d", len(calls))
	}
	newToken := calls[1].Token
	if newToken == oldToken {
		t.Error("resent token should differ from the original")
	}

	// New token confirms successfully
	outcome, err := app.ConfirmationService.Confirm(newToken)
	if err != nil {
		t.Fatalf("Confirm new token: %v", err)
	}
	if outcome != service.ConfirmOutcomeSuccess {
		t.Errorf("outcome = %v, want ConfirmOutcomeSuccess", outcome)
	}
}
