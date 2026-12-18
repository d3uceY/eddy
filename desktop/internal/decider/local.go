// Package decider is the Go port of Eddy's typed decision contract and its
// offline heuristic backend. The heuristic is deliberately conservative: it
// only drives a confirmation, never an approval.
package decider

import (
	"context"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

type Kind string

const (
	Predicate Kind = "predicate"
	Choice    Kind = "choice"
	Score     Kind = "score"
)

type Question struct {
	Name         string   `json:"name"`
	Kind         Kind     `json:"kind"`
	Instructions string   `json:"instructions"`
	Options      []string `json:"options,omitempty"`
	Levels       *int     `json:"levels,omitempty"`
}

type Answer struct {
	Name          string             `json:"name"`
	Kind          Kind               `json:"kind"`
	Probability   *float64           `json:"probability,omitempty"`
	Choice        *string            `json:"choice,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Score         *float64           `json:"score,omitempty"`
	LatencyMS     float64            `json:"latency_ms"`
	Backend       string             `json:"backend"`
	Confidence    *float64           `json:"confidence,omitempty"`
}

// Input is everything a backend may read for one decision. Images are opaque
// to the local heuristic; remote backends can use them.
type Input struct {
	Text   string         `json:"text"`
	Images [][]byte       `json:"-"`
	State  map[string]any `json:"state,omitempty"`
}

type Decider interface {
	Name() string
	Decide(ctx context.Context, questions []Question, in Input) ([]Answer, error)
}

// Standard question builders: wording stays identical to decide/base.py.
func AddressedToAgent() Question {
	return Question{Name: "addressed_to_agent", Kind: Predicate, Instructions: "Is this transcript chunk a request or instruction addressed to the computer assistant (as opposed to background talk, a phone call, or the user talking to someone else)?"}
}

func Target(options []string) Question {
	return Question{Name: "target", Kind: Choice, Instructions: "The user referred to something on screen (for example 'this' or 'that'). Which candidate element do they most likely mean?", Options: options}
}

func StepDone() Question {
	return Question{Name: "step_done", Kind: Predicate, Instructions: "Looking at the latest screenshot, has the expected effect described in the text happened?"}
}

func Risk(levels int) Question {
	if levels == 0 {
		levels = 5
	}
	l := levels
	return Question{Name: "risk", Kind: Score, Instructions: "Is executing this computer action right now irreversible and high-risk? High only for: sending a message, email or post (pressing Send, or Return in a message box), deleting files or data, purchases and payments, entering a password or other credentials. Everything else is low, even when it changes something: opening, navigating, scrolling, typing into ordinary fields, editing a draft, saving, closing or quitting an app, dragging, copying, pasting.", Levels: &l}
}

func NeedsReplan() Question {
	return Question{Name: "needs_replan", Kind: Predicate, Instructions: "Given the latest screenshot and the plan in the text, is the plan stale (the screen changed in a way that makes the remaining steps wrong, e.g. a dialog, error, login wall or a different app appeared)?"}
}

// ---- local heuristic: a direct port of decide/local.py ----

var lookalikes = map[rune]rune{
	'а': 'a', 'в': 'b', 'е': 'e', 'ё': 'e', 'з': '3', 'і': 'i', 'ї': 'i', 'ј': 'j', 'к': 'k', 'м': 'm', 'н': 'h', 'о': 'o', 'р': 'p', 'с': 'c', 'т': 't', 'у': 'y', 'х': 'x', 'ѕ': 's', 'ԁ': 'd', 'ԛ': 'q', 'ԝ': 'w', 'һ': 'h', 'ӏ': 'l',
	'α': 'a', 'β': 'b', 'ε': 'e', 'η': 'n', 'ι': 'i', 'κ': 'k', 'ν': 'v', 'ο': 'o', 'ρ': 'p', 'τ': 't', 'υ': 'u', 'χ': 'x', 'ϲ': 'c', 'ϳ': 'j',
}
var folder = cases.Fold()

func normalize(text string) string {
	t := norm.NFKC.String(text)
	t = invisibleRE.ReplaceAllString(t, "")
	return folder.String(t)
}

func stripMarks(text string) string {
	t := norm.NFD.String(text)
	var b strings.Builder
	for _, r := range t {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return norm.NFC.String(b.String())
}

func translateLookalikes(text string) string {
	var b strings.Builder
	for _, r := range text {
		if v, ok := lookalikes[r]; ok {
			r = v
		}
		b.WriteRune(r)
	}
	return b.String()
}

func matchesRisky(text string) bool {
	plain := strings.ReplaceAll(text, "암호화", "     ") // Python lookahead: 암호(?!화)
	return riskyRE.MatchString(text) || riskyI18nRE.MatchString(text) || riskyPlainRE.MatchString(plain)
}

// Risky reports whether text contains a risk word in any of the four readings
// (normalized, marks removed, and both with Cyrillic/Greek lookalikes folded).
func Risky(text string) bool {
	n := strings.ReplaceAll(normalize(text), "_", " ")
	for _, t := range []string{n, stripMarks(markedSafeRE.ReplaceAllString(n, " "))} {
		if matchesRisky(t) || matchesRisky(translateLookalikes(t)) {
			return true
		}
	}
	return false
}

func Imperative(text string) bool {
	return imperativeRE.MatchString(text) || imperativeI18nRE.MatchString(text) ||
		imperativePlainRE.MatchString(text)
}

// RiskLevel is 0 .. levels-1. Risk words win over mild words.
func RiskLevel(text string, levels int) float64 {
	if levels < 2 {
		levels = 5
	}
	top := levels - 1
	if Risky(text) {
		return float64(top)
	}
	if mildRE.MatchString(text) {
		v := top / 2
		if v < 1 {
			v = 1
		}
		return float64(v)
	}
	return 0
}

type Local struct{}

func (Local) Name() string { return "local" }

func (Local) Decide(ctx context.Context, qs []Question, in Input) ([]Answer, error) {
	start := time.Now()
	out := make([]Answer, 0, len(qs))
	for _, q := range qs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a := Answer{Name: q.Name, Kind: q.Kind, Backend: "local"}
		switch q.Kind {
		case Predicate:
			p := 0.5
			if q.Name == "addressed_to_agent" {
				if Imperative(in.Text) {
					p = 0.85
				} else {
					p = 0.3
				}
			}
			if q.Name == "needs_replan" {
				p = 0.1
			}
			a.Probability = &p
		case Choice:
			opts := q.Options
			probs := map[string]float64{}
			if len(opts) > 0 {
				have := map[string]struct{}{}
				for _, w := range wordRE.FindAllString(strings.ToLower(in.Text), -1) {
					have[w] = struct{}{}
				}
				scores := make([]float64, len(opts))
				total := 0.0
				for i, o := range opts {
					n := 0
					seen := map[string]struct{}{}
					for _, w := range wordRE.FindAllString(strings.ToLower(o), -1) {
						if _, dup := seen[w]; dup {
							continue
						}
						seen[w] = struct{}{}
						if _, ok := have[w]; ok {
							n++
						}
					}
					scores[i] = float64(n) + 0.01
					total += scores[i]
				}
				if total == 0 {
					total = 1
				}
				for i, o := range opts {
					probs[o] = scores[i] / total
				}
				best := ""
				bestP := -1.0
				for _, o := range opts {
					if probs[o] > bestP {
						bestP = probs[o]
						best = o
					}
				}
				a.Choice = &best
			}
			a.Probabilities = probs
		default: // score, including an unset kind, like the Python else branch
			levels := 5
			if q.Levels != nil {
				levels = *q.Levels
			}
			s := RiskLevel(in.Text, levels)
			a.Score = &s
		}
		a.LatencyMS = float64(time.Since(start).Microseconds()) / 1000
		out = append(out, a)
	}
	return out, nil
}

// Registry resolves a decider spec. Only the offline backend is registered in
// phase 1; adding a hosted backend is an additive Register call.
type Registry struct{ backends map[string]Decider }

func NewRegistry() *Registry                        { return &Registry{backends: map[string]Decider{"local": Local{}}} }
func (r *Registry) Register(spec string, d Decider) { r.backends[spec] = d }
func (r *Registry) Resolve(spec string) (Decider, bool) {
	if spec == "" {
		spec = "local"
	}
	d, ok := r.backends[spec]
	return d, ok
}
