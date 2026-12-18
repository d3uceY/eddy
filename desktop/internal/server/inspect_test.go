package server

import (
	"context"
	"encoding/json"
	"image/jpeg"
	"strings"
	"testing"

	"bytes"
	"github.com/gorilla/websocket"
	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func TestCropInspectClampsAndUpscales(t *testing.T) {
	jpg := tinyJPEG(200, 100)
	p := &brainrpc.Parsed{Verb: "inspect", Args: map[string]json.RawMessage{"x": json.RawMessage("20"), "y": json.RawMessage("10"), "w": json.RawMessage("16"), "h": json.RawMessage("8")}}
	z, label, fail := cropInspect(jpg, p)
	if fail != "" || len(z) != 1 {
		t.Fatalf("crop: %v %q", len(z), fail)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(z[0]))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 64 || cfg.Height != 32 {
		t.Fatalf("zoom size: %dx%d", cfg.Width, cfg.Height)
	}
	if label != "inspect (20, 10, 36, 18)" {
		t.Fatalf("label: %q", label)
	}
	p.Args["x"] = json.RawMessage("500")
	_, _, fail = cropInspect(jpg, p)
	if !strings.Contains(fail, "region outside") {
		t.Fatalf("outside crop: %q", fail)
	}
}

func TestInspectCropsLocallyAndFeedsNextTurn(t *testing.T) {
	calls := 0
	var gotLabels []string
	var gotZoom int
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		calls++
		if calls == 1 {
			return "inspect 20 10 100 40\n", "pixels", nil
		}
		gotLabels = append([]string(nil), q.ZoomLabels...)
		gotZoom = len(q.ZoomImages)
		return "done \"looked\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	jpg := tinyJPEG(200, 100)
	msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, jpg)
	_ = c.WriteMessage(websocket.BinaryMessage, msg)
	writeEnv(t, c, protocol.FrameMeta, protocol.FrameMetaData{Seq: 1, Width: 200, Height: 100})
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "look closely"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				if gotZoom != 1 || len(gotLabels) != 1 || gotLabels[0] != "inspect (20, 10, 120, 50)" {
					t.Fatalf("zoom next turn: %d %v", gotZoom, gotLabels)
				}
				return
			}
			if d.State == "stopped" {
				t.Fatalf("stopped: %s", e.Data)
			}
		}
		if e.Type == protocol.Error {
			t.Fatalf("error: %s", e.Data)
		}
		if e.Type == protocol.Commands {
			t.Fatalf("inspect reached the client: %s", e.Data)
		}
	}
}
