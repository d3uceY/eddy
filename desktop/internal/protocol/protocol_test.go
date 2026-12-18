package protocol

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestMediaHeaderRoundTrip(t *testing.T) {
	msg, err := PackMedia(MediaHeader{Kind: MediaJPEG, TS: 12.5, Seq: 7}, []byte{0xff, 0xd8})
	if err != nil {
		t.Fatal(err)
	}
	if len(msg) != 15 {
		t.Fatalf("length = %d", len(msg))
	}
	if msg[0] != 1 || msg[13] != 0xff {
		t.Fatalf("unexpected bytes: %v", msg)
	}
	h, p, err := ParseMedia(msg)
	if err != nil {
		t.Fatal(err)
	}
	if h.Kind != MediaJPEG || h.TS != 12.5 || h.Seq != 7 || len(p) != 2 {
		t.Fatalf("bad header: %+v / %v", h, p)
	}
	if _, _, err := ParseMedia(msg[:12]); err == nil {
		t.Fatal("short header accepted")
	}
	bad := append([]byte(nil), msg...)
	bits := math.Float64bits(math.NaN())
	for i := 0; i < 8; i++ {
		bad[1+i] = byte(bits >> (56 - 8*i))
	}
	if _, _, err := ParseMedia(bad); err == nil {
		t.Fatal("NaN timestamp accepted")
	}
}

func TestEnvelopeStrictness(t *testing.T) {
	e, err := New(Say, "evt_1", "sess", 1.5, SayData{Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeEnvelope(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != Say || got.Session != "sess" || got.ID != "evt_1" {
		t.Fatalf("decoded: %+v", got)
	}
	// Unknown fields are rejected when the payload is decoded for an event.
	bad := json.RawMessage("{\"text\":\"hi\",\"bogus\":1}")
	if _, err := DecodeData[SayData](bad); err == nil {
		t.Fatal("unknown payload field accepted")
	}
	if _, err := DecodeEnvelope([]byte("{\"type\":\"say\",\"data\":{},\"extra\":1}")); err == nil {
		t.Fatal("unknown envelope field accepted")
	}
	if _, err := New("", "id", "", 0, struct{}{}); err == nil {
		t.Fatal("empty type accepted")
	}
}

func TestManifestFixturesDecodeIntoGoShapes(t *testing.T) {
	// These are the schema examples, not invented Go-only shapes.
	var schema struct {
		Defs map[string]struct{ Examples []json.RawMessage } `json:"$defs"`
	}
	raw, err := readSchema()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	decode := map[string]func(json.RawMessage) error{
		"SessionCreate":   func(b json.RawMessage) error { _, e := DecodeData[SessionCreateData](b); return e },
		"SessionCreated":  func(b json.RawMessage) error { _, e := DecodeData[SessionCreatedData](b); return e },
		"InputTextAppend": func(b json.RawMessage) error { _, e := DecodeData[InputTextAppendData](b); return e },
		"Commands":        func(b json.RawMessage) error { _, e := DecodeData[CommandsData](b); return e },
		"CommandResults":  func(b json.RawMessage) error { _, e := DecodeData[CommandResultsData](b); return e },
		"LabelUpdated":    func(b json.RawMessage) error { _, e := DecodeData[LabelUpdatedData](b); return e },
		"Say":             func(b json.RawMessage) error { _, e := DecodeData[SayData](b); return e },
		"Error":           func(b json.RawMessage) error { _, e := DecodeData[ErrorData](b); return e },
		"ConfirmRequest":  func(b json.RawMessage) error { _, e := DecodeData[ConfirmRequestData](b); return e },
		"ConfirmReply":    func(b json.RawMessage) error { _, e := DecodeData[ConfirmReplyData](b); return e },
		"FrameMeta":       func(b json.RawMessage) error { _, e := DecodeData[FrameMetaData](b); return e },
		"ClientState":     func(b json.RawMessage) error { _, e := DecodeData[ClientStateData](b); return e },
		"TaskUpdated":     func(b json.RawMessage) error { _, e := DecodeData[Task](b); return e },
		"AXQuery":         func(b json.RawMessage) error { _, e := DecodeData[AXQueryData](b); return e },
		"AXElements":      func(b json.RawMessage) error { _, e := DecodeData[AXElementsData](b); return e },
		"SafetyEvent":     func(b json.RawMessage) error { _, e := DecodeData[SafetyEventData](b); return e },
	}
	seen := 0
	for name, fn := range decode {
		d, ok := schema.Defs[name]
		if !ok {
			t.Fatalf("missing schema definition %s", name)
		}
		for i, ex := range d.Examples {
			if err := fn(ex); err != nil {
				t.Errorf("%s example %d: %v\n%s", name, i, err, ex)
			}
			seen++
		}
	}
	if seen == 0 {
		t.Fatal("no schema examples read")
	}
}

func TestOwnerProofRolesAreSeparated(t *testing.T) {
	token := strings.Repeat("ab", 32)
	nonce := strings.Repeat("cd", 24)
	reply, ok := VerifyOwner(token, nonce, OwnerProof(token, OwnerAppRole, nonce))
	if !ok || reply == "" {
		t.Fatal("valid owner proof rejected")
	}
	if reply == OwnerProof(token, OwnerAppRole, nonce) {
		t.Fatal("roles must differ")
	}
	if _, ok := VerifyOwner(token, nonce, OwnerProof(token, OwnerBrainRole, nonce)); ok {
		t.Fatal("brain-role proof accepted as app proof")
	}
	if _, ok := VerifyOwner(token, nonce, "00"); ok {
		t.Fatal("short proof accepted")
	}
	if ValidNonce("short") || !ValidNonce(nonce) {
		t.Fatal("nonce validation wrong")
	}
	tok, err := NewOwnerToken()
	if err != nil || len(tok) != 64 {
		t.Fatalf("token: %q %v", tok, err)
	}
}
