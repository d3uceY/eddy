package server

import (
	"image/color"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func TestChangedRectAndWindowCountReachPlanFrame(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	c := dial(t, s)
	handshake(t, c, baseSession())
	ss, err := s.singleSession()
	if err != nil {
		t.Fatal(err)
	}
	jpg := solidJPEG(t, color.RGBA{200, 100, 50, 255})
	msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, jpg)
	if err := c.WriteMessage(websocket.BinaryMessage, msg); err != nil {
		t.Fatal(err)
	}
	writeEnv(t, c, protocol.FrameMeta, protocol.FrameMetaData{
		Seq: 1, Width: 200, Height: 100, ChangedRect: []int{5, 6, 30, 40}, Windows: 3,
	})
	deadline := time.Now().Add(3 * time.Second)
	for {
		f := ss.currentPlanFrame()
		if f.Seq == 1 && f.ChangedRect != nil {
			if f.Windows != 3 || len(f.ChangedRect) != 4 || f.ChangedRect[0] != 5 || f.ChangedRect[2] != 30 {
				t.Fatalf("changed_rect/windows not on the frame: %+v", f)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("changed_rect never arrived: %+v", ss.currentPlanFrame())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSmallChangeMirrorsReplanMinArea(t *testing.T) {
	base := PlanFrame{Width: 1000, Height: 500, Windows: 2, ChangedRect: []int{0, 0, 1000, 500}}
	cases := []struct {
		name string
		f    PlanFrame
		want bool
	}{
		{"full frame", PlanFrame{Width: 1000, Height: 500, Windows: 2, ChangedRect: []int{0, 0, 1000, 500}}, false},
		{"no rect from the client", PlanFrame{Width: 1000, Height: 500, Windows: 2}, false},
		{"heartbeat, empty rect", PlanFrame{Width: 1000, Height: 500, Windows: 2, ChangedRect: []int{}}, true},
		{"small caret", PlanFrame{Width: 1000, Height: 500, Windows: 2, ChangedRect: []int{10, 10, 100, 10}}, true},
		{"2 percent exactly is not below the area", PlanFrame{Width: 1000, Height: 500, Windows: 2, ChangedRect: []int{0, 0, 100, 100}}, false},
		{"a new window is never small", PlanFrame{Width: 1000, Height: 500, Windows: 3, ChangedRect: []int{10, 10, 10, 10}}, false},
		{"a resized frame is never small", PlanFrame{Width: 600, Height: 300, Windows: 2, ChangedRect: []int{10, 10, 10, 10}}, false},
	}
	for _, tc := range cases {
		if got := smallChange(&tc.f, &base); got != tc.want {
			t.Errorf("%s: smallChange = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAlreadyChangingRemembersAnAreaForTheTask(t *testing.T) {
	s := &Session{}
	first := PlanFrame{ChangedRect: []int{100, 100, 200, 100}}
	if s.alreadyChanging(&first) {
		t.Fatal("the first change in an area is not already changing")
	}
	inside := PlanFrame{ChangedRect: []int{110, 110, 50, 50}}
	if !s.alreadyChanging(&inside) {
		t.Fatal("a change inside the recorded area is already changing")
	}
	elsewhere := PlanFrame{ChangedRect: []int{500, 400, 20, 20}}
	if s.alreadyChanging(&elsewhere) {
		t.Fatal("a change in a new area is not already changing")
	}
	if s.alreadyChanging(&PlanFrame{ChangedRect: nil}) {
		t.Fatal("a frame without a changed rect is never already changing")
	}
}
