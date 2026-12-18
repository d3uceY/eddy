// Package demoagent is the Windows desktop's in-process client for the offline
// Demo planner. It speaks the same v1 WebSocket as the Rust Windows client,
// sends a generated (not captured) frame, acks every command, and never posts
// input. Real capture/input still belongs to the Rust client.
package demoagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"time"

	"github.com/gorilla/websocket"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

type Agent struct {
	URL        string
	OwnerToken string
	Logf       func(format string, args ...any)
}

func (a *Agent) logf(format string, args ...any) {
	if a.Logf != nil {
		a.Logf(format, args...)
	}
}

// Run keeps a session up until ctx ends. A lost connection is retried; a
// successful session waits for messages. This is a client, never the brain.
func (a *Agent) Run(ctx context.Context) error {
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		err := a.runOnce(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			a.logf("demo agent: %v", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		if backoff < time.Second {
			backoff *= 2
		}
	}
	return nil
}

func demoFrame() ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, 960, 540))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 246, G: 247, B: 250, A: 255}}, image.Point{}, draw.Src)
	// A small fixed "window" makes the offline frame visibly not a blank capture.
	draw.Draw(img, image.Rect(260, 150, 700, 390), &image.Uniform{C: color.RGBA{R: 255, G: 255, B: 255, A: 255}}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (a *Agent) runOnce(ctx context.Context) error {
	start := time.Now()
	now := func() float64 { return time.Since(start).Seconds() }
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	conn, _, err := dialer.DialContext(ctx, a.URL, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	conn.SetReadLimit(8 << 20)

	sc := protocol.SessionCreateData{
		Client: "eddy-desktop-demo", Modes: []string{"dry-run", "guide"}, Mode: "dry-run",
		Platform: "windows", Capabilities: []string{"routines"},
		Capture: "screen", InputBackend: "dry-run",
	}
	expectedProof := ""
	if a.OwnerToken != "" {
		nonce, err := protocol.NewNonce()
		if err != nil {
			return err
		}
		sc.OwnerNonce = nonce
		sc.OwnerProof = protocol.OwnerProof(a.OwnerToken, protocol.OwnerAppRole, nonce)
		expectedProof = protocol.OwnerProof(a.OwnerToken, protocol.OwnerBrainRole, nonce)
	}
	if err := write(ctx, conn, protocol.SessionCreate, "", now(), sc); err != nil {
		return err
	}
	frame, err := demoFrame()
	if err != nil {
		return err
	}
	seq := uint32(0)
	sendFrame := func() error {
		seq++
		msg, err := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: now(), Seq: seq}, frame)
		if err != nil {
			return err
		}
		return conn.WriteMessage(websocket.BinaryMessage, msg)
	}
	gotCreated := false
	for {
		_ = conn.SetReadDeadline(time.Time{})
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		env, err := protocol.DecodeEnvelope(raw)
		if err != nil {
			return fmt.Errorf("bad event: %w", err)
		}
		switch env.Type {
		case protocol.SessionCreated:
			created, derr := protocol.DecodeData[protocol.SessionCreatedData](env.Data)
			if derr != nil {
				return derr
			}
			if expectedProof != "" && created.OwnerProof != expectedProof {
				return fmt.Errorf("brain did not prove the owner token")
			}
			gotCreated = true
			if err := sendFrame(); err != nil {
				return err
			}
			_ = write(ctx, conn, protocol.FrameMeta, env.Session, now(), protocol.FrameMetaData{Seq: seq, Width: 960, Height: 540, Display: 1, Scale: 1, Captured: now()})
		case protocol.Commands:
			d, err := protocol.DecodeData[protocol.CommandsData](env.Data)
			if err != nil {
				return err
			}
			results := make([]protocol.CommandResult, 0, len(d.Cmds))
			for _, c := range d.Cmds {
				results = append(results, protocol.CommandResult{CmdID: c.CmdID, OK: true, At: now(), Observed: map[string]any{"via": "dry-run", "planned": []string{}}})
			}
			if err := write(ctx, conn, protocol.CommandResults, env.Session, now(), protocol.CommandResultsData{Results: results}); err != nil {
				return err
			}
			// A fresh pseudo-frame after each acknowledged command lets the
			// demo behave like a responsive client for replans and Observe.
			if err := sendFrame(); err != nil {
				return err
			}
			_ = write(ctx, conn, protocol.FrameMeta, env.Session, now(), protocol.FrameMetaData{Seq: seq, Width: 960, Height: 540, Display: 1, Scale: 1, Captured: now()})
		case protocol.ConfirmRequest:
			d, err := protocol.DecodeData[protocol.ConfirmRequestData](env.Data)
			if err != nil {
				return err
			}
			if err := write(ctx, conn, protocol.ConfirmReply, env.Session, now(), protocol.ConfirmReplyData{ConfirmID: d.ConfirmID, Approved: false}); err != nil {
				return err
			}
		case protocol.LabelUpdated, protocol.TaskUpdated, protocol.Say, protocol.Error, protocol.SafetyStarted, protocol.SafetyFinished, protocol.ClockReport, protocol.AXQuery:
			// Display-only for this demo client. Never auto-approves.
		}
		if !gotCreated && ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

func write(ctx context.Context, conn *websocket.Conn, typ, session string, ts float64, data any) error {
	e, err := protocol.New(typ, protocol.NewID("cli"), session, ts, data)
	if err != nil {
		return err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return conn.WriteMessage(websocket.TextMessage, b)
}
