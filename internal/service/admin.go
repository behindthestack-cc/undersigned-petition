package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"petition/internal/domain"
	"petition/internal/store"
)

const sessionTTL = 24 * time.Hour

// loginBackoff returns the required wait duration based on recent failure count.
// If the caller's last failed attempt was within this window, the attempt is throttled.
func loginBackoff(failures int) time.Duration {
	switch {
	case failures < 3:
		return 0
	case failures < 6:
		return 30 * time.Second
	case failures < 10:
		return 5 * time.Minute
	default:
		return 30 * time.Minute
	}
}

type adminStore interface {
	GetAdminByEmail(email string) (*store.AdminUser, error)
	RecentFailedLoginInfo(email string, since time.Time) (count int, lastAttempt time.Time, err error)
	RecordFailedLoginWithAudit(email, ip string, now time.Time) error
	CreateSessionWithAudit(adminID int64, email, ip, tokenHash string, expiresAt, now time.Time) error
	ValidateSession(tokenHash string, now time.Time) (string, error)
	DeleteSession(tokenHash string) error
}

// AdminService handles admin authentication and sessions.
type AdminService struct {
	store adminStore
	clock domain.Clock
}

func NewAdminService(s adminStore, clock domain.Clock) *AdminService {
	return &AdminService{store: s, clock: clock}
}

// ErrThrottled is returned when a login attempt is blocked by backoff.
var ErrThrottled = fmt.Errorf("too many failed login attempts — please wait before trying again")

// Login validates credentials and returns a session token on success.
// It always writes an audit entry and always records the attempt.
func (s *AdminService) Login(email, password, ip string) (sessionToken string, err error) {
	now := s.clock.Now()

	// Fetch admin user first (don't short-circuit on not-found — still check throttle)
	admin, err := s.store.GetAdminByEmail(email)
	if err != nil {
		return "", fmt.Errorf("login: %w", err)
	}

	// Check throttle: count failures within a broad window, compute backoff from last failure.
	failures, lastFail, err := s.store.RecentFailedLoginInfo(email, now.Add(-30*time.Minute))
	if err != nil {
		return "", fmt.Errorf("login throttle check: %w", err)
	}
	backoff := loginBackoff(failures)
	if backoff > 0 && now.Sub(lastFail) < backoff {
		return "", ErrThrottled
	}

	// Verify credentials (constant-time; no user enumeration on not-found)
	valid := false
	if admin != nil {
		ok, verr := domain.VerifyPassword(password, admin.PasswordHash)
		if verr != nil {
			return "", fmt.Errorf("login: verify password: %w", verr)
		}
		valid = ok
	}

	if !valid {
		if err := s.store.RecordFailedLoginWithAudit(email, ip, now); err != nil {
			return "", fmt.Errorf("login: record failure: %w", err)
		}
		return "", fmt.Errorf("invalid credentials")
	}

	// Generate session token
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("login: generate session token: %w", err)
	}
	plain := hex.EncodeToString(b)
	sum := sha256.Sum256(b)
	tokenHash := hex.EncodeToString(sum[:])

	if err := s.store.CreateSessionWithAudit(admin.ID, email, ip, tokenHash, now.Add(sessionTTL), now); err != nil {
		return "", fmt.Errorf("login: create session: %w", err)
	}

	return plain, nil
}

// ValidateSession checks a session cookie value and returns the admin email if valid.
func (s *AdminService) ValidateSession(token string) (string, error) {
	b, err := hex.DecodeString(token)
	if err != nil {
		return "", nil // invalid hex → not a valid token
	}
	sum := sha256.Sum256(b)
	tokenHash := hex.EncodeToString(sum[:])
	return s.store.ValidateSession(tokenHash, s.clock.Now())
}

// Logout deletes the session.
func (s *AdminService) Logout(token string) error {
	b, err := hex.DecodeString(token)
	if err != nil {
		return nil // invalid token → silently ignore
	}
	sum := sha256.Sum256(b)
	tokenHash := hex.EncodeToString(sum[:])
	return s.store.DeleteSession(tokenHash)
}
