// Package modes owns the input-mode policy that used to be split between
// Swift, Python and the Rust client. Mode names and error strings match the
// reference implementations.
package modes

import (
	"errors"
	"fmt"
	"strings"
)

type Mode string

const (
	DryRun     Mode = "dry-run"
	Background Mode = "background"
	Drive      Mode = "drive"
	Guide      Mode = "guide"
)

var All = []Mode{DryRun, Background, Drive, Guide}

func IsValid(m Mode) bool { return m == DryRun || m == Background || m == Drive || m == Guide }

func Parse(s string) (Mode, bool) { m := Mode(s); return m, IsValid(m) }

// Default is the safe default used before a client chooses.
func Default() Mode { return DryRun }

// Reported returns the client's modes list in the protocol's canonical order:
// dry-run is always available, followed by the selected mode when different.
func Reported(selected Mode) []Mode {
	out := []Mode{DryRun}
	if selected != DryRun {
		out = append(out, selected)
	}
	return out
}

// Effective applies the two rules from BrainLaunch.effectiveMode: a scripted
// provider (fake:*) can only dry-run or guide, and Drive needs consent.
func Effective(requested Mode, provider string, driveConsent bool) Mode {
	if strings.HasPrefix(strings.ToLower(provider), "fake:") {
		if requested == Guide {
			return Guide
		}
		return DryRun
	}
	if requested == Drive && !driveConsent {
		return Background
	}
	if !IsValid(requested) {
		return DryRun
	}
	return requested
}

// Check mirrors eddy-client-core's check_mode(): it validates a command's
// mode, then the session's safety rule. Err.Error() is the wire bad_command
// text (or the recoverable no_target_app code).
func Check(session Mode, cmdMode *Mode, driveConsent, bound bool) error {
	if cmdMode != nil && *cmdMode != session {
		return fmt.Errorf("bad_command: mode %s in a %s session", *cmdMode, session)
	}
	switch session {
	case DryRun:
		return nil
	case Guide:
		return errors.New("bad_command: guide mode never acts")
	case Background:
		if !bound {
			return errors.New("no_target_app")
		}
		return nil
	case Drive:
		if !driveConsent {
			return errors.New("bad_command: drive needs consent")
		}
		return nil
	default:
		return errors.New("bad_command: unknown mode")
	}
}

// ValidateAvailable mirrors Session.validate_mode: the mode must be in the
// modes the client advertised, and drive needs the owner's consent.
func ValidateAvailable(mode Mode, offered []Mode, driveConsent bool) error {
	if !IsValid(mode) || !contains(offered, mode) {
		return errors.New("mode unavailable on this client")
	}
	if mode == Drive && !driveConsent {
		return errors.New("drive requires explicit app consent")
	}
	return nil
}

func contains(xs []Mode, x Mode) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// GuideVerbs is the allow-list from commands.py. Everything not here is
// refused in Guide even if a future brain forgets to check.
var GuideVerbs = func() map[string]bool {
	m := map[string]bool{}
	for _, v := range []string{"say", "done", "note", "task", "wait", "inspect", "point_at", "el_point"} {
		m[v] = true
	}
	for _, v := range []string{"box", "highlight", "circle", "ellipse", "line", "arrow", "stroke", "step", "label", "card", "text", "pen", "marker", "erase", "answer", "clear"} {
		m[v] = true
	}
	for _, v := range []string{"box", "highlight", "circle", "ellipse", "arrow", "step", "label", "card", "answer"} {
		m["el_"+v] = true
	}
	return m
}()

// DrawAliases maps raw model spellings to the canonical verb the parser emits.
var DrawAliases = map[string]string{
	"rect": "box", "rectangle": "box", "oval": "ellipse", "polyline": "stroke",
	"highlighter": "marker", "badge": "step", "eraser": "erase", "callout": "card",
}

// GuideAllows says whether a canonical command verb may run in Guide.
// Raw draw aliases are accepted by the parser, so they are accepted here too.
func GuideAllows(verb string) bool {
	verb = strings.ToLower(strings.TrimSpace(verb))
	if a, ok := DrawAliases[verb]; ok {
		verb = a
	}
	return GuideVerbs[verb]
}

// GuideAllowsRaw is the defensive check on a raw line ("box 1 2 3 4 ..."):
// it applies aliases, but never trusts that the caller parsed the line.
func GuideAllowsRaw(line string) bool {
	f := strings.Fields(strings.TrimSpace(line))
	if len(f) == 0 {
		return false
	}
	i := 0
	if strings.EqualFold(f[0], "ink") {
		i = 1
	}
	if len(f) <= i {
		return false
	}
	v := strings.ToLower(f[i])
	if a, ok := DrawAliases[v]; ok {
		v = a
	}
	return GuideVerbs[v]
}

// IsMutating mirrors commands.MUTATING: the lines the reference's repeat
// guard counts. Wait, move, drawing, say and open-link checks are excluded.
func IsMutating(verb string) bool {
	switch verb {
	case "click", "double", "drag", "type", "press", "hold", "scroll", "open", "copy", "el_press", "el_type", "el_focus":
		return true
	}
	return false
}
