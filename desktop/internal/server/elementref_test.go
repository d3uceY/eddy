package server

import (
	"encoding/json"
	"testing"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
)

func TestElementRefFromParsed(t *testing.T) {
	p := &brainrpc.Parsed{Verb: "el_type", Args: map[string]json.RawMessage{"table": json.RawMessage("\"t2\""), "el": json.RawMessage("14")}}
	got := elementRefFromParsed(p)
	if got == nil || got.Table != "t2" || got.N != 14 {
		t.Fatalf("ref: %+v", got)
	}
	if elementRefFromParsed(&brainrpc.Parsed{Verb: "click"}) != nil {
		t.Fatal("coordinate click got an element ref")
	}
}
