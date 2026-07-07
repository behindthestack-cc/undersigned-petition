package web

import (
	"net/http/httptest"
	"testing"

	"petition/internal/web/i18n"
)

// TestRecoverI18nPanic_prodRespondsWith500 checks that in prod mode (devMode
// false) a MissingKeyError panic — as Loc.T raises on an unknown catalog key
// — is turned into a 500 rather than crashing the process. See ADR-0023's
// "loud on missing" design: panic in dev, log + 500 in prod.
func TestRecoverI18nPanic_prodRespondsWith500(t *testing.T) {
	h := &Handler{devMode: false}
	w := httptest.NewRecorder()

	func() {
		defer h.recoverI18nPanic(w)
		panic(i18n.MissingKeyError{Key: "nav.newz"})
	}()

	if w.Code != 500 {
		t.Errorf("status = %d, want 500", w.Code)
	}
}

// TestRecoverI18nPanic_devRepanics checks that in dev mode the same panic is
// re-raised instead of swallowed — a developer should see it immediately.
func TestRecoverI18nPanic_devRepanics(t *testing.T) {
	h := &Handler{devMode: true}
	w := httptest.NewRecorder()

	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected recoverI18nPanic to re-panic in dev mode")
		}
		if _, ok := r.(i18n.MissingKeyError); !ok {
			t.Fatalf("re-panicked value = %T, want i18n.MissingKeyError", r)
		}
	}()

	func() {
		defer h.recoverI18nPanic(w)
		panic(i18n.MissingKeyError{Key: "nav.newz"})
	}()
}

// TestRecoverI18nPanic_othersRepanicRegardless checks a panic that isn't ours
// is never swallowed, in either mode.
func TestRecoverI18nPanic_othersRepanicRegardless(t *testing.T) {
	h := &Handler{devMode: false}
	w := httptest.NewRecorder()

	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected recoverI18nPanic to re-panic an unrelated panic")
		}
	}()

	func() {
		defer h.recoverI18nPanic(w)
		panic("some unrelated failure")
	}()
}
