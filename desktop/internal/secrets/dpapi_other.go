//go:build !windows

package secrets

import "encoding/base64"

// The desktop target is Windows, where dpapi_windows.go is compiled instead.
// Keeping the package testable elsewhere uses a reversible encoding, not a
// security claim; do not ship this fallback.
func protect(data []byte) ([]byte, error) {
	out := make([]byte, base64.StdEncoding.EncodedLen(len(data)))
	base64.StdEncoding.Encode(out, data)
	return out, nil
}
func unprotect(data []byte) ([]byte, error) {
	out := make([]byte, base64.StdEncoding.DecodedLen(len(data)))
	n, err := base64.StdEncoding.Decode(out, data)
	return out[:n], err
}
