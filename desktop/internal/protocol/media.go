package protocol

import (
	"encoding/binary"
	"errors"
	"math"
)

// Binary media frame: >BdI (1-byte kind, float64 timestamp, uint32 seq).
const (
	MediaHeaderSize = 13
	MediaJPEG       = byte(1)
	MediaAudio      = byte(2)
	MediaVoice      = byte(3)
	MaxMessage      = 8 << 20
	MaxTalkSeconds  = 120
	AudioRate       = 24000
	MaxTalkBytes    = AudioRate * 2 * MaxTalkSeconds
)

type MediaHeader struct {
	Kind byte
	TS   float64
	Seq  uint32
}

func ParseMedia(msg []byte) (MediaHeader, []byte, error) {
	if len(msg) < MediaHeaderSize {
		return MediaHeader{}, nil, errors.New("media message shorter than 13-byte header")
	}
	ts := math.Float64frombits(binary.BigEndian.Uint64(msg[1:9]))
	if math.IsNaN(ts) || math.IsInf(ts, 0) || ts < 0 {
		return MediaHeader{}, nil, errors.New("invalid timestamp")
	}
	return MediaHeader{Kind: msg[0], TS: ts, Seq: binary.BigEndian.Uint32(msg[9:13])}, msg[13:], nil
}

func PackMedia(h MediaHeader, payload []byte) ([]byte, error) {
	if math.IsNaN(h.TS) || math.IsInf(h.TS, 0) || h.TS < 0 {
		return nil, errors.New("invalid timestamp")
	}
	if len(payload)+MediaHeaderSize > MaxMessage {
		return nil, errors.New("media message too large")
	}
	b := make([]byte, MediaHeaderSize+len(payload))
	b[0] = h.Kind
	binary.BigEndian.PutUint64(b[1:9], math.Float64bits(h.TS))
	binary.BigEndian.PutUint32(b[9:13], h.Seq)
	copy(b[13:], payload)
	return b, nil
}
