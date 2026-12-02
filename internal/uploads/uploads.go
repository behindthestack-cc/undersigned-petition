// Package uploads owns the /uploads/ namespace end to end: where Uploads
// live, how they are named, which types are allowed, the size cap, serving,
// and the Orphan sweep (ADR-0041). It is a leaf: it imports only the
// standard library, so it can be tested over a temp directory alone.
package uploads

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
)

// URLPrefix is the URL path under which every Upload is served.
const URLPrefix = "/uploads/"

// DefaultDir is the upload directory used when the caller does not
// configure one.
const DefaultDir = "./uploads"

// MaxBytes is the maximum size of an upload request body. It is a
// precondition of Store, enforced by LimitBody at the request edge, not by
// Store itself.
const MaxBytes = 10 << 20

// ErrTooLarge is returned when a request body exceeds MaxBytes.
var ErrTooLarge = fmt.Errorf("file too large: maximum 10MB")

// ErrEmpty is returned by Store when given zero bytes.
var ErrEmpty = fmt.Errorf("file is empty")

// UnsupportedTypeError is returned by Store when the sniffed content type is
// not in the allowlist. Detected holds what http.DetectContentType reported.
type UnsupportedTypeError struct {
	Detected string
}

func (e *UnsupportedTypeError) Error() string {
	return "unsupported file type"
}

var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// Uploads owns one upload directory.
type Uploads struct {
	dir string
}

// New returns an Uploads bound to dir.
func New(dir string) *Uploads {
	return &Uploads{dir: dir}
}

// Store validates b as an allowed image type, names it after the SHA-256 of
// its bytes, and writes it to the upload directory if it is not already
// there. It returns the public path (URLPrefix + name).
//
// Store does not check the size of b: MaxBytes is a documented precondition,
// enforced by LimitBody at the request edge.
func (u *Uploads) Store(b []byte) (string, error) {
	if len(b) == 0 {
		return "", ErrEmpty
	}

	sniffed := http.DetectContentType(b)
	ext, ok := allowedImageTypes[sniffed]
	if !ok {
		return "", &UnsupportedTypeError{Detected: sniffed}
	}

	hash := fmt.Sprintf("%x", sha256.Sum256(b))
	name := hash + ext
	dst := filepath.Join(u.dir, name)

	if err := os.MkdirAll(u.dir, 0755); err != nil {
		return "", err
	}

	if _, err := os.Stat(dst); os.IsNotExist(err) {
		f, err := os.Create(dst)
		if err != nil {
			return "", err
		}
		defer f.Close()
		if _, err := f.Write(b); err != nil {
			return "", err
		}
	}

	return URLPrefix + name, nil
}

// LimitBody wraps next so that the request body is capped at MaxBytes
// before anything parses it. It is the one place the size cap is enforced,
// and it counts the whole request body.
func LimitBody(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, MaxBytes)
		next(w, r)
	}
}

// Handler serves the upload directory at URLPrefix. The caller adds its own
// middleware (such as nosniff).
func (u *Uploads) Handler() http.Handler {
	return http.StripPrefix(URLPrefix, http.FileServer(http.Dir(u.dir)))
}
