package blocks

import (
	"crypto/sha256"
	"fmt"
)

// DocumentDigest returns the SHA-256 hex digest of data.
// The caller chooses which bytes to hash (raw or canonicalized).
func DocumentDigest(data []byte) string {
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h)
}
