package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"petition/internal/domain"
	"petition/internal/mailer"
	"petition/internal/service"
	"petition/internal/store"
)

type emailJobStore interface {
	ClaimEmailJob(now time.Time) (*store.EmailJob, error)
	MarkEmailJobDone(id int64, now time.Time) error
	FailEmailJob(id int64, nextAttempt time.Time) error
	DeadLetterEmailJob(id int64, lastError string, now time.Time) error
}

// EmailWorker drains the email_jobs queue and sends mail via the Mailer.
type EmailWorker struct {
	store  emailJobStore
	mailer domain.Mailer
	clock  domain.Clock
	poll   time.Duration
}

func NewEmailWorker(s emailJobStore, mailer domain.Mailer, clock domain.Clock, poll time.Duration) *EmailWorker {
	return &EmailWorker{store: s, mailer: mailer, clock: clock, poll: poll}
}

// Step claims and processes one due job. Returns nil when no job is available.
func (w *EmailWorker) Step(ctx context.Context) error {
	now := w.clock.Now()
	job, err := w.store.ClaimEmailJob(now)
	if err != nil {
		return fmt.Errorf("worker claim: %w", err)
	}
	if job == nil {
		return nil
	}

	sendErr := w.dispatch(job)
	if sendErr != nil {
		errMsg := sendErr.Error()
		if mailer.IsPermanentError(sendErr) {
			if deadErr := w.store.DeadLetterEmailJob(job.ID, errMsg, now); deadErr != nil {
				log.Printf("worker: dead-letter email job %d: %v", job.ID, deadErr)
			}
		} else if job.Attempts >= store.MaxEmailAttempts {
			if deadErr := w.store.DeadLetterEmailJob(job.ID, errMsg, now); deadErr != nil {
				log.Printf("worker: dead-letter email job %d: %v", job.ID, deadErr)
			}
		} else {
			next := now.Add(service.RetryDelay(job.Attempts))
			if failErr := w.store.FailEmailJob(job.ID, next); failErr != nil {
				log.Printf("worker: fail email job %d: %v", job.ID, failErr)
			}
		}
		return nil // send errors are retried or dead-lettered, not bubbled
	}

	if err := w.store.MarkEmailJobDone(job.ID, w.clock.Now()); err != nil {
		log.Printf("worker: mark done job %d: %v", job.ID, err)
	}
	return nil
}

// Run processes jobs in a loop until ctx is cancelled.
func (w *EmailWorker) Run(ctx context.Context) {
	for {
		if err := w.Step(ctx); err != nil {
			log.Printf("worker step error: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(w.poll):
		}
	}
}

func (w *EmailWorker) dispatch(job *store.EmailJob) error {
	locale := job.Locale
	if locale == "" {
		locale = "en"
	}
	switch job.Kind {
	case domain.EmailConfirmation:
		var p domain.ConfirmationPayload
		if err := json.Unmarshal([]byte(job.Payload), &p); err != nil {
			return fmt.Errorf("unmarshal confirmation payload: %w", err)
		}
		return w.mailer.SendConfirmation(job.Address, p.Token, p.WithdrawalToken, locale)
	case domain.EmailAlreadySigned:
		return w.mailer.SendAlreadySigned(job.Address, locale)
	case domain.EmailAlreadyOnFile:
		return w.mailer.SendAlreadyOnFile(job.Address, locale)
	default:
		return fmt.Errorf("unknown job kind: %s", job.Kind)
	}
}
