package server

import (
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func TestAnswerInsertNormalizesAndTypesThroughGate(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	jpg := tinyJPEG(200, 100)
	msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, jpg)
	_ = c.WriteMessage(websocket.BinaryMessage, msg)
	writeEnv(t, c, protocol.AnswerInsert, protocol.AnswerInsertData{Text: "  hello\u200b  world\n"})
	for {
		e := readEnv(t, c)
		switch e.Type {
		case protocol.Commands:
			d, _ := protocol.DecodeData[protocol.CommandsData](e.Data)
			if len(d.Cmds) != 1 || d.Cmds[0].Line != "type \"hello world\"" {
				t.Fatalf("insert line: %+v", d.Cmds)
			}
			rs := []protocol.CommandResult{{CmdID: d.Cmds[0].CmdID, OK: true, At: 1}}
			writeEnv(t, c, protocol.CommandResults, protocol.CommandResultsData{Results: rs})
			return
		case protocol.Error:
			t.Fatalf("error: %s", e.Data)
		}
	}
}
func TestInsertTextRemovesBidiAndCollapsesWhitespace(t *testing.T) {
	if got := insertText("  A\u202eB\tC\nD  "); got != "AB C D" {
		t.Fatalf("insertText = %q", got)
	}
}

func TestAnswerInsertRejectsEmptyOrOverlong(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	for i, text := range []string{"   ", strings.Repeat("x", 2001)} {
		if i > 0 {
			_ = c.Close()
			c = dial(t, s)
			handshake(t, c, baseSession())
		}
		writeEnv(t, c, protocol.AnswerInsert, protocol.AnswerInsertData{Text: text})
		e := readEnv(t, c)
		if e.Type != protocol.Error {
			t.Fatalf("case %d got %s want error", i, e.Type)
		}
		d, _ := protocol.DecodeData[protocol.ErrorData](e.Data)
		if d.Code != "bad_event" {
			t.Fatalf("error code: %s", d.Code)
		}
	}
}
