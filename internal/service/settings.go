package service

import (
	"time"

	"petition/internal/domain"
	"petition/internal/web/i18n"
)

type settingsStore interface {
	GetFallbackChain() (string, error)
	SetFallbackChain(value, actor string, now time.Time) error
}

type SettingsService struct {
	store settingsStore
	clock domain.Clock
}

func NewSettingsService(s settingsStore, clock domain.Clock) *SettingsService {
	return &SettingsService{store: s, clock: clock}
}

// ChainEntry is one locale in the fallback chain with its position.
type ChainEntry struct {
	Code    string
	Endonym string
	Index   int
	First   bool
	Last    bool
}

// GetSettingsView returns the data needed to render the settings page.
func (s *SettingsService) GetSettingsView() ([]ChainEntry, error) {
	raw, err := s.store.GetFallbackChain()
	if err != nil {
		return nil, err
	}
	codes := i18n.NormaliseFallbackChain(raw)
	entries := make([]ChainEntry, len(codes))
	for i, code := range codes {
		loc, ok := i18n.Lookup(code)
		if !ok {
			loc = i18n.Locale{Code: code, Endonym: code}
		}
		entries[i] = ChainEntry{
			Code:    code,
			Endonym: loc.Endonym,
			Index:   i,
			First:   i == 0,
			Last:    i == len(codes)-1,
		}
	}
	return entries, nil
}

// MoveInChain moves a locale up or down in the fallback chain and persists it.
func (s *SettingsService) MoveInChain(locale, direction, actor string) error {
	raw, err := s.store.GetFallbackChain()
	if err != nil {
		return err
	}
	codes := i18n.NormaliseFallbackChain(raw)

	idx := -1
	for i, c := range codes {
		if c == locale {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil
	}

	if direction == "up" && idx > 0 {
		codes[idx], codes[idx-1] = codes[idx-1], codes[idx]
	} else if direction == "down" && idx < len(codes)-1 {
		codes[idx], codes[idx+1] = codes[idx+1], codes[idx]
	} else {
		return nil
	}

	value := ""
	for i, code := range codes {
		if i > 0 {
			value += ","
		}
		value += code
	}

	return s.store.SetFallbackChain(value, actor, s.clock.Now())
}

func (s *SettingsService) HasFallbackChain() (bool, error) {
	raw, err := s.store.GetFallbackChain()
	if err != nil {
		return false, err
	}
	return raw != "", nil
}

func (s *SettingsService) GetRawChain() (string, error) {
	return s.store.GetFallbackChain()
}