package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/decider"
	"github.com/d3uceY/eddy/desktop/internal/modes"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

type apiError struct{ Code, Message string }

func (e *apiError) Error() string { return e.Message }

const dryRunOnlyMessage = "The Demo model is scripted and runs in dry-run only. Switch to Dry-run, or pick a real model for Background or Drive."

func argText(p *brainrpc.Parsed, key string) string {
	raw, ok := p.Args[key]
	if !ok {
		return ""
	}
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func demoScript(width, height int) string {
	x, y := 640, 360
	if width <= 0 || height <= 0 {
		width, height = 1280, 720
	}
	if x >= width || y >= height {
		x, y = width/2, height/2
	}
	return fmt.Sprintf("say \"This is a dry run. I plan every click and key, and post nothing.\"\nmove %d %d\nclick %d %d\ntype \"hello from Eddy\"\ndone \"dry run finished, nothing was sent to your apps\"\n", x, y, x, y)
}

// startTask validates everything before creating a task, then runs the plan in
// the background while the WebSocket keeps handling acks and confirmations.
func (s *Session) startTask(origin, text string, modeOverride *modes.Mode, providerOverride, deciderOverride string) (TaskRecord, *apiError) {
	return s.startTaskWithID(0, origin, text, modeOverride, providerOverride, deciderOverride)
}

// startTaskWithID is startTask for an existing task (task.activate): the
// original id, title, origin and notes are kept, state becomes active and a
// fresh plan run starts.
func (s *Session) startTaskWithID(taskID int64, origin, text string, modeOverride *modes.Mode, providerOverride, deciderOverride string) (TaskRecord, *apiError) {
	if taskID != 0 {
		rec, ok := s.srv.getTask(taskID)
		if !ok {
			return TaskRecord{}, &apiError{"bad_event", "unknown task"}
		}
		text, origin = rec.Title, rec.Origin
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return TaskRecord{}, &apiError{"bad_event", "empty task"}
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return TaskRecord{}, &apiError{"bad_event", "session closed"}
	}
	if s.busy {
		s.mu.Unlock()
		return TaskRecord{}, &apiError{"bad_event", "Invalid event or busy session"}
	}
	md := s.mode
	if modeOverride != nil {
		md = *modeOverride
	}
	if err := modes.ValidateAvailable(md, s.modes, s.driveConsent); err != nil {
		s.mu.Unlock()
		return TaskRecord{}, &apiError{"bad_event", err.Error()}
	}
	provider := providerOverride
	if provider == "" {
		provider = s.srv.cfg.Provider
	}
	dec := deciderOverride
	if dec == "" {
		dec = s.srv.cfg.Decider
	}
	if strings.HasPrefix(strings.ToLower(provider), "fake:") {
		ok := md == modes.DryRun || md == modes.Guide || (md == modes.Background && s.targetApp != nil)
		if !ok {
			s.mu.Unlock()
			return TaskRecord{}, &apiError{"dry_run_only", dryRunOnlyMessage}
		}
	}
	if !strings.HasPrefix(strings.ToLower(provider), "fake:") && s.srv.cfg.Planner == nil {
		s.mu.Unlock()
		return TaskRecord{}, &apiError{"provider_unavailable", "No planner bridge is attached for " + provider + "."}
	}
	if s.srv.cfg.Brain == nil {
		s.mu.Unlock()
		return TaskRecord{}, &apiError{"brain_unavailable", "The Rust brain sidecar is not running."}
	}
	if s.gateHandle == "" {
		s.mu.Unlock()
		return TaskRecord{}, &apiError{"brain_unavailable", "The Rust brain gate is not ready."}
	}
	s.busy = true
	s.mode = md
	s.mu.Unlock()
	var task TaskRecord
	if taskID == 0 {
		task = s.srv.newTask(text, origin)
	} else {
		task, _ = s.srv.updateTask(taskID, func(t *TaskRecord) { t.State = "active"; t.Outcome = nil })
	}
	ctx, cancel := context.WithTimeout(s.ctx, s.srv.cfg.TaskTimeout)
	s.mu.Lock()
	s.currentTask = task.TaskID
	s.taskCancel = cancel
	s.mode = md
	s.mu.Unlock()
	_ = s.emitTask(task)
	_ = s.sendLabel("Thinking")
	go s.planTask(ctx, task.TaskID, text, md, provider, dec)
	return task, nil
}

type plannerTurnResult struct {
	Done             bool
	Summary          string
	Said             bool
	Ran              []string
	Actions          []string // every MUTATING line, including blocked repeats
	Blocked          []string // display labels for skipped repeats
	LastMutatingVerb string
	LastMutatingRaw  string
	LastMutatingKeys []string
	LastResultAt     float64
	Feedback         []string
	Zooms            [][]byte
	ZoomLabels       []string
	Progress         bool
}

func (s *Session) currentPlanFrame() PlanFrame {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := PlanFrame{
		JPEG: append([]byte(nil), s.lastFrameJPEG...), Width: s.lastFrameW, Height: s.lastFrameH,
		Seq: s.lastFrameSeq, Captured: s.lastFrameCaptured,
		ChangedRect: append([]int(nil), s.lastFrameChangedRect...), Windows: s.lastFrameWindows,
	}
	if s.lastFrameChangedRect != nil && f.ChangedRect == nil {
		f.ChangedRect = []int{} // keep the heartbeat's empty-but-present rect
	}
	if f.Width <= 0 {
		f.Width = 1280
	}
	if f.Height <= 0 {
		f.Height = 720
	}
	return f
}

// waitForNextPlanFrame waits briefly for the screen to react after a mutating
// turn (the reference's app_response_timeout_s, 1.5 s). It returns the newest
// frame even when no newer frame arrives.
// waitForNextPlanFrame waits briefly for the screen to react after a mutating
// turn. A frame recorded before the command's client timestamp (after) is a
// stale capture and does not count; captures with no timestamp (older fake
// clients) are accepted. The bool says whether a fresh frame arrived.
func (s *Session) waitForNextPlanFrame(ctx context.Context, seq uint32, after float64, timeout time.Duration) (PlanFrame, bool) {
	deadline := time.Now().Add(timeout)
	for {
		f := s.currentPlanFrame()
		if f.Seq != seq {
			if after == 0 || f.Captured == 0 || f.Captured >= after {
				return f, true
			}
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return f, false
		}
		select {
		case <-ctx.Done():
			return f, false
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func (s *Session) plannerText(ctx context.Context, req PlanRequest) (string, string, error) {
	if s.srv.cfg.Planner == nil {
		if strings.HasPrefix(strings.ToLower(req.Provider), "fake:") {
			return demoScript(req.Frame.Width, req.Frame.Height), "pixels", nil
		}
		return "", "", errors.New("No Python planner bridge is attached for " + req.Provider + ".")
	}
	pctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	out, space, err := s.srv.cfg.Planner(pctx, req)
	cancel()
	if err == nil && strings.TrimSpace(out) != "" {
		if space == "" {
			space = "pixels"
		}
		return out, space, nil
	}
	// The scripted Demo planner has an offline fallback. Hosted providers
	// report the Python provider's error instead of quietly replaying Demo.
	if strings.HasPrefix(strings.ToLower(req.Provider), "fake:") {
		return demoScript(req.Frame.Width, req.Frame.Height), "pixels", nil
	}
	if err == nil {
		err = errors.New("The planner returned an empty reply.")
	}
	return "", "", err
}

func (s *Session) runPlannerTurn(ctx context.Context, taskID int64, md modes.Mode, script, space string, f PlanFrame, gate string, prevActions []string, repeatStreak int) (plannerTurnResult, *apiError) {
	var res plannerTurnResult
	width, height := f.Width, f.Height
	windowKeys := s.platform == "windows"
	opctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	var rpcElements *brainrpc.Elements
	if et := s.elementsForFrame(f); et != nil {
		rpcElements = et.rpcElements()
	}
	stream, err := s.srv.cfg.Brain.NewStream(opctx, brainrpc.StreamOptions{Width: &width, Height: &height, Space: space, WindowsKeys: &windowKeys, Elements: rpcElements})
	cancel()
	if err != nil {
		return res, &apiError{"brain_error", err.Error()}
	}
	defer func() {
		c, c2 := context.WithTimeout(context.Background(), time.Second)
		_ = s.srv.cfg.Brain.DropStream(c, stream)
		c2()
	}()
	const chunkSize = 13
	for i := 0; i < len(script); i += chunkSize {
		if ctx.Err() != nil {
			return res, &apiError{"stopped", "stopped"}
		}
		end := i + chunkSize
		if end > len(script) {
			end = len(script)
		}
		fctx, c := context.WithTimeout(context.Background(), 10*time.Second)
		chunk, err := s.srv.cfg.Brain.Feed(fctx, stream, script[i:end])
		c()
		if err != nil {
			return res, &apiError{"brain_error", err.Error()}
		}
		for j := range chunk.Items {
			if ctx.Err() != nil {
				return res, &apiError{"stopped", "stopped"}
			}
			p := &chunk.Items[j]
			if p.Rejected {
				s.srv.appendNote(taskID, "rejected: "+p.Reason)
				return res, &apiError{"bad_reply", "The planner wrote a command that could not run: " + p.Reason}
			}
			switch p.Verb {
			case "done":
				res.Done = true
				res.Summary = argText(p, "text")
				return res, nil
			case "say":
				if t := argText(p, "text"); t != "" {
					res.Said = true
					_ = s.emit(protocol.Say, protocol.SayData{Text: t})
				}
			case "inspect":
				z, label, fail := cropInspect(f.JPEG, p)
				res.Progress = true
				if fail != "" {
					res.Feedback = append(res.Feedback, "inspect failed: "+fail)
				} else {
					res.Zooms = append(res.Zooms, z...)
					res.ZoomLabels = append(res.ZoomLabels, label)
					s.mu.Lock()
					canQuery := s.capabilities["ax.query"]
					s.mu.Unlock()
					if canQuery {
						var rx, ry, rw, rh int
						_ = json.Unmarshal(p.Args["x"], &rx)
						_ = json.Unmarshal(p.Args["y"], &ry)
						_ = json.Unmarshal(p.Args["w"], &rw)
						_ = json.Unmarshal(p.Args["h"], &rh)
						left, top := maxInt(0, rx), maxInt(0, ry)
						right, bottom := minInt(f.Width, rx+rw), minInt(f.Height, ry+rh)
						cx, cy := (left+right-1)/2, (top+bottom-1)/2
						qctx, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
						if ar, err := s.queryAX(qctx); err == nil {
							if fb := axFeedbackAt(label, cx, cy, ar); fb != "" {
								res.Feedback = append(res.Feedback, fb)
							}
						}
						cancel()
					}
				}
			case "note":
				if t := argText(p, "text"); t != "" {
					if r, ok := s.srv.appendNote(taskID, t); ok {
						_ = s.emitTask(r)
					}
				}
			case "point":
				s.handleSimplePoint(ctx, taskID, md, p, f, gate, &res)
			case "task":
				// task add/done from the planner update the task store and add the same feedback as the reference. Activate remains an explicit no-op here.
				switch argText(p, "op") {
				case "add":
					if text := argText(p, "text"); text != "" {
						rec := s.srv.addPlannerTask(text)
						_ = s.emitTask(rec)
						res.Feedback = append(res.Feedback, fmt.Sprintf("task #%d added (%s)", rec.TaskID, rec.State))
					}
				case "activate":
					if id, ok := argInt64(p, "id"); ok {
						if rec, found := s.srv.updateTask(id, func(t *TaskRecord) { t.State = "active"; t.Outcome = nil }); found {
							_ = s.emitTask(rec)
							res.Feedback = append(res.Feedback, fmt.Sprintf("task #%d activated", id))
						} else {
							res.Feedback = append(res.Feedback, fmt.Sprintf("task #%d not found", id))
						}
					}
				case "done":
					if id, ok := argInt64(p, "id"); ok {
						if rec, found := s.srv.setTaskState(id, "done"); found {
							_ = s.emitTask(rec)
							res.Feedback = append(res.Feedback, fmt.Sprintf("task #%d done", id))
						} else {
							res.Feedback = append(res.Feedback, fmt.Sprintf("task #%d not found", id))
						}
					}
				}
			default:
				if md == modes.Guide && !modes.GuideAllows(p.Verb) {
					return res, &apiError{"guide_mode", "Guide mode never acts: " + p.Raw}
				}
				if modes.IsMutating(p.Verb) {
					res.Actions = append(res.Actions, p.Raw)
					if repeatStreak >= 1 && sameStringPrefix(res.Actions, prevActions) {
						label := p.Raw
						if p.Verb == "type" || p.Verb == "el_type" {
							label = "type [redacted]"
						}
						res.Blocked = append(res.Blocked, label)
						continue
					}
				}
				if e := s.runParsed(ctx, taskID, md, p, gate, f.Seq, &res.LastResultAt); e != nil {
					return res, e
				}
				res.Ran = append(res.Ran, p.Raw)
				if modes.IsMutating(p.Verb) {
					res.LastMutatingVerb, res.LastMutatingRaw = p.Verb, p.Raw
					res.LastMutatingKeys = nil
					if p.Verb == "press" {
						if raw, ok := p.Args["keys"]; ok {
							_ = json.Unmarshal(raw, &res.LastMutatingKeys)
						}
					}
				}
			}
		}
	}
	return res, nil
}

func sameStringPrefix(a, b []string) bool {
	if len(a) > len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameStringList(a, b []string) bool {
	return len(a) == len(b) && sameStringPrefix(a, b)
}

func (s *Session) stepDoneProbability(ctx context.Context, task, expected string, images [][]byte, appState string) (float64, bool) {
	dctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	question := "Task: " + task + "\nExpected effect: " + expected
	if appState != "" {
		question += appState
	}
	answers, err := s.srv.cfg.DeciderEngine.Decide(dctx, []decider.Question{decider.StepDone()}, decider.Input{Text: question, Images: images})
	if err != nil || len(answers) == 0 || answers[0].Probability == nil {
		return 0, false
	}
	return *answers[0].Probability, true
}

func hasString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// settleNoVisibleChange mirrors the reference's post-action check: only in a
// live acting mode (not dry-run), a click/double/element press or Return that
// produced no new frame gets feedback. It is true when a following done must
// be refused.
func settleNoVisibleChange(md modes.Mode, moved bool, res plannerTurnResult) (feedback, refusal string) {
	if md == modes.DryRun || moved || res.LastMutatingRaw == "" {
		return "", ""
	}
	switch res.LastMutatingVerb {
	case "click", "double", "el_press":
		return "No visible screen change after " + res.LastMutatingRaw + ". Verify the target position or try a different control.", "click"
	case "press":
		if hasString(res.LastMutatingKeys, "return") {
			return "No visible screen change after " + res.LastMutatingRaw + ". In web browsers or background mode, Return may not submit the form: try clicking the Search or Submit button or focusing the field first.", "submit"
		}
	}
	return "", ""
}

// replanMinArea is the reference's replan_min_area: a changed rect smaller
// than this share of the frame is a caret, counter or pointer, not a stale
// plan.
const replanMinArea = 0.02

// smallChange is the reference's _small_change: the client says only a small
// region changed ([] = none). A window appeared or closed, or the captured
// area changed size: never small, however few pixels the dialog covers.
func smallChange(f, base *PlanFrame) bool {
	if base != nil && (f.Windows != base.Windows || f.Width != base.Width || f.Height != base.Height) {
		return false
	}
	if f.ChangedRect == nil {
		return false
	}
	if len(f.ChangedRect) == 0 {
		return true
	}
	if len(f.ChangedRect) != 4 {
		return false
	}
	area := float64(f.ChangedRect[2]) * float64(f.ChangedRect[3])
	return area < replanMinArea*float64(f.Width)*float64(f.Height)
}

// alreadyChanging is the reference's _already_changing: true when this
// changed rect lies inside an area that changed on its own earlier in the
// task (a video, a ticker, an animated ad). It records the rect either way.
// Missing or malformed rects are never already-changed.
func (s *Session) alreadyChanging(f *PlanFrame) bool {
	if f == nil || len(f.ChangedRect) != 4 {
		return false
	}
	x, y, w, h := f.ChangedRect[0], f.ChangedRect[1], f.ChangedRect[2], f.ChangedRect[3]
	const margin = 8
	s.mu.Lock()
	defer s.mu.Unlock()
	known := false
	for _, a := range s.changingAreas {
		if x >= a[0]-margin && y >= a[1]-margin && x+w <= a[0]+a[2]+margin && y+h <= a[1]+a[3]+margin {
			known = true
			break
		}
	}
	if !known {
		s.changingAreas = append(s.changingAreas, [4]int{x, y, w, h})
		if len(s.changingAreas) > 16 {
			s.changingAreas = s.changingAreas[len(s.changingAreas)-16:]
		}
	}
	return known
}

// wantsReplan asks the decider whether a screen change makes the current plan
// stale. The wording and threshold are the Python planner's _replan_watch.
func (s *Session) wantsReplan(ctx context.Context, task string, confirmed []string, f *PlanFrame) bool {
	if s.srv.cfg.DeciderEngine == nil {
		return false
	}
	plan := strings.Join(confirmed, "; ")
	if len(confirmed) > 6 {
		plan = strings.Join(confirmed[len(confirmed)-6:], "; ")
	}
	if plan == "" {
		plan = task
	}
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	answers, err := s.srv.cfg.DeciderEngine.Decide(dctx, []decider.Question{decider.NeedsReplan()}, decider.Input{
		Text: "Task: " + task + "\nPlan so far: " + plan, Images: [][]byte{f.JPEG},
	})
	if err != nil || len(answers) == 0 || answers[0].Probability == nil {
		return false
	}
	return *answers[0].Probability >= 0.6
}

func (s *Session) appNoteName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.appNotes {
		return ""
	}
	if s.targetApp != nil && strings.TrimSpace(*s.targetApp) != "" {
		return strings.TrimSpace(*s.targetApp)
	}
	if s.state.FrontmostApp != nil {
		return strings.TrimSpace(*s.state.FrontmostApp)
	}
	return ""
}

func (s *Session) planTask(ctx context.Context, taskID int64, text string, md modes.Mode, provider, _ string) {
	defer func() {
		s.mu.Lock()
		if s.currentTask == taskID {
			s.busy = false
			s.currentTask = 0
			s.taskCancel = nil
		}
		s.mu.Unlock()
	}()
	if r := s.takePendingRoutine(); r != nil {
		if s.tryRoutine(ctx, taskID, md, *r) {
			return
		}
	}
	maxTurns := s.srv.cfg.MaxTurns
	if maxTurns < 1 {
		maxTurns = 6
	}
	s.mu.Lock()
	s.changingAreas = nil
	s.mu.Unlock()
	confirmed := []string{}
	feedback := []string{}
	var prevActions []string
	repeatStreak := 0
	zooms := [][]byte{}
	zoomLabels := []string{}
	for turn := 1; turn <= maxTurns; turn++ {
		if notes := s.takeDrawNotes(); len(notes) > 0 {
			feedback = append(feedback, notes...)
		}
		if rec, ok := s.srv.getTask(taskID); !ok || rec.State != "active" {
			// The planner or the app ended this task during the last turn.
			// Do not start another planner call for a terminal task.
			if ok {
				s.finishTaskOutcome(taskID, rec.State, "", "")
			}
			return
		}
		if ctx.Err() != nil {
			s.finishTask(taskID, "stopped", "")
			return
		}
		f := s.currentPlanFrame()
		notes := []string{}
		if rec, ok := s.srv.getTask(taskID); ok {
			notes = append(notes, rec.Notes...)
		}
		req := PlanRequest{
			Provider: provider, Task: text, Mode: string(md), Language: s.srv.cfg.Language,
			Turn: turn, MaxTurns: maxTurns, Frame: f,
			Confirmed: append([]string(nil), confirmed...), Feedback: append([]string(nil), feedback...), Notes: notes,
			AppName: s.appNoteName(), ZoomImages: zooms, ZoomLabels: zoomLabels, TasksSummary: s.srv.taskSummary(), Memory: s.memoryValue(),
		}
		if et := s.elementsForFrame(f); et != nil {
			req.Elements = et.lines()
			req.ElementsTruncated = et.Truncated
		}
		script, space, err := s.plannerText(ctx, req)
		zooms, zoomLabels = nil, nil
		if ctx.Err() != nil {
			s.finishTask(taskID, "stopped", "")
			return
		}
		if err != nil {
			s.failTask(taskID, "planner_error", err.Error())
			return
		}
		// The Python planner watches for an unexpected screen change while the
		// model streams. This bridge call is not streamed, so check once it
		// returns, before any command runs: a new frame that is not a small
		// change and not an already-changing area asks whether the plan is stale.
		if next := s.currentPlanFrame(); next.Seq != f.Seq && !smallChange(&next, &f) &&
			!s.alreadyChanging(&next) && s.wantsReplan(ctx, text, confirmed, &next) {
			feedback = append(feedback, "The screen changed unexpectedly; re-plan from the new screenshot.")
			continue
		}
		s.mu.Lock()
		gate := s.gateHandle
		s.mu.Unlock()
		changeBase := s.changeCount()
		res, ae := s.runPlannerTurn(ctx, taskID, md, script, space, f, gate, prevActions, repeatStreak)
		if ae != nil {
			if ctx.Err() != nil || ae.Code == "stopped" {
				s.finishTask(taskID, "stopped", "")
				return
			}
			s.failTask(taskID, ae.Code, ae.Message)
			return
		}
		feedback = append(feedback, res.Feedback...)
		if len(res.Zooms) > 0 {
			zooms = append(zooms, res.Zooms...)
			zoomLabels = append(zoomLabels, res.ZoomLabels...)
		}
		if len(res.Actions) > 0 && len(res.Blocked) == len(res.Actions) {
			s.failTask(taskID, "stuck", "skipped a third attempt at the same actions: "+strings.Join(res.Blocked, "; "))
			return
		}
		moved := false
		if len(res.Ran) > 0 {
			next, fresh := s.waitForNextPlanFrame(ctx, f.Seq, res.LastResultAt, s.srv.cfg.AppResponseTimeout)
			moved = fresh && next.Seq != f.Seq && (s.changeCount() > changeBase || frameChanged(f.JPEG, next.JPEG, s.srv.cfg.ChangeThreshold))
			f = next
			if ctx.Err() != nil {
				s.finishTask(taskID, "stopped", "")
				return
			}
		}
		noVisibleFeedback, noVisibleKind := settleNoVisibleChange(md, moved, res)
		if noVisibleFeedback != "" {
			feedback = append(feedback, noVisibleFeedback)
		}
		if len(res.Actions) > 0 {
			same := sameStringList(res.Actions, prevActions)
			if same && !moved {
				repeatStreak++
			} else {
				repeatStreak = 0
			}
			prevActions = append([]string(nil), res.Actions...)
			if repeatStreak == 1 {
				feedback = append(feedback, "You wrote exactly the same actions as last turn: "+strings.Join(res.Actions, "; ")+". They did not finish the task. Do something different, or say what is blocking you. The same actions again will be skipped.")
			}
		}
		if res.Done {
			if noVisibleKind != "" {
				feedback = append(feedback, "You wrote done, but your last action changed nothing on screen, so it did not take effect. If the task was already complete before it, reply with done alone; otherwise try another way.")
				if turn < maxTurns {
					confirmed = append(confirmed, res.Ran...)
					continue
				}
				s.failTask(taskID, "unverified", "model said done but its last action changed nothing on screen (no turns left)")
				return
			}
			appState := ""
			if et := s.elementsForFrame(f); et != nil {
				appState = et.appStateFor(f)
			}
			p, gotP := s.stepDoneProbability(ctx, text, res.Summary, [][]byte{f.JPEG}, appState)
			if !gotP {
				if md != modes.DryRun {
					s.failTask(taskID, "unverified", "model said done but step_done returned no verdict")
					return
				}
			} else if p < s.srv.cfg.DoneThreshold {
				if turn < maxTurns {
					feedback = append(feedback, fmt.Sprintf("Verifier thinks the task is not done yet (p=%.2f). Check the screen and continue.", p))
					confirmed = append(confirmed, res.Ran...)
					continue
				}
				s.failTask(taskID, "unverified", fmt.Sprintf("model said done but step_done p=%.2f < %.2f (the latest screenshot does not show the claimed effect; no turns left)", p, s.srv.cfg.DoneThreshold))
				return
			}
			s.finishTask(taskID, "done", res.Summary)
			return
		}
		confirmed = append(confirmed, res.Ran...)
		if len(res.Ran) == 0 && res.Said {
			s.finishTaskOutcome(taskID, "done", "needs_input", "")
			return
		}
		if len(res.Ran) == 0 && !res.Progress {
			feedback = append(feedback, "Your previous reply had no command lines. Reply with command lines only, or done with a summary.")
			continue
		}
		appState := ""
		if et := s.elementsForFrame(f); et != nil {
			appState = et.appStateFor(f)
		}
		if p, ok := s.stepDoneProbability(ctx, text, "everything the task asks for is complete.", [][]byte{f.JPEG}, appState); ok && p >= s.srv.cfg.EarlyDoneThreshold {
			s.finishTask(taskID, "done", "verified complete")
			return
		}
	}
	if ctx.Err() != nil {
		s.finishTask(taskID, "stopped", "")
		return
	}
	s.failTask(taskID, "max_turns", fmt.Sprintf("The task reached its turn limit (%d).", maxTurns))
}

func (s *Session) finishTask(taskID int64, state, summary string) {
	outcome := ""
	if state == "done" {
		outcome = "completed"
	}
	s.finishTaskOutcome(taskID, state, outcome, summary)
}

func (s *Session) finishTaskOutcome(taskID int64, state, outcome, summary string) {
	if state == "done" && summary != "" {
		// Say the done summary before announcing done: the Rust runner stops
		// reading as soon as it receives task.updated done, and users expect
		// to see that final line.
		_ = s.emit(protocol.Say, protocol.SayData{Text: summary})
	}
	rec, _ := s.srv.updateTask(taskID, func(t *TaskRecord) {
		if t.State != "active" {
			return
		}
		t.State = state
		if outcome == "" {
			t.Outcome = stateOutcome(state)
		} else {
			o := outcome
			t.Outcome = &o
		}
		if summary != "" {
			t.Notes = append(t.Notes, summary)
		}
	})
	s.mu.Lock()
	mine := s.currentTask == taskID
	s.mu.Unlock()
	if mine {
		s.clearHeldInput()
	}
	// Clear the active slot BEFORE announcing done. A one-shot Rust client
	// exits as soon as it reads task.updated done and closes its socket; if the
	// slot were still named, close() would wrongly overwrite "completed" with
	// "stopped" (a real race found by the app-level Rust client test).
	s.mu.Lock()
	mine = s.currentTask == taskID
	if mine {
		s.busy = false
		s.currentTask = 0
		s.taskCancel = nil
	}
	s.mu.Unlock()
	_ = s.emitTask(rec)
	if mine {
		_ = s.sendLabel("Listening")
	}
}

func (s *Session) failTask(taskID int64, code, message string) {
	if message != "" {
		_, _ = s.srv.appendNote(taskID, message)
	}
	rec, _ := s.srv.updateTask(taskID, func(t *TaskRecord) {
		if t.State != "active" {
			return
		}
		t.State = "stopped"
		t.Outcome = stateOutcome("stopped")
	})
	_ = s.emitTask(rec)
	_ = s.emitError(code, message)
	s.mu.Lock()
	mine := s.currentTask == taskID
	s.mu.Unlock()
	if mine {
		s.clearHeldInput()
	}
	s.mu.Lock()
	mine = s.currentTask == taskID
	if mine {
		s.busy = false
		s.currentTask = 0
		s.taskCancel = nil
	}
	s.mu.Unlock()
	if mine {
		_ = s.sendLabel("Listening")
	}
}

func (s *Session) waitForResult(ctx context.Context, cmdID string, ch <-chan protocol.CommandResult) (protocol.CommandResult, error) {
	t := time.NewTimer(s.srv.cfg.CommandTimeout)
	defer t.Stop()
	select {
	case r := <-ch:
		return r, nil
	case <-t.C:
		return protocol.CommandResult{}, errors.New("timed out waiting for the app to run the command")
	case <-ctx.Done():
		return protocol.CommandResult{}, ctx.Err()
	}
}

func (s *Session) emitSafety(cmdID, outcome string, risk *float64, reason string, seq uint32) {
	ev := protocol.SafetyEventData{CmdID: cmdID, Outcome: outcome, Risk: risk, FrameSeq: int(seq)}
	if reason != "" {
		ev.Reason = &reason
	}
	_ = s.emit(protocol.SafetyFinished, ev)
}

func (s *Session) askConfirm(ctx context.Context, cmdID, summary string, risk *float64, reason string, seq uint32) (bool, *apiError) {
	cid := "cf_" + randomHex(8)
	ch := make(chan bool, 1)
	s.mu.Lock()
	s.pendingConfirms[cid] = ch
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.pendingConfirms, cid); s.mu.Unlock() }()
	started := protocol.SafetyEventData{CmdID: cmdID, Outcome: "confirm", Risk: risk, FrameSeq: int(seq)}
	if reason != "" {
		started.Reason = &reason
	}
	_ = s.emit(protocol.SafetyStarted, started)
	_ = s.sendLabel("Waiting for you")
	if err := s.emit(protocol.ConfirmRequest, protocol.ConfirmRequestData{ConfirmID: cid, CmdID: &cmdID, Summary: summary, CountdownS: s.srv.cfg.ConfirmSeconds}); err != nil {
		return false, &apiError{"client_closed", err.Error()}
	}
	t := time.NewTimer(time.Duration(s.srv.cfg.ConfirmSeconds * float64(time.Second)))
	defer t.Stop()
	approved := false
	select {
	case approved = <-ch:
	case <-t.C:
		approved = false
	case <-ctx.Done():
		return false, &apiError{"stopped", "stopped"}
	}
	_ = s.sendLabel("Working")
	if approved {
		s.emitSafety(cmdID, "allow", risk, "", seq)
		return true, nil
	}
	s.emitSafety(cmdID, "block", risk, "confirmation denied", seq)
	return false, nil
}

// runParsed applies the Rust gate, the Go decider (risk questions) and the
// mode/confirmation rules, then sends one wire command and waits for its ack.
func (s *Session) runParsed(ctx context.Context, taskID int64, md modes.Mode, p *brainrpc.Parsed, gate string, seq uint32, resultAt *float64) *apiError {
	fm := s.mappingForSeq(seq)
	if md == modes.Guide {
		if !modes.GuideAllows(p.Verb) {
			return &apiError{"guide_mode", "Guide mode never acts: " + p.Raw}
		}
	} else if err := modes.Check(md, nil, s.driveConsent, s.targetApp != nil); err != nil {
		return &apiError{"bad_command", err.Error()}
	}
	gateCmd := map[string]any{"verb": p.Verb, "args": p.Args}
	s.mu.Lock()
	held := append([]string(nil), s.state.Held...)
	s.mu.Unlock()
	gctx, c := context.WithTimeout(context.Background(), 5*time.Second)
	gr, err := s.srv.cfg.Brain.GateCheck(gctx, gate, gateCmd, held)
	c()
	if err != nil {
		return &apiError{"brain_error", err.Error()}
	}
	needConfirm := false
	var risk *float64
	reason := ""
	if gr.Verdict != nil {
		switch gr.Verdict.Action {
		case "deny":
			return &apiError{"blocked", gr.Verdict.Reason}
		case "confirm":
			needConfirm = true
			reason = gr.Verdict.Reason
			if !s.confirmations && gr.WithoutConfirmations != nil && gr.WithoutConfirmations.Action == "allow" {
				needConfirm = false
			}
		}
	}
	if gr.NeedsRiskCheck {
		dctx, dc := context.WithTimeout(context.Background(), 5*time.Second)
		ans, derr := s.srv.cfg.DeciderEngine.Decide(dctx, []decider.Question{decider.Risk(5)}, decider.Input{Text: p.Raw})
		dc()
		if derr != nil || len(ans) == 0 || ans[0].Score == nil {
			needConfirm = true
			reason = "risk check unavailable"
		} else {
			r := *ans[0].Score / 4.0
			risk = &r
			if r >= 0.6 {
				needConfirm = true
				if reason == "" {
					reason = fmt.Sprintf("risk %.2f >= 0.60", r)
				}
			}
		}
	}
	if needConfirm && !s.confirmations && gr.Closes == nil {
		needConfirm = false
	}
	if needConfirm {
		approved, e := s.askConfirm(ctx, "preview_"+randomHex(6), p.Raw, risk, reason, seq)
		if e != nil {
			return e
		}
		if !approved {
			return &apiError{"denied", "The action was not confirmed: " + reason}
		}
	}
	if !isOverlayVerb(p.Verb) && s.srv.cfg.Overlay != nil {
		if x, y, ok := actionTarget(p.Verb, p.Args, fm); ok {
			s.srv.cfg.Overlay.FlyTo(x, y)
		}
	}
	if isOverlayVerb(p.Verb) {
		if s.srv.cfg.Overlay != nil {
			s.srv.cfg.Overlay.ApplyDraw(p.Verb, overlayArgs(p.Verb, p.Args, fm))
		}
		oc, ocancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _ = s.srv.cfg.Brain.GateCommit(oc, gate, gateCmd)
		ocancel()
		return nil
	}
	cmdID := "c_" + randomHex(8)
	// Register the result channel BEFORE sending the command. A fast client can
	// answer between the websocket write and the wait setup; that answer used
	// to be dropped, producing a rare 30-second command timeout.
	ch := make(chan protocol.CommandResult, 1)
	s.mu.Lock()
	s.pendingResults[cmdID] = ch
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.pendingResults, cmdID); s.mu.Unlock() }()
	wire := protocol.WireCommand{CmdID: cmdID, Line: p.Raw, Seq: int(seq), FrameSeq: int(seq), Mode: string(md)}
	if ref := elementRefFromParsed(p); ref != nil {
		wire.Element = ref
	}
	if err := s.emit(protocol.Commands, protocol.CommandsData{Cmds: []protocol.WireCommand{wire}, FrameSeq: int(seq)}); err != nil {
		return &apiError{"client_closed", err.Error()}
	}
	res, err := s.waitForResult(ctx, cmdID, ch)
	if err != nil {
		if ctx.Err() != nil {
			return &apiError{"stopped", "stopped"}
		}
		return &apiError{"timeout", err.Error()}
	}
	if !res.OK {
		return &apiError{"command_failed", res.Error}
	}
	if resultAt != nil && res.At > *resultAt {
		*resultAt = res.At
	}
	cctx, cc := context.WithTimeout(context.Background(), 5*time.Second)
	_, _ = s.srv.cfg.Brain.GateCommit(cctx, gate, gateCmd)
	cc()
	if s.srv.cfg.Overlay != nil {
		s.srv.cfg.Overlay.ApplyDraw(p.Verb, overlayArgs(p.Verb, p.Args, fm))
	}
	return nil
}

