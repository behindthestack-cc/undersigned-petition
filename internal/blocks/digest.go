package blocks

import (
	"crypto/sha256"
	"fmt"
)

// DocumentDigest computes the SHA-256 hex digest of the given document bytes.
// The digest is taken over the raw bytes as received (before canonicalization)
// so the client can recompute the same value.
func DocumentDigest(data []byte) string {
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h)
}