// Package protocol is the Go implementation of Eddy's v1 wire contract.
// Field names and optionality match protocol/eddy-protocol.v1.json.
package protocol

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// Event names (Envelope.type).
const (
	SessionCreate   = "session.create"
	InputTextAppend = "input.text.append"
	InputAudioEnd   = "input.audio.end"
	CommandResults  = "computer.command.results"
	InputNack       = "computer.input.nack"
	TaskActivate    = "task.activate"
	TaskDismiss     = "task.dismiss"
	TaskFinish      = "task.finish"
	ConfirmReply    = "confirm.reply"
	ClientState     = "client.state"
	FrameMeta       = "media.frame.meta"
	LiveStart       = "live.start"
	LiveStop        = "live.stop"
	AXResult        = "ax.result"
	AXElements      = "ax.elements"
	MemorySet       = "memory.set"
	AnswerInsert    = "answer.insert"
	DrawEvent       = "draw.event"
	RoutinesSet     = "routines.set"
	SessionCreated  = "session.created"
	LabelUpdated    = "computer.label.updated"
	Commands        = "computer.commands"
	SafetyStarted   = "computer.safety.started"
	SafetyFinished  = "computer.safety.finished"
	ConfirmRequest  = "confirm.request"
	InkDraw         = "ink.draw"
	Say             = "say"
	TaskUpdated     = "task.updated"
	ClockReport     = "clock.report"
	Error           = "error"
	LiveState       = "live.state"
	LiveTranscript  = "live.transcript"
	LiveActivity    = "live.activity"
	AXQuery         = "ax.query"
)

type Envelope struct {
	Type    string          `json:"type"`
	ID      string          `json:"id,omitempty"`
	Session string          `json:"session,omitempty"`
	TS      float64         `json:"ts,omitempty"`
	Data    json.RawMessage `json:"data"`
}

// New builds an envelope from a typed payload. session may be empty for
// client-to-brain events (the schema allows it to be absent there).
func New(typ, id, session string, ts float64, data any) (Envelope, error) {
	if typ == "" {
		return Envelope{}, errors.New("protocol: event type is required")
	}
	b, err := json.Marshal(data)
	if err != nil {
		return Envelope{}, err
	}
	return Envelope{Type: typ, ID: id, Session: session, TS: ts, Data: b}, nil
}

// Must is for tests and fixed constants: it panics if data cannot be encoded.
func Must(typ, id, session string, ts float64, data any) Envelope {
	e, err := New(typ, id, session, ts, data)
	if err != nil {
		panic(err)
	}
	return e
}

func (e Envelope) MarshalJSON() ([]byte, error) {
	type plain Envelope
	if len(e.Data) == 0 {
		return nil, errors.New("protocol: envelope data is required")
	}
	if e.Type == "" {
		return nil, errors.New("protocol: envelope type is required")
	}
	if !json.Valid(e.Data) {
		return nil, errors.New("protocol: envelope data is not valid JSON")
	}
	// Reject a non-object data payload the same way the schema does.
	t := bytes.TrimSpace(e.Data)
	if len(t) == 0 || t[0] != '{' {
		return nil, errors.New("protocol: envelope data must be an object")
	}
	return json.Marshal(plain(e))
}

func DecodeEnvelope(raw []byte) (Envelope, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var e Envelope
	if err := dec.Decode(&e); err != nil {
		return Envelope{}, err
	}
	if err := onlyEOF(dec); err != nil {
		return Envelope{}, err
	}
	if e.Type == "" {
		return Envelope{}, errors.New("missing event type")
	}
	if len(e.Data) == 0 {
		return Envelope{}, errors.New("missing data")
	}
	t := bytes.TrimSpace(e.Data)
	if len(t) == 0 || t[0] != '{' {
		return Envelope{}, errors.New("data must be an object")
	}
	return e, nil
}

// DecodeData strictly decodes an event payload: unknown fields are an error,
// as the JSON Schema's additionalProperties:false requires.
func DecodeData[T any](raw json.RawMessage) (T, error) {
	var v T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, err
	}
	if err := onlyEOF(dec); err != nil {
		return v, err
	}
	return v, nil
}

func onlyEOF(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}

// DecodeStrict decodes a single JSON value too, rejecting unknown fields.
func DecodeStrict[T any](raw []byte) (T, error) { return DecodeData[T](json.RawMessage(raw)) }

// NewID returns a URL-safe random event id with the reference prefix.
func NewID(prefix string) string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand: " + err.Error())
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

// ---- payload types used by the Go server ----

type Display struct {
	ID       uint32    `json:"id"`
	WidthPT  float64   `json:"width_pt"`
	HeightPT float64   `json:"height_pt"`
	Scale    float64   `json:"scale"`
	Origin   []float64 `json:"origin"`
}

