package protocol

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const OwnerTokenEnv = "EDDY_OWNER_TOKEN"

var (
	OwnerAppRole   = []byte("eddy owner app\n")
	OwnerBrainRole = []byte("eddy owner brain\n")
)

// NewOwnerToken returns 32 random bytes as 64 hex characters.
func NewOwnerToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// NewNonce returns a fresh nonce matching ^[A-Za-z0-9]{32,128}$.
func NewNonce() (string, error) { return NewOwnerToken() }

// OwnerProof is hex HMAC-SHA256(token, role + nonce).
func OwnerProof(token string, role []byte, nonce string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write(role)
	mac.Write([]byte(nonce))
	return hex.EncodeToString(mac.Sum(nil))
}

// ValidNonce matches the schema's nonce restriction.
func ValidNonce(n string) bool {
	if len(n) < 32 || len(n) > 128 {
		return false
	}
	for _, r := range n {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// VerifyOwner checks a presented proof without leaking timing, returning the
// brain's proof for session.created. A nil token means this brain was started
// by hand: there is no owner and no proof.
func VerifyOwner(token, nonce, presented string) (reply string, ok bool) {
	if token == "" || !ValidNonce(nonce) || len(presented) != 64 {
		return "", false
	}
	want := OwnerProof(token, OwnerAppRole, nonce)
	if !hmac.Equal([]byte(strings.ToLower(presented)), []byte(want)) {
		return "", false
	}
	return OwnerProof(token, OwnerBrainRole, nonce), true
}
