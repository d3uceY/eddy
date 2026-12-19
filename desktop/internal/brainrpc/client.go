// Package brainrpc runs the Rust brain sidecar over newline-delimited JSON.
// It is a process boundary, not cgo: the two binaries share only stdin/stdout.
package brainrpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

type Client struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stderr bytes.Buffer
	next   int64
	closed bool
}

type Options struct {
	Path   string
	Args   []string
	Env    []string // defaults to os.Environ()
	Stderr io.Writer
}

// Start launches eddy-brain-rs. The path is an explicit argument so a
// bundled copy can be extracted from the app binary and passed in.
func Start(opts Options) (*Client, error) {
	if opts.Path == "" {
		return nil, errors.New("brainrpc: empty sidecar path")
	}
	c := &Client{cmd: exec.Command(opts.Path, opts.Args...), next: 0}
	c.cmd.Env = opts.Env
	if c.cmd.Env == nil {
		c.cmd.Env = os.Environ()
	}
	c.cmd.Stderr = &c.stderr
	if opts.Stderr != nil {
		c.cmd.Stderr = io.MultiWriter(&c.stderr, opts.Stderr)
	}
	c.cmd.Stdin = nil
	pipeIn, err := c.cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("brainrpc stdin: %w", err)
	}
	pipeOut, err := c.cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("brainrpc stdout: %w", err)
	}
	c.stdin = pipeIn
	c.stdout = bufio.NewReaderSize(pipeOut, 1<<20)
	if err := c.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start Rust brain: %w", err)
	}
	return c, nil
}

// PID is the running Rust sidecar process id (0 before Start succeeds).
func (c *Client) PID() int {
	if c.cmd != nil && c.cmd.Process != nil {
		return c.cmd.Process.Pid
	}
	return 0
}

func (c *Client) Path() string {
	if c.cmd == nil || c.cmd.Process == nil {
		return ""
	}
	return c.cmd.Path
}
func (c *Client) Stderr() string { c.mu.Lock(); defer c.mu.Unlock(); return c.stderr.String() }

// Close closes stdin (the sidecar's clean shutdown signal), waits briefly and
// kills a process that does not exit.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	_ = c.stdin.Close()
	if c.cmd.Process == nil {
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- c.cmd.Wait() }()
	select {
	case err := <-done:
		_ = err // a close after a broken pipe is not interesting
	case <-timeAfter():
		_ = c.cmd.Process.Kill()
		<-done
	}
	return nil
}