type SessionCreateData struct {
	Client        string    `json:"client,omitempty"`
	Displays      []Display `json:"displays,omitempty"`
	Modes         []string  `json:"modes"`
	Mode          string    `json:"mode"`
	InputBackend  string    `json:"input_backend,omitempty"`
	TargetApp     *string   `json:"target_app,omitempty"`
	Capabilities  []string  `json:"capabilities,omitempty"`
	DriveConsent  bool      `json:"drive_consent,omitempty"`
	Capture       string    `json:"capture,omitempty"`
	Confirmations *bool     `json:"confirmations,omitempty"`
	Platform      string    `json:"platform,omitempty"`
	AppNotes      *bool     `json:"app_notes,omitempty"`
	OwnerNonce    string    `json:"owner_nonce,omitempty"`
	OwnerProof    string    `json:"owner_proof,omitempty"`
}

type SessionCreatedData struct {
	Session    string  `json:"session"`
	Brain      string  `json:"brain"`
	Provider   *string `json:"provider,omitempty"`
	Decider    *string `json:"decider,omitempty"`
	STT        *string `json:"stt,omitempty"`
	Routines   bool    `json:"routines,omitempty"`
	VoiceLocal bool    `json:"voice_local,omitempty"`
	OwnerProof string  `json:"owner_proof,omitempty"`
}

type InputTextAppendData struct {
	Text        string `json:"text"`
	RoutineOnly bool   `json:"routine_only,omitempty"`
	Replay      bool   `json:"replay,omitempty"`
	Spoken      bool   `json:"spoken,omitempty"`
}

type LabelUpdatedData struct {
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

type Task struct {
	TaskID any    `json:"task_id"`
	State  string `json:"state"`
	Title  string `json:"title"`
	Notes  any    `json:"notes,omitempty"`
	Origin string `json:"origin,omitempty"`
}

type Target struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Display *uint32 `json:"display,omitempty"`
}
type ElementRef struct {
	Table string `json:"table"`
	N     int    `json:"n"`
}

type WireCommand struct {
	CmdID    string      `json:"cmd_id"`
	Line     string      `json:"line"`
	Seq      int         `json:"seq,omitempty"`
	FrameSeq int         `json:"frame_seq,omitempty"`
	Mode     string      `json:"mode,omitempty"`
	Target   *Target     `json:"target,omitempty"`
	Element  *ElementRef `json:"element,omitempty"`
	AXOnly   bool        `json:"ax_only,omitempty"`
	Image    any         `json:"image,omitempty"`
}

type CommandsData struct {
	Cmds     []WireCommand `json:"cmds"`
	Turn     string        `json:"turn,omitempty"`
	FrameSeq int           `json:"frame_seq,omitempty"`
}

type CommandResult struct {
	CmdID    string         `json:"cmd_id"`
	OK       bool           `json:"ok"`
	At       float64        `json:"at"`
	Error    string         `json:"error,omitempty"`
	Observed map[string]any `json:"observed,omitempty"`
}
type CommandResultsData struct {
	Results []CommandResult `json:"results"`
}

type SayData struct {
	Text string `json:"text"`
}
type ErrorData struct {
	Code           string `json:"code"`
	Message        string `json:"message"`
	SpeechFallback bool   `json:"speech_fallback,omitempty"`
}
type ConfirmRequestData struct {
	ConfirmID  string  `json:"confirm_id"`
	CmdID      *string `json:"cmd_id"`
	Summary    string  `json:"summary"`
	CountdownS float64 `json:"countdown_s"`
}
type ConfirmReplyData struct {
	ConfirmID string `json:"confirm_id"`
	Approved  bool   `json:"approved"`
}
type ConfirmationsData struct {
	Confirmation bool `json:"confirmations"`
}

