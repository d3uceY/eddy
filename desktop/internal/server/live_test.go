package server

import (
	"testing"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func TestLiveStartReportsLiveStateOff(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	prov := "gemini-live:test"
	writeEnv(t, c, protocol.LiveStart, protocol.LiveStartData{Provider: &prov})
	e := readEnv(t, c)
	// The server may emit label/status envelopes first; find live.state.
	for i := 0; e.Type != protocol.LiveState && i < 10; i++ {
		e = readEnv(t, c)
	}
	if e.Type != protocol.LiveState {
		t.Fatalf("got %s, want live.state", e.Type)
	}
	d, _ := protocol.DecodeData[protocol.LiveStateData](e.Data)
	if d.On || d.Error == "" || d.Provider == nil || *d.Provider != prov {
		t.Fatalf("live.state: %+v", d)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}
