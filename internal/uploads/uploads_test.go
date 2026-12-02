package uploads

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func sha256Hex(b []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func TestStore(t *testing.T) {
	t.Parallel()

	imageTypes := []struct {
		name    string
		content []byte
		wantExt string
	}{
		{name: "jpeg", content: []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46}, wantExt: ".jpg"},
		{name: "png", content: []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, wantExt: ".png"},
		{name: "webp", content: []byte{0x52, 0x49, 0x46, 0x46, 0x00, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50, 0x56, 0x50}, wantExt: ".webp"},
		{name: "gif", content: []byte{0x47, 0x49, 0x46, 0x38, 0x39, 0x61}, wantExt: ".gif"},
	}
	for _, tc := range imageTypes {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			u := New(dir)

			path, err := u.Store(tc.content)
			if err != nil {
				t.Fatalf("Store: %v", err)
			}
			wantPath := URLPrefix + sha256Hex(tc.content) + tc.wantExt
			if path != wantPath {
				t.Errorf("path = %q, want %q", path, wantPath)
			}

			onDisk, err := os.ReadFile(filepath.Join(dir, sha256Hex(tc.content)+tc.wantExt))
			if err != nil {
				t.Fatalf("reading stored file: %v", err)
			}
			if !bytes.Equal(onDisk, tc.content) {
				t.Errorf("file on disk = %x, want %x", onDisk, tc.content)
			}
		})
	}

	t.Run("empty", func(t *testing.T) {
		u := New(t.TempDir())
		_, err := u.Store(nil)
		if !errors.Is(err, ErrEmpty) {
			t.Errorf("err = %v, want ErrEmpty", err)
		}
	})

	t.Run("unsupported type", func(t *testing.T) {
		cases := []struct {
			name    string
			content []byte
		}{
			{name: "svg", content: []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>")},
			{name: "octet-stream", content: []byte{0x00, 0x01, 0x02, 0x03}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				u := New(t.TempDir())
				_, err := u.Store(tc.content)

				var typeErr *UnsupportedTypeError
				if !errors.As(err, &typeErr) {
					t.Fatalf("err = %v, want *UnsupportedTypeError", err)
				}
				if want := http.DetectContentType(tc.content); typeErr.Detected != want {
					t.Errorf("Detected = %q, want %q", typeErr.Detected, want)
				}
				if typeErr.Error() != "unsupported file type" {
					t.Errorf("Error() = %q, want %q", typeErr.Error(), "unsupported file type")
				}
			})
		}
	})

	t.Run("same bytes twice gives the same path and one file", func(t *testing.T) {
		dir := t.TempDir()
		u := New(dir)
		content := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x01}

		path1, err := u.Store(content)
		if err != nil {
			t.Fatalf("first Store: %v", err)
		}
		path2, err := u.Store(content)
		if err != nil {
			t.Fatalf("second Store: %v", err)
		}
		if path1 != path2 {
			t.Errorf("path1 = %q, path2 = %q, want equal", path1, path2)
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("got %d files, want 1: %v", len(entries), entries)
		}
	})

	t.Run("creates the directory when missing", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "nested", "uploads")
		u := New(dir)

		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("precondition: dir already exists")
		}

		content := []byte{0x47, 0x49, 0x46, 0x38, 0x39, 0x61}
		if _, err := u.Store(content); err != nil {
			t.Fatalf("Store: %v", err)
		}

		if _, err := os.Stat(dir); err != nil {
			t.Errorf("dir not created: %v", err)
		}
	})
}

func TestLimitBody(t *testing.T) {
	t.Parallel()

	handler := LimitBody(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	t.Run("exactly MaxBytes reads fully", func(t *testing.T) {
		body := bytes.NewReader(make([]byte, MaxBytes))
		req := httptest.NewRequest(http.MethodPost, "/", body)
		rr := httptest.NewRecorder()

		handler(rr, req)

		if rr.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", rr.Code)
		}
	})

	t.Run("MaxBytes plus one fails with a MaxBytesError", func(t *testing.T) {
		body := bytes.NewReader(make([]byte, MaxBytes+1))
		req := httptest.NewRequest(http.MethodPost, "/", body)
		rr := httptest.NewRecorder()

		handler(rr, req)

		if rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("status = %d, want 422 (MaxBytesError)", rr.Code)
		}
	})
}

func TestHandler(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	u := New(dir)

	content := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46}
	path, err := u.Store(content)
	if err != nil {
		t.Fatalf("Store: %v", err)
	}

	mux := http.NewServeMux()
	mux.Handle(URLPrefix, u.Handler())

	t.Run("stored file is served", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		if !bytes.Equal(rr.Body.Bytes(), content) {
			t.Errorf("body = %x, want %x", rr.Body.Bytes(), content)
		}
	})

	t.Run("missing name gives 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, URLPrefix+"nope.jpg", nil)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)

		if rr.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rr.Code)
		}
	})
}
