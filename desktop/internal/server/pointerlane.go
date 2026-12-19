package server

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/modes"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

// isOverlayVerb reports the draw verbs handled by our Win32 overlay. These
// never go to the Rust client (whose line parser has no drawing). Every
// DrawShape is here, plus its element form (`el_box` ...) and clear.
func isOverlayVerb(v string) bool {
	if v == "clear" || v == "point_at" {
		return true
	}
	switch v {
	case "circle", "arrow", "highlight", "box", "ellipse", "line", "label", "text",
		"stroke", "step", "card", "answer", "pen", "marker", "erase":
		return true
	}
	if b, ok := strings.CutPrefix(v, "el_"); ok {
		switch b {
		case "box", "highlight", "circle", "ellipse", "arrow", "step", "label", "card", "answer":
			return true
		}
	}
	return false
}

var pointerWordRE = regexp.MustCompile(`[a-z0-9]+`)

// bestPointerElement is a deliberately small pointer lane: match the words of
// a point instruction against visible element names from the accessibility
// table. It needs no model or external Dexter server. ponytail: word overlap
// is the simple baseline; swap in a model-backed selector later.
func bestPointerElement(instruction string, els []protocol.AXElement) (int, bool) {
	stop := map[string]bool{"click": true, "press": true, "tap": true, "double": true, "the": true, "a": true, "an": true, "on": true, "at": true, "to": true, "in": true, "it": true, "this": true, "that": true, "button": true, "please": true, "select": true, "choose": true, "hit": true, "open": true}
	words := pointerWordRE.FindAllString(strings.ToLower(instruction), -1)
	best, bestScore := -1, 0
	for i, e := range els {
		name := strings.ToLower(elementName(e) + " " + e.Value + " " + e.Help)
		if name == " " {
			continue
		}
		score := 0
		for _, w := range words {
			if len(w) >= 2 && !stop[w] && strings.Contains(name, w) {
				score++
			}
		}
		if score == 0 {
			continue
		}
		if pointerWantsClick(instruction) {
			score++
		} // prefer actionable elements for click instructions
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	return best, bestScore > 0
}

func pointerWantsClick(instruction string) bool {
	s := strings.ToLower(instruction)
	return strings.Contains(s, "click") || strings.Contains(s, "press") || strings.Contains(s, "tap") || strings.Contains(s, "double") || strings.Contains(s, "select") || strings.Contains(s, "choose") || strings.Contains(s, "hit")
}

func intArgRaw(n int) json.RawMessage { b, _ := json.Marshal(n); return b }

// handleSimplePoint resolves point "instruction" against the accessibility
// element table, then runs a normal click/double/point_at line through the
// same gate and ack path as any planner command.
func (s *Session) resolveSimplePoint(ctx context.Context, taskID int64, md modes.Mode, instr string, f PlanFrame, gate string, resultAt *float64) (string, string, *apiError) {
	if md == modes.Guide {
		return "", "point is unavailable in Guide: use point_at X Y or a draw line.", nil
	}
	instr = strings.TrimSpace(instr)
	et := s.elementsForFrame(f)
	if et == nil || len(et.Elements) == 0 {
		return "", "point is unavailable here: no accessibility element table. Use click/move/scroll lines instead.", nil
	}
	i, ok := bestPointerElement(instr, et.Elements)
	if !ok {
		return "", fmt.Sprintf("pointer lane found no matching element for %q. Use click X Y or an element number (#N) instead.", instr), nil
	}
	e := et.Elements[i]
	cx, cy := e.X+e.W/2, e.Y+e.H/2
	verb := "point_at"
	l := strings.ToLower(instr)
	if strings.Contains(l, "double") {
		verb = "double"
	} else if pointerWantsClick(instr) {
		verb = "click"
	}
	args := map[string]json.RawMessage{"x": intArgRaw(cx), "y": intArgRaw(cy)}
	raw := fmt.Sprintf("%s %d %d", verb, cx, cy)
	if verb == "point_at" {
		label := elementName(e)
		if label == "" {
			label = "element " + fmt.Sprint(e.N)
		}
		args["label"], _ = json.Marshal(label)
		raw += " " + quoteElementText(label)
	}
	sub := &brainrpc.Parsed{Verb: verb, Args: args, Raw: raw}
	if e := s.runParsed(ctx, taskID, md, sub, gate, f.Seq, resultAt); e != nil {
		return "", "", e
	}
	return raw, fmt.Sprintf("pointer lane chose #%d %s at %d,%d for %q", e.N, elementName(e), cx, cy, instr), nil
}

func (s *Session) handleSimplePoint(ctx context.Context, taskID int64, md modes.Mode, p *brainrpc.Parsed, f PlanFrame, gate string, res *plannerTurnResult) {
	raw, fb, ae := s.resolveSimplePoint(ctx, taskID, md, argText(p, "text"), f, gate, &res.LastResultAt)
	if fb != "" {
		res.Feedback = append(res.Feedback, fb)
	}
	if ae != nil {
		res.Feedback = append(res.Feedback, "pointer lane failed: "+ae.Message)
		return
	}
	if raw == "" {
		return
	}
	res.Progress = true
	res.Ran = append(res.Ran, p.Raw)
}