type ClientStateData struct {
	Held         []string `json:"held"`
	FrontmostApp *string  `json:"frontmost_app,omitempty"`
	Pointer      *struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"pointer,omitempty"`
	DriveConsent    *bool   `json:"drive_consent,omitempty"`
	FramesHeld      string  `json:"frames_held,omitempty"`
	FramesHeldSince float64 `json:"frames_held_since,omitempty"`
}

type InputNackData struct {
	Scope    string   `json:"scope"`
	CmdIDs   []string `json:"cmd_ids,omitempty"`
	Released []string `json:"released,omitempty"`
}
type TaskActionData struct {
	TaskID any `json:"task_id"`
}
type SafetyEventData struct {
	CmdID     string   `json:"cmd_id"`
	Risk      *float64 `json:"risk,omitempty"`
	Outcome   string   `json:"outcome,omitempty"`
	Reason    *string  `json:"reason,omitempty"`
	Target    *Target  `json:"target,omitempty"`
	FrameSeq  int      `json:"frame_seq,omitempty"`
	Withdrawn bool     `json:"withdrawn,omitempty"`
}
type FrameMetaData struct {
	Seq         uint32    `json:"seq"`
	Width       int       `json:"width,omitempty"`
	Height      int       `json:"height,omitempty"`
	Display     uint32    `json:"display,omitempty"`
	Scale       float64   `json:"scale,omitempty"`
	ChangedRect []int     `json:"changed_rect,omitempty"`
	Region      []float64 `json:"region,omitempty"`
	Windows     int       `json:"windows,omitempty"`
	Captured    float64   `json:"captured,omitempty"`
}
type AXQueryData struct {
	QueryID string  `json:"query_id"`
	App     *string `json:"app,omitempty"`
}
type AXElement struct {
	N           int    `json:"n,omitempty"`
	Role        string `json:"role"`
	Title       string `json:"title,omitempty"`
	Label       string `json:"label,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	ID          string `json:"id,omitempty"`
	Value       string `json:"value,omitempty"`
	Enabled     *bool  `json:"enabled,omitempty"`
	Help        string `json:"help,omitempty"`
	Ancestor    string `json:"ancestor,omitempty"`
	Dialog      string `json:"dialog,omitempty"`
	Layer       string `json:"layer,omitempty"`
	X           int    `json:"x"`
	Y           int    `json:"y"`
	W           int    `json:"w"`
	H           int    `json:"h"`
}
type AXElementsData struct {
	Table     string      `json:"table"`
	FrameSeq  uint32      `json:"frame_seq"`
	Frame     []int       `json:"frame"`
	Elements  []AXElement `json:"elements"`
	Truncated bool        `json:"truncated,omitempty"`
	Unchanged bool        `json:"unchanged,omitempty"`
}
type AXResultData struct {
	QueryID  string      `json:"query_id"`
	App      *string     `json:"app,omitempty"`
	Elements []AXElement `json:"elements"`
	Windows  [][]int     `json:"windows,omitempty"`
	Frame    []int       `json:"frame,omitempty"`
}
type MemorySetData struct {
	Text string `json:"text"`
}
type AnswerInsertData struct {
	Text string `json:"text"`
}
type DrawEventData struct {
	Kind string   `json:"kind"`
	IDs  []string `json:"ids,omitempty"`
	By   string   `json:"by,omitempty"`
}
type LiveStartData struct {
	Provider *string `json:"provider,omitempty"`
	Speak    *bool   `json:"speak,omitempty"`
}
type ClockReportData struct {
	CmdID string   `json:"cmd_id"`
	Obs   *float64 `json:"obs,omitempty"`
	Net   *float64 `json:"net,omitempty"`
	Inf   *float64 `json:"inf,omitempty"`
	Line  *float64 `json:"line,omitempty"`
	Disp  *float64 `json:"disp,omitempty"`
	App   *float64 `json:"app,omitempty"`
	FB    *float64 `json:"fb,omitempty"`
}
type LiveStateData struct {
	On        bool     `json:"on"`
	Provider  *string  `json:"provider,omitempty"`
	FPS       *float64 `json:"fps,omitempty"`
	AudioRate int      `json:"audio_rate,omitempty"`
	Error     string   `json:"error,omitempty"`
}
type LiveTranscriptData struct {
	Role  string `json:"role"`
	Text  string `json:"text"`
	Final bool   `json:"final,omitempty"`
}
type LiveActivityData struct {
	Who         string `json:"who"`
	Active      bool   `json:"active"`
	Interrupted bool   `json:"interrupted,omitempty"`
}
type RoutineStep struct {
	Action string `json:"action"`
	Role   string `json:"role,omitempty"`
	Label  string `json:"label,omitempty"`
	Word   int    `json:"word,omitempty"`
}
type RoutinePlan struct {
	Request string        `json:"request"`
	Target  string        `json:"target"`
	Steps   []RoutineStep `json:"steps"`
}
type RoutinesSetData struct {
	Routines []struct {
		Name string      `json:"name"`
		Plan RoutinePlan `json:"plan"`
	} `json:"routines"`
}

// Pointer helpers for optional protocol fields.
func Str(s string) *string   { return &s }
func Bool(b bool) *bool      { return &b }
func Flt(f float64) *float64 { return &f }

// LooksLikePath keeps net/url-free URL validation out of this package's users.
func ValidModeName(s string) bool {
	return s == "dry-run" || s == "background" || s == "drive" || s == "guide"
}

// NormalizeEventName trims accidental whitespace without accepting unknown names.
func NormalizeEventName(s string) string { s = strings.TrimSpace(s); return s }