// call serializes request/response pairs. The Rust sidecar is single-threaded
// and answers in request order, so one mutex is the entire correlation table.
func (c *Client) call(ctx context.Context, op string, fields map[string]any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("brainrpc: client is closed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.next++
	req := make(map[string]any, len(fields)+2)
	for k, v := range fields {
		req[k] = v
	}
	req["id"] = c.next
	req["op"] = op
	line, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	line = append(line, '\n')
	if _, err := c.stdin.Write(line); err != nil {
		return nil, fmt.Errorf("brainrpc write: %w (%s)", err, c.stderr.String())
	}
	type result struct {
		line []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		b, err := c.stdout.ReadBytes('\n')
		ch <- result{b, err}
	}()
	select {
	case <-ctx.Done():
		// A response left in the pipe would desynchronise the next request.
		// Close the sidecar so the only recovery is a fresh process.
		c.closed = true
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		return nil, ctx.Err()
	case r := <-ch:
		if r.err != nil {
			if errors.Is(r.err, io.EOF) {
				return nil, fmt.Errorf("brainrpc: sidecar exited: %s", c.stderr.String())
			}
			return nil, fmt.Errorf("brainrpc read: %w", r.err)
		}
		var resp struct {
			ID    json.RawMessage `json:"id"`
			OK    bool            `json:"ok"`
			Value json.RawMessage `json:"value"`
			Error string          `json:"error"`
		}
		if err := json.Unmarshal(r.line, &resp); err != nil {
			return nil, fmt.Errorf("brainrpc invalid response: %w", err)
		}
		if !resp.OK {
			return nil, fmt.Errorf("brainrpc %s: %s", op, resp.Error)
		}
		return resp.Value, nil
	}
}

// timeAfter exists only to keep the Close wait short without importing time in
// every caller; its variable form is replaceable in tests.
var timeAfter = func() <-chan time.Time { return time.After(2 * time.Second) }

func (c *Client) Ping(ctx context.Context) error {
	v, err := c.call(ctx, "ping", nil)
	if err != nil {
		return err
	}
	if string(v) != "\"pong\"" {
		return fmt.Errorf("brainrpc: unexpected ping reply %s", v)
	}
	return nil
}

type Parsed struct {
	Verb     string                     `json:"verb,omitempty"`
	Args     map[string]json.RawMessage `json:"args,omitempty"`
	Raw      string                     `json:"raw"`
	Index    int                        `json:"index"`
	Source   *string                    `json:"source,omitempty"`
	Rejected bool                       `json:"rejected,omitempty"`
	Reason   string                     `json:"reason,omitempty"`
}

type ParseOptions struct {
	Width, Height *int
	Index         int
	Elements      *Elements
	WindowsKeys   *bool
}
type Elements struct {
	Table any                       `json:"table"`
	Items map[string]map[string]any `json:"items"`
}

func parseFields(line string, o ParseOptions) map[string]any {
	m := map[string]any{"line": line, "index": o.Index}
	if o.Width != nil {
		m["width"] = *o.Width
	}
	if o.Height != nil {
		m["height"] = *o.Height
	}
	if o.Elements != nil {
		m["elements"] = o.Elements
	}
	if o.WindowsKeys != nil {
		m["windows_keys"] = *o.WindowsKeys
	}
	return m
}

// ParseLine returns nil for blank lines and prose; rejected commands return a
// non-nil Parsed with Rejected=true.
func (c *Client) ParseLine(ctx context.Context, line string, o ParseOptions) (*Parsed, error) {
	raw, err := c.call(ctx, "parse_line", parseFields(line, o))
	if err != nil {
		return nil, err
	}
	if string(raw) == "null" {
		return nil, nil
	}
	var p Parsed
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

type StreamOptions struct {
	Width, Height *int
	Space         string
	Elements      *Elements
	WindowsKeys   *bool
}
type StreamChunk struct {
	Items      []Parsed `json:"items"`
	Count      int      `json:"count"`
	ProseCount int      `json:"prose_count"`
	Buffer     string   `json:"buffer"`
}

func (c *Client) NewStream(ctx context.Context, o StreamOptions) (string, error) {
	m := map[string]any{"space": o.Space}
	if o.Space == "" {
		m["space"] = "pixels"
	}
	if o.Width != nil {
		m["width"] = *o.Width
	}
	if o.Height != nil {
		m["height"] = *o.Height
	}
	if o.Elements != nil {
		m["elements"] = o.Elements
	}
	if o.WindowsKeys != nil {
		m["windows_keys"] = *o.WindowsKeys
	}
	raw, err := c.call(ctx, "stream_new", m)
	if err != nil {
		return "", err
	}
	var v struct {
		Handle string `json:"handle"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	return v.Handle, nil
}

func (c *Client) Feed(ctx context.Context, handle, chunk string) (StreamChunk, error) {
	raw, err := c.call(ctx, "stream_feed", map[string]any{"handle": handle, "chunk": chunk})
	if err != nil {
		return StreamChunk{}, err
	}
	var v StreamChunk
	err = json.Unmarshal(raw, &v)
	return v, err
}
func (c *Client) DropStream(ctx context.Context, handle string) error {
	_, err := c.call(ctx, "stream_drop", map[string]any{"handle": handle})
	return err
}

type Verdict struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}
type GateResult struct {
	Verdict              *Verdict `json:"verdict"`
	NeedsRiskCheck       bool     `json:"needs_risk_check"`
	Closes               *string  `json:"closes"`
	WithoutConfirmations *Verdict `json:"without_confirmations"`
	Held                 []string `json:"held"`
}

type GateOptions struct {
	Platform, Mode string
	Confirmations  bool
	Held           []string
}

func (c *Client) NewGate(ctx context.Context, o GateOptions) (string, error) {
	if o.Platform == "" {
		o.Platform = "windows"
	}
	m := map[string]any{"platform": o.Platform, "confirmations": o.Confirmations}
	if o.Mode != "" {
		m["mode"] = o.Mode
	}
	if len(o.Held) > 0 {
		m["held"] = o.Held
	}
	raw, err := c.call(ctx, "gate_new", m)
	if err != nil {
		return "", err
	}
	var v struct {
		Handle string `json:"handle"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	return v.Handle, nil
}

// GateCheck sends the parsed command JSON (Parsed.Marshal to an object).
func (c *Client) GateCheck(ctx context.Context, handle string, command any, held []string) (GateResult, error) {
	m := map[string]any{"handle": handle, "command": command}
	if len(held) > 0 {
		m["held"] = held
	}
	raw, err := c.call(ctx, "gate_check", m)
	if err != nil {
		return GateResult{}, err
	}
	var v GateResult
	err = json.Unmarshal(raw, &v)
	return v, err
}
func (c *Client) GateCommit(ctx context.Context, handle string, command any) ([]string, error) {
	raw, err := c.call(ctx, "gate_commit", map[string]any{"handle": handle, "command": command})
	if err != nil {
		return nil, err
	}
	var v struct {
		Held []string `json:"held"`
	}
	err = json.Unmarshal(raw, &v)
	return v.Held, err
}

// ClearGateHeld drops the gate's own held set without changing the client.
// The gate already treats `release all` this way; the server uses it when the
// client has released input, so the gate cannot keep a stale modifier.
func (c *Client) ClearGateHeld(ctx context.Context, handle string) error {
	_, err := c.GateCommit(ctx, handle, map[string]any{
		"verb": "release",
		"args": map[string]any{"key": "all"},
	})
	return err
}
func (c *Client) DropGate(ctx context.Context, handle string) error {
	_, err := c.call(ctx, "gate_drop", map[string]any{"handle": handle})
	return err
}
