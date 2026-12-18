package mcp

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPMCPRequiresExactBearerToken(t *testing.T) {
	token := strings.Repeat("a", 32)
	h, err := NewHTTPHandler(&fakeControl{}, token)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		auth string
		want int
	}{{"", 401}, {"Bearer wrong", 401}, {"bearer " + token, 401}, {"Bearer " + token, 200}} {
		r := httptest.NewRequest("POST", "http://127.0.0.1/mcp", strings.NewReader("{}"))
		if c.auth != "" {
			r.Header.Set("Authorization", c.auth)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("auth %q: got %d want %d (%s)", c.auth, w.Code, c.want, w.Body.String())
		}
		if c.want == 401 && w.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("missing WWW-Authenticate: %v", w.Header())
		}
		_, _ = io.Copy(io.Discard, w.Body)
	}
	if err := ValidateToken("short"); err == nil {
		t.Fatal("short token accepted")
	}
	if err := ValidateToken("has space " + strings.Repeat("a", 32)); err == nil {
		t.Fatal("space in token accepted")
	}
	if err := ValidateToken(token); err != nil {
		t.Fatal(err)
	}
}
