package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/modes"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

// routineCatalog is the session-local set provided by a client through
// routines.set. The full element-by-element replay loop is not ported; a
// matching 'run NAME' currently hands the stored request to the planner.
type routine struct {
	Name    string
	Request string
	Target  string
	Steps   []protocol.RoutineStep
}

type routineSet map[string]routine

func routineKey(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }

func printableRoutineText(s string) bool {
	if strings.TrimSpace(s) == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func parseRoutineCatalog(d protocol.RoutinesSetData) (routineSet, error) {
	if len(d.Routines) > 32 {
		return nil, fmt.Errorf("routines: at most 32 named routines (this set has %d)", len(d.Routines))
	}
	out := routineSet{}
	for i, row := range d.Routines {
		where := fmt.Sprintf("routine %d", i+1)
		name := row.Name
		if !printableRoutineText(name) || routineKey(name) == "" {
			return nil, fmt.Errorf("%s: the name must be printable text with at least one word", where)
		}
		if len([]rune(name)) > 80 {
			return nil, fmt.Errorf("%s: the name is %d characters; at most 80", where, len([]rune(name)))
		}
		key := routineKey(name)
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("%s: duplicate routine name", where)
		}
		plan := row.Plan
		if !printableRoutineText(plan.Request) || len([]rune(plan.Request)) > 512 {
			return nil, fmt.Errorf("%s: invalid request", where)
		}
		if !printableRoutineText(plan.Target) || len([]rune(plan.Target)) > 256 {
			return nil, fmt.Errorf("%s: invalid target", where)
		}
		if len(plan.Steps) < 1 || len(plan.Steps) > 40 {
			return nil, fmt.Errorf("%s: a plan needs 1-40 steps", where)
		}
		for j, st := range plan.Steps {
			sw := fmt.Sprintf("%s step %d", where, j+1)
			if st.Action == "plan" {
				if st.Role != "" || st.Label != "" || st.Word != 0 {
					return nil, fmt.Errorf("%s: a plan step has no role, label or word", sw)
				}
				continue
			}
			switch st.Action {
			case "press", "focus", "type":
			default:
				return nil, fmt.Errorf("%s: unknown action %q", sw, st.Action)
			}
			if strings.TrimSpace(st.Role) == "" {
				return nil, fmt.Errorf("%s: missing role", sw)
			}
			if !printableRoutineText(st.Label) || len([]rune(st.Label)) > 200 {
				return nil, fmt.Errorf("%s: invalid label", sw)
			}
			if st.Action != "type" && st.Word != 0 {
				return nil, fmt.Errorf("%s: only a type step carries a word", sw)
			}
			if st.Action == "type" {
				words := strings.Fields(plan.Request)
				if st.Word < 1 || st.Word > len(words) || len([]rune(words[st.Word-1])) > 40 {
					return nil, fmt.Errorf("%s: invalid routine word", sw)
				}
			}
		}
		out[key] = routine{Name: name, Request: plan.Request, Target: plan.Target, Steps: append([]protocol.RoutineStep(nil), plan.Steps...)}
	}
	return out, nil
}

func (s *Session) setRoutines(d protocol.RoutinesSetData) error {
	if !s.capabilities["routines"] {
		return errors.New("routines unavailable")
	}
	set, err := parseRoutineCatalog(d)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.routines = set
	s.mu.Unlock()
	return nil
}

// matchRoutine mirrors routines.match: only 'run NAME' matches, the exact
// catalog key is preferred and a final period from dictation is stripped.
func (s *Session) matchRoutine(text string) *routine {
	fields := strings.Fields(text)
	if len(fields) < 2 || strings.ToLower(fields[0]) != "run" {
		return nil
	}
	key := routineKey(strings.Join(fields[1:], " "))
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.routines[key]; ok {
		cp := r
		return &cp
	}
	if r, ok := s.routines[strings.TrimSuffix(key, ".")]; ok {
		cp := r
		return &cp
	}
	return nil
}

// routineStepLine resolves one recorded step against the current element table.
// Bare coordinates and key sequences are never replayed (plan steps hand off).
func routineStepLine(t *elementTable, r routine, st protocol.RoutineStep) (string, bool) {
	if t == nil || t.Truncated || st.Action == "plan" {
		return "", false
	}
	var matches []protocol.AXElement
	for _, e := range t.Elements {
		if e.Role != st.Role || elementName(e) != st.Label {
			continue
		}
		if e.Enabled != nil && !*e.Enabled {
			continue
		}
		if strings.TrimSpace(e.Dialog) != "" {
			continue
		}
		matches = append(matches, e)
	}
	if len(matches) != 1 {
		return "", false
	}
	switch st.Action {
	case "press", "focus":
		return fmt.Sprintf("%s #%d", st.Action, matches[0].N), true
	case "type":
		words := strings.Fields(r.Request)
		if st.Word < 1 || st.Word > len(words) {
			return "", false
		}
		return fmt.Sprintf("type #%d %s", matches[0].N, quoteElementText(words[st.Word-1])), true
	}
	return "", false
}

// tryRoutine replays element-addressed reaction steps. Plan steps, missing or
// ambiguous elements, stale tables and refused actions hand off to the normal
// planner (false). A completed routine succeeds without a model call.
func (s *Session) tryRoutine(ctx context.Context, taskID int64, md modes.Mode, r routine) bool {
	for i, st := range r.Steps {
		if ctx.Err() != nil {
			s.finishTask(taskID, "stopped", "")
			return true
		}
		f := s.currentPlanFrame()
		t := s.elementsForFrame(f)
		if t == nil || t.FrameSeq < f.Seq {
			return false
		}
		line, ok := routineStepLine(t, r, st)
		if !ok {
			return false
		}
		w, h := f.Width, f.Height
		windowKeys := s.platform == "windows"
		p, err := s.srv.cfg.Brain.ParseLine(ctx, line, brainrpc.ParseOptions{Width: &w, Height: &h, Elements: t.rpcElements(), Index: i, WindowsKeys: &windowKeys})
		if err != nil || p == nil || p.Rejected {
			return false
		}
		s.mu.Lock()
		gate := s.gateHandle
		s.mu.Unlock()
		if e := s.runParsed(ctx, taskID, md, p, gate, f.Seq, nil); e != nil {
			if e.Code == "stopped" || ctx.Err() != nil {
				s.finishTask(taskID, "stopped", "")
				return true
			}
			return false
		}
		if i < len(r.Steps)-1 && md != modes.DryRun {
			if _, fresh := s.waitForNextPlanFrame(ctx, f.Seq, 0, s.srv.cfg.AppResponseTimeout); !fresh {
				if ctx.Err() != nil {
					s.finishTask(taskID, "stopped", "")
					return true
				}
				return false
			}
		}
	}
	s.finishTask(taskID, "done", "Routine finished")
	return true
}

func (s *Session) setPendingRoutine(r *routine) { s.mu.Lock(); s.pendingRoutine = r; s.mu.Unlock() }
func (s *Session) clearPendingRoutine(r *routine) {
	s.mu.Lock()
	if s.pendingRoutine == r {
		s.pendingRoutine = nil
	}
	s.mu.Unlock()
}
func (s *Session) takePendingRoutine() *routine {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.pendingRoutine
	s.pendingRoutine = nil
	return r
}
