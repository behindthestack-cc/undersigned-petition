package testhelper

import (
	"database/sql"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"petition/internal/domain"
	"petition/internal/service"
	"petition/internal/store"
	"petition/internal/web"
)

// InitialPetitionBody is the Petition Body seeded into every fresh test database.
const InitialPetitionBody = store.InitialPetitionBody

// App is the full application wired against a temporary SQLite database.
// Both test seams — HTTP and domain/service — hang off this struct.
type App struct {
	DB      *sql.DB
	Service *service.PetitionService
	Handler http.Handler
	Mailer  *MailerSpy
	Clock   *FakeClock
}

// NewApp builds the full application against a fresh temp SQLite DB and
// registers cleanup with t.Cleanup. It is the entry point for all tests.
func NewApp(t *testing.T) *App {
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
	svc := service.NewPetitionService(petitionStore)
	handler := web.NewHandler(svc)

	return &App{
		DB:      db,
		Service: svc,
		Handler: handler,
		Mailer:  mailer,
		Clock:   clock,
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
	mu    sync.Mutex
	Calls []MailCall
}

type MailCall struct {
	Kind    string
	Address string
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

var _ domain.Mailer = (*MailerSpy)(nil)
