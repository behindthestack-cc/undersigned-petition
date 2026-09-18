package testhelper

import (
	"database/sql"
	"errors"
	"net/http"
	"net/textproto"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"petition/internal/domain"
	"petition/internal/service"
	"petition/internal/store"
	"petition/internal/web"
	"petition/internal/worker"
)

// TestAdminEmail and TestAdminPassword are the credentials seeded into every test DB.
const TestAdminEmail = "admin@example.com"
const TestAdminPassword = "testpassword123"

// SeedTestAdmin seeds the test admin user with low-cost argon2id params.
func SeedTestAdmin(t *testing.T, db *sql.DB, clock domain.Clock) {
	t.Helper()
	hash, err := domain.HashPassword(TestAdminPassword, domain.FastArgon2Params)
	if err != nil {
		t.Fatalf("hash admin password: %v", err)
	}
	if err := store.SeedAdmin(db, TestAdminEmail, hash, clock.Now()); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
}

// InitialPetitionBody is the Petition Body seeded into every fresh test database.
const InitialPetitionBody = store.InitialPetitionBody

// App is the full application wired against a temporary SQLite database.
// Both test seams — HTTP and domain/service — hang off this struct.
type App struct {
	DB                  *sql.DB
	Service             *service.PetitionService
	SigningService      *service.SigningService
	ConfirmationService *service.ConfirmationService
	WithdrawalService   *service.WithdrawalService
	AdminService        *service.AdminService
	ArticleService      *service.ArticleService
	PurgeService        *service.PurgeService
	Worker              *worker.EmailWorker
	Handler             http.Handler
	Mailer              *MailerSpy
	Clock               *FakeClock
	CSRFKey             []byte
}

// NewApp builds the full application against a fresh temp SQLite DB and
// registers cleanup with t.Cleanup. It is the entry point for all tests.
func NewApp(t *testing.T) *App {
	t.Helper()
	return NewAppWithRateLimits(t, web.DefaultRateLimitConfig())
}

// NewAppWithRateLimits is like NewApp but uses a custom rate limit configuration.
// Use this in tests that exercise rate limiting behaviour directly.
func NewAppWithRateLimits(t *testing.T, rlConfig web.RateLimitConfig) *App {
	t.Helper()

	clock := &FakeClock{t: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
	mailer := &MailerSpy{}

	dsn := filepath.Join(t.TempDir(), "petition_test.db")
	db, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	if err := store.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := store.Seed(db, clock); err != nil {
		t.Fatalf("seed: %v", err)
	}

	petitionStore := store.NewPetitionStore(db)
	svc := service.NewPetitionService(petitionStore, clock)
	signingSvc := service.NewSigningService(petitionStore, clock)
	confirmationSvc := service.NewConfirmationService(petitionStore, clock)
	withdrawalSvc := service.NewWithdrawalService(petitionStore, clock)
	adminSvc := service.NewAdminService(petitionStore, clock)
	reviewSvc := service.NewReviewService(petitionStore, clock)
	moderationSvc := service.NewModerationService(petitionStore, clock)
	bypassSvc := service.NewBypassService(petitionStore, clock)
	articleSvc := service.NewArticleService(petitionStore, clock)
	purgeSvc := service.NewPurgeService(petitionStore, clock)
	w := worker.NewEmailWorker(petitionStore, mailer, clock, time.Second)

	csrfKey := []byte("test-csrf-key-32-bytes-long!!!!!")
	handler := web.NewHandler(svc, signingSvc, confirmationSvc, adminSvc, withdrawalSvc, reviewSvc, moderationSvc, bypassSvc, articleSvc, purgeSvc, csrfKey, clock, rlConfig, "", false)

	return &App{
		DB:                  db,
		Service:             svc,
		SigningService:      signingSvc,
		ConfirmationService: confirmationSvc,
		WithdrawalService:   withdrawalSvc,
		AdminService:        adminSvc,
		ArticleService:      articleSvc,
		PurgeService:        purgeSvc,
		Worker:              w,
		Handler:             handler,
		Mailer:              mailer,
		Clock:               clock,
		CSRFKey:             csrfKey,
	}
}

// FakeClock is an injectable Clock whose time is fixed and can be advanced.
type FakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// MailerSpy records every call made through the Mailer interface.
type MailerSpy struct {
	mu                sync.Mutex
	Calls             []MailCall
	FailNext          bool // when true, the next send returns an error and resets to false
	FailNextSMTPCode  int  // when non-zero, the next send returns a textproto.Error with this code
}

type MailCall struct {
	Kind            domain.EmailKind
	Address         string
	Token           string
	WithdrawalToken string
	Locale          string
}

func (m *MailerSpy) SendConfirmation(address, confirmToken, withdrawalToken, locale string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailNextSMTPCode > 0 {
		code := m.FailNextSMTPCode
		m.FailNextSMTPCode = 0
		return &textproto.Error{Code: code, Msg: "simulated SMTP error"}
	}
	if m.FailNext {
		m.FailNext = false
		return errors.New("mailer spy: simulated send failure")
	}
	m.Calls = append(m.Calls, MailCall{Kind: domain.EmailConfirmation, Address: address, Token: confirmToken, WithdrawalToken: withdrawalToken, Locale: locale})
	return nil
}

func (m *MailerSpy) SendAlreadySigned(address, locale string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailNextSMTPCode > 0 {
		code := m.FailNextSMTPCode
		m.FailNextSMTPCode = 0
		return &textproto.Error{Code: code, Msg: "simulated SMTP error"}
	}
	if m.FailNext {
		m.FailNext = false
		return errors.New("mailer spy: simulated send failure")
	}
	m.Calls = append(m.Calls, MailCall{Kind: domain.EmailAlreadySigned, Address: address, Locale: locale})
	return nil
}

func (m *MailerSpy) SendAlreadyOnFile(address, locale string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailNextSMTPCode > 0 {
		code := m.FailNextSMTPCode
		m.FailNextSMTPCode = 0
		return &textproto.Error{Code: code, Msg: "simulated SMTP error"}
	}
	if m.FailNext {
		m.FailNext = false
		return errors.New("mailer spy: simulated send failure")
	}
	m.Calls = append(m.Calls, MailCall{Kind: domain.EmailAlreadyOnFile, Address: address, Locale: locale})
	return nil
}

// CallsTo returns all recorded calls to a given address.
func (m *MailerSpy) CallsTo(address string) []MailCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MailCall
	for _, c := range m.Calls {
		if c.Address == address {
			out = append(out, c)
		}
	}
	return out
}

// CallsOfKindTo returns all recorded calls of a given kind to a given address.
func (m *MailerSpy) CallsOfKindTo(kind domain.EmailKind, address string) []MailCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MailCall
	for _, c := range m.Calls {
		if c.Kind == kind && c.Address == address {
			out = append(out, c)
		}
	}
	return out
}

var _ domain.Mailer = (*MailerSpy)(nil)
