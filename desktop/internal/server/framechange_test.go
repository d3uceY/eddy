package server

import (
	"image/color"
	"testing"
	"time"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
	"github.com/gorilla/websocket"
)

func TestFrameChangeCountTracksChangedFrames(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	ss, err := s.singleSession()
	if err != nil {
		t.Fatal(err)
	}
	send := func(seq uint32, jpg []byte) {
		msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: float64(seq), Seq: seq}, jpg)
		if err := c.WriteMessage(websocket.BinaryMessage, msg); err != nil {
			t.Fatal(err)
		}
	}
	black := solidJPEG(t, color.RGBA{0, 0, 0, 255})
	white := solidJPEG(t, color.RGBA{255, 255, 255, 255})
	send(1, black)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && ss.changeCount() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	// The first frame has no previous frame to compare against; it is not a change.
	if got := ss.changeCount(); got != 0 {
		t.Fatalf("first frame counted as change: %d", got)
	}
	send(2, white)
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) && ss.changeCount() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if got := ss.changeCount(); got != 1 {
		t.Fatalf("diff change count = %d", got)
	}
	send(3, white)
	time.Sleep(25 * time.Millisecond)
	if got := ss.changeCount(); got != 1 {
		t.Fatalf("identical frame changed count = %d", got)
	}
}
