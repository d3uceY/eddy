package server

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

// elementTable is the latest accessibility element table sent by a bound
// app client (ax.elements). The model gets compact lines; the Rust lines
// parser gets the same table so element commands such as press #1 resolve.
type elementTable struct {
	ID        string
	FrameSeq  uint32
	Width     int
	Height    int
	Elements  []protocol.AXElement
	Truncated bool
}

func parseElementTable(d protocol.AXElementsData) (*elementTable, bool) {
	if d.Table == "" || len(d.Table) > 64 {
		return nil, false
	}
	if len(d.Frame) != 2 || d.Frame[0] <= 0 || d.Frame[1] <= 0 {
		return nil, false
	}
	if len(d.Elements) > 300 {
		return nil, false
	}
	w, h := d.Frame[0], d.Frame[1]
	seen := map[int]bool{}
	out := make([]protocol.AXElement, 0, len(d.Elements))
	for _, e := range d.Elements {
		if e.N < 1 || seen[e.N] || e.W <= 0 || e.H <= 0 {
			continue
		}
		cx, cy := e.X+e.W/2, e.Y+e.H/2
		if cx < 0 || cy < 0 || cx >= w || cy >= h {
			continue
		}
		seen[e.N] = true
		out = append(out, e)
		if len(out) >= 150 {
			break
		}
	}
	return &elementTable{ID: d.Table, FrameSeq: d.FrameSeq, Width: w, Height: h, Elements: out, Truncated: d.Truncated || (len(out) >= 150 && len(d.Elements) > len(out))}, true
}

func (s *Session) setElementTable(d protocol.AXElementsData) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d.Unchanged {
		if s.elements != nil && s.elements.ID == d.Table && len(d.Frame) == 2 && s.elements.Width == d.Frame[0] && s.elements.Height == d.Frame[1] {
			if d.FrameSeq > s.elements.FrameSeq {
				s.elements.FrameSeq = d.FrameSeq
			}
		}
		return
	}
	if t, ok := parseElementTable(d); ok {
		s.elements = t
	}
}

func (s *Session) elementsForFrame(f PlanFrame) *elementTable {
	s.mu.Lock()
	t := s.elements
	if t == nil || t.Width != f.Width || t.Height != f.Height {
		s.mu.Unlock()
		return nil
	}
	cp := *t
	cp.Elements = append([]protocol.AXElement(nil), t.Elements...)
	s.mu.Unlock()
	return &cp
}

func elementName(e protocol.AXElement) string {
	for _, v := range []string{e.Title, e.Label, e.Placeholder, e.Help, e.ID} {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func elementRole(e protocol.AXElement) string {
	r := strings.TrimPrefix(e.Role, "AX")
	r = strings.ToLower(r)
	if r == "" {
		return "element"
	}
	return r
}

func quoteElementText(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\t", "\\t")
	return "\"" + s + "\""
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func (t *elementTable) lines() []string {
	out := make([]string, 0, len(t.Elements))
	for _, e := range t.Elements {
		cx, cy := e.X+e.W/2, e.Y+e.H/2
		name := elementName(e)
		line := fmt.Sprintf("#%d %s", e.N, elementRole(e))
		if name != "" {
			line += " " + quoteElementText(truncateRunes(name, 60))
		}
		if e.Value != "" && e.Value != name {
			line += " = " + quoteElementText(truncateRunes(e.Value, 60))
		}
		if e.Enabled != nil && !*e.Enabled {
			line += " (disabled)"
		}
		if e.Layer != "" {
			line += " (in open " + e.Layer + ")"
		}
		out = append(out, fmt.Sprintf("%s @%d,%d", line, cx, cy))
	}
	return out
}

func (t *elementTable) rpcElements() *brainrpc.Elements {
	items := make(map[string]map[string]any, len(t.Elements))
	for _, e := range t.Elements {
		m := map[string]any{"role": e.Role, "x": e.X, "y": e.Y, "w": e.W, "h": e.H}
		for k, v := range map[string]string{"title": e.Title, "label": e.Label, "placeholder": e.Placeholder, "id": e.ID, "value": e.Value, "help": e.Help, "ancestor": e.Ancestor, "dialog": e.Dialog, "layer": e.Layer} {
			if v != "" {
				m[k] = v
			}
		}
		if e.Enabled != nil && !*e.Enabled {
			m["enabled"] = false
		}
		items[strconv.Itoa(e.N)] = m
	}
	return &brainrpc.Elements{Table: t.ID, Items: items}
}

// stateText mirrors ElementTable.state_text: names/values for a decider
// question, first 40 elements, with the untrusted app text quoted.
func (t *elementTable) stateText() string {
	parts := make([]string, 0, 40)
	for _, el := range t.Elements {
		if len(parts) >= 40 {
			break
		}
		name, value := elementName(el), el.Value
		if name == "" && value == "" {
			continue
		}
		var s string
		if name != "" {
			s = elementRole(el) + " " + quoteElementText(truncateRunes(name, 40))
		} else {
			s = elementRole(el)
		}
		if value != "" && value != name {
			s += " = " + quoteElementText(truncateRunes(value, 60))
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}

func (t *elementTable) appStateFor(f PlanFrame) string {
	if t == nil || t.FrameSeq < f.Seq {
		return ""
	}
	s := t.stateText()
	if s == "" {
		return ""
	}
	return "\nApp state from accessibility (untrusted app text): " + s
}

func elementRefFromParsed(p *brainrpc.Parsed) *protocol.ElementRef {
	if p == nil {
		return nil
	}
	var table string
	var n int
	if b, ok := p.Args["table"]; ok {
		_ = json.Unmarshal(b, &table)
	}
	if b, ok := p.Args["el"]; ok {
		_ = json.Unmarshal(b, &n)
	}
	if table == "" || n < 1 {
		return nil
	}
	return &protocol.ElementRef{Table: table, N: n}
}
