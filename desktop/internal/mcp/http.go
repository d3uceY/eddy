package mcp

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	mcpserver "github.com/mark3labs/mcp-go/server"
)

// ValidateToken matches the Python HTTP MCP guard: at least 32 printable
// ASCII characters, no spaces.
func ValidateToken(token string) error {
	if len(token) < 32 {
		return errors.New("Set EDDY_MCP_TOKEN to a random token (32+ printable ASCII characters, no spaces)")
	}
	for _, r := range token {
		if r < 33 || r > 126 {
			return errors.New("Set EDDY_MCP_TOKEN to a random token (32+ printable ASCII characters, no spaces)")
		}
	}
	return nil
}

// NewHTTPHandler returns the streamable-HTTP MCP handler behind a constant
// time Bearer check. It is stateless like the Python HTTP mode.
func NewHTTPHandler(ctrl Controller, token string) (http.Handler, error) {
	if err := ValidateToken(token); err != nil {
		return nil, err
	}
	stream := mcpserver.NewStreamableHTTPServer(New(ctrl), mcpserver.WithStateLess(true))
	expected := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.Header.Values("Authorization")
		if len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), expected) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/mcp" && r.URL.Path != "/mcp/" {
			http.NotFound(w, r)
			return
		}
		stream.ServeHTTP(w, r)
	}), nil
}

// ServeHTTP binds only 127.0.0.1 and serves /mcp until ctx is cancelled.
func ServeHTTP(ctx context.Context, ctrl Controller, addr, token string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host != "127.0.0.1" {
		return errors.New("MCP HTTP requires 127.0.0.1")
	}
	h, err := NewHTTPHandler(ctrl, token)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(c)
		case <-done:
		}
	}()
	err = srv.Serve(ln)
	close(done)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return fmt.Errorf("MCP HTTP: %w", err)
}