// Act runs raw command lines through the same gate and acknowledgement path as
// a planned turn. It is the MCP eddy_act operation.
func (s *Session) Act(ctx context.Context, lines []string) ([]string, error) {
	if len(lines) == 0 {
		return nil, errors.New("need at least one command")
	}
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return nil, errors.New("session busy")
	}
	if s.lastFrameSeq == 0 {
		s.mu.Unlock()
		return nil, errors.New("need a frame and at least one command")
	}
	w, h, seq, gate := s.lastFrameW, s.lastFrameH, s.lastFrameSeq, s.gateHandle
	md := s.mode
	ctx, cancel := context.WithCancel(ctx)
	s.busy = true
	s.taskCancel = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.clearHeldInput()
		s.mu.Lock()
		s.taskCancel = nil
		s.busy = false
		s.mu.Unlock()
		_ = s.sendLabel("Listening")
	}()
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		if strings.ContainsAny(line, "\n\r") {
			return out, errors.New("invalid command batch")
		}
		cctx, cc := context.WithTimeout(context.Background(), 5*time.Second)
		p, err := s.srv.cfg.Brain.ParseLine(cctx, line, brainrpc.ParseOptions{Width: &w, Height: &h, Index: i, WindowsKeys: boolptr(true)})
		cc()
		if err != nil {
			return out, err
		}
		if p == nil || p.Rejected {
			return out, errors.New("invalid command batch")
		}
		if p.Verb == "point" {
			raw, fb, ae := s.resolveSimplePoint(ctx, 0, md, argText(p, "text"), s.currentPlanFrame(), gate, nil)
			if ae != nil {
				return out, errors.New(ae.Message)
			}
			if raw == "" {
				return out, errors.New(fb)
			}
			out = append(out, raw)
			continue
		}
		if e := s.runParsed(ctx, 0, md, p, gate, seq, nil); e != nil {
			return out, e
		}
		out = append(out, p.Raw)
	}
	return out, nil
}

