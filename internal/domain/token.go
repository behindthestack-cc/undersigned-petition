package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

const TokenTTL = 7 * 24 * time.Hour

// GenerateToken returns a cryptographically random opaque token and its SHA-256 hash.
// The plaintext token is sent to the user; only the hash is stored.
func GenerateToken() (plain, hashed string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generate token: %w", err)
	}
	plain = hex.EncodeToString(b)
	sum := sha256.Sum256(b)
	hashed = hex.EncodeToString(sum[:])
	return plain, hashed, nil
}

// HashToken returns the SHA-256 hash of a plaintext token for lookup.
func HashToken(plain string) string {
	b, err := hex.DecodeString(plain)
	if err != nil {
		// plain was not hex-encoded; hash the raw bytes so lookups always fail gracefully
		sum := sha256.Sum256([]byte(plain))
		return hex.EncodeToString(sum[:])
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