func boolptr(b bool) *bool { return &b }

// ---- MCP-facing Server operations ----

func (s *Server) RunTask(ctx context.Context, text string, mode string, provider, deciderName string) (TaskRecord, error) {
	ss, err := s.singleSession()
	if err != nil {
		return TaskRecord{}, err
	}
	var mp *modes.Mode
	if mode != "" {
		m, ok := modes.Parse(mode)
		if !ok {
			return TaskRecord{}, errors.New("invalid mode")
		}
		mp = &m
	}
	t, ae := ss.startTask("model", text, mp, provider, deciderName)
	if ae != nil {
		return TaskRecord{}, errors.New(ae.Message)
	}
	return t, nil
}

func (s *Server) Observe(ctx context.Context) (ObserveResult, error) {
	ss, err := s.singleSession()
	if err != nil {
		return ObserveResult{}, err
	}
	f, ok := s.latestFrame()
	if !ok {
		return ObserveResult{}, errors.New("no screen frame")
	}
	ss.mu.Lock()
	md := ss.mode
	label := ss.status
	ss.mu.Unlock()
	return ObserveResult{JPEG: f.JPEG, Seq: f.Seq, Label: label, Mode: string(md), Tasks: s.Tasks()}, nil
}

func (s *Server) SetMode(ctx context.Context, mode string) error {
	ss, err := s.singleSession()
	if err != nil {
		return err
	}
	m, ok := modes.Parse(mode)
	if !ok {
		return errors.New("invalid mode")
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.busy {
		return errors.New("session busy")
	}
	if err := modes.ValidateAvailable(m, ss.modes, ss.driveConsent); err != nil {
		return err
	}
	ss.mode = m
	return nil
}

func (s *Server) Stop(ctx context.Context) error {
	ss, err := s.singleSession()
	if err != nil {
		return err
	}
	ss.stopCurrent("mcp stop")
	return nil
}

// StopAll stops tasks in every connected app session. The desktop GUI has an
// in-process Demo client and may also have a one-shot Rust client attached.
func (s *Server) StopAll(ctx context.Context) error {
	s.mu.Lock()
	sessions := make([]*Session, 0, len(s.sessions))
	for ss := range s.sessions {
		sessions = append(sessions, ss)
	}
	s.mu.Unlock()
	if len(sessions) == 0 {
		return errors.New("no app connected")
	}
	for _, ss := range sessions {
		ss.stopCurrent("app stop")
	}
	return nil
}

func (s *Server) Act(ctx context.Context, lines []string) ([]string, error) {
	ss, err := s.singleSession()
	if err != nil {
		return nil, err
	}
	return ss.Act(ctx, lines)
}

func (s *Server) Decide(ctx context.Context, qs []decider.Question) ([]decider.Answer, error) {
	return s.cfg.DeciderEngine.Decide(ctx, qs, decider.Input{})
}
func argInt64(p *brainrpc.Parsed, key string) (int64, bool) {
	raw, ok := p.Args[key]
	if !ok {
		return 0, false
	}
	var v int64
	if json.Unmarshal(raw, &v) != nil {
		return 0, false
	}
	return v, true
}

// activateTaskByClient handles task.activate from the app: stop whatever is
// running (the reference stops the old job), wait for its planner goroutine to
// clear the slot, then re-run the same task id with its original origin.
func (s *Session) activateTaskByClient(id int64) {
	if _, ok := s.srv.getTask(id); !ok {
		_ = s.emitError("bad_event", "unknown task")
		return
	}
	s.mu.Lock()
	busy := s.busy
	s.mu.Unlock()
	if busy {
		s.stopCurrent("task.activate")
	}
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			s.mu.Lock()
			free := !s.busy && s.currentTask == 0
			s.mu.Unlock()
			if free {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if _, ae := s.startTaskWithID(id, "", "", nil, "", ""); ae != nil {
			_ = s.emitError("bad_event", ae.Message)
		}
	}()
}

// ActivateTask asks the connected session to re-run an existing task (the
// desktop task list's Activate button). It is the local counterpart of the
// task.activate client event.
func (s *Server) ActivateTask(_ context.Context, id int64) error {
	ss, err := s.singleSession()
	if err != nil {
		return err
	}
	if _, ok := s.getTask(id); !ok {
		return errors.New("unknown task")
	}
	ss.activateTaskByClient(id)
	return nil
}
