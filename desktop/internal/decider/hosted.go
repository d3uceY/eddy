package decider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

// ValidateQuestions mirrors decide/structured.py validate(): duplicate names,
// missing options and out-of-range score levels are request errors, never a
// silent default.
func ValidateQuestions(qs []Question) error {
	seen := map[string]bool{}
	for _, q := range qs {
		if q.Name == "" || (q.Kind != Predicate && q.Kind != Choice && q.Kind != Score) {
			return errors.New("Invalid question")
		}
		if seen[q.Name] {
			return errors.New("Duplicate question name")
		}
		seen[q.Name] = true
		if q.Kind == Choice {
			if len(q.Options) < 2 {
				return errors.New("Provide at least two distinct options")
			}
			unique := map[string]bool{}
			for _, o := range q.Options {
				if unique[o] {
					return errors.New("Provide at least two distinct options")
				}
				unique[o] = true
			}
		}
		if q.Kind == Score && q.Levels != nil && (*q.Levels < 2 || *q.Levels > 10) {
			return errors.New("Provide 2 to 10 score levels")
		}
	}
	return nil
}

func levelCount(q Question) int {
	if q.Levels == nil {
		return 5
	}
	return *q.Levels
}

func numberValue(raw json.RawMessage, maximum float64) (float64, error) {
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, errors.New("Invalid decision value")
	}
	if f < 0 || f > maximum {
		return 0, errors.New("Invalid decision value")
	}
	return f, nil
}

func rawPresent(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) != 0 && !bytes.Equal(t, []byte("null"))
}

// ParseAnswers validates the structured answers object shared by hosted
// deciders. Rows is the decoded "answers" array; answers are returned in
// question order with the backend's latency stamped.
func ParseAnswers(qs []Question, rows []json.RawMessage, backend string, elapsed time.Duration) ([]Answer, error) {
	if len(rows) != len(qs) {
		return nil, errors.New("Incomplete or duplicate decision answers")
	}
	byName := map[string]map[string]json.RawMessage{}
	for _, raw := range rows {
		var row map[string]json.RawMessage
		if err := json.Unmarshal(raw, &row); err != nil {
			return nil, errors.New("Invalid decision answer")
		}
		var name string
		if err := json.Unmarshal(row["name"], &name); err != nil {
			return nil, errors.New("Invalid decision answer")
		}
		if _, dup := byName[name]; dup {
			return nil, errors.New("Incomplete or duplicate decision answers")
		}
		byName[name] = row
	}
	if len(byName) != len(qs) {
		return nil, errors.New("Incomplete or duplicate decision answers")
	}
	ms := float64(elapsed.Microseconds()) / 1000
	out := make([]Answer, 0, len(qs))
	for _, q := range qs {
		row, ok := byName[q.Name]
		if !ok {
			return nil, errors.New("Incomplete or duplicate decision answers")
		}
		if rawType, ok := row["type"]; ok && rawPresent(rawType) {
			var t string
			if err := json.Unmarshal(rawType, &t); err != nil || t != string(q.Kind) {
				return nil, fmt.Errorf("Refusal or wrong type for %s", q.Name)
			}
		}
		a := Answer{Name: q.Name, Kind: q.Kind, Backend: backend, LatencyMS: ms}
		switch q.Kind {
		case Predicate:
			raw, ok := row["probability"]
			if !ok {
				return nil, errors.New("Missing probability in decision answer")
			}
			v, err := numberValue(raw, 1)
			if err != nil {
				return nil, err
			}
			a.Probability = &v
		case Choice:
			raw, ok := row["choice"]
			if !ok {
				return nil, errors.New("Missing choice in decision answer")
			}
			var c string
			if err := json.Unmarshal(raw, &c); err != nil {
				return nil, errors.New("Unknown choice")
			}
			valid := false
			for _, o := range q.Options {
				if o == c {
					valid = true
				}
			}
			if !valid {
				return nil, errors.New("Unknown choice")
			}
			a.Choice = &c
		case Score:
			raw, ok := row["score"]
			if !ok {
				return nil, errors.New("Missing score in decision answer")
			}
			v, err := numberValue(raw, float64(levelCount(q)-1))
			if err != nil {
				return nil, err
			}
			a.Score = &v
		}
		if raw, ok := row["probabilities"]; ok && rawPresent(raw) {
			probs, err := decodeProbabilities(raw)
			if err != nil {
				return nil, err
			}
			if q.Kind == Choice {
				if len(probs) != len(q.Options) {
					return nil, errors.New("Invalid choice probabilities")
				}
				for _, o := range q.Options {
					if _, ok := probs[o]; !ok {
						return nil, errors.New("Invalid choice probabilities")
					}
				}
				for k, v := range probs {
					if v < 0 || v > 1 || math.IsNaN(v) {
						return nil, errors.New("Invalid decision value")
					}
					probs[k] = v
				}
			}
			a.Probabilities = probs
		}
		if raw, ok := row["confidence"]; ok && rawPresent(raw) {
			v, err := numberValue(raw, 1)
			if err != nil {
				return nil, err
			}
			a.Confidence = &v
		}
		out = append(out, a)
	}
	return out, nil
}

func decodeProbabilities(raw json.RawMessage) (map[string]float64, error) {
	out := map[string]float64{}
	if err := json.Unmarshal(raw, &out); err == nil {
		for _, v := range out {
			if v < 0 || v > 1 || math.IsNaN(v) {
				return nil, errors.New("Invalid decision value")
			}
		}
		return out, nil
	}
	var list []struct {
		Value       string  `json:"value"`
		Probability float64 `json:"probability"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, errors.New("Invalid probabilities")
	}
	for _, p := range list {
		if p.Value == "" || p.Probability < 0 || p.Probability > 1 {
			return nil, errors.New("Invalid probabilities")
		}
		out[p.Value] = p.Probability
	}
	return out, nil
}

func decisionQuestion(q Question) map[string]any {
	m := map[string]any{"name": q.Name, "type": string(q.Kind), "instructions": q.Instructions}
	if q.Kind == Choice {
		cs := make([]map[string]string, 0, len(q.Options))
		for _, o := range q.Options {
			cs = append(cs, map[string]string{"value": o})
		}
		m["choices"] = cs
	}
	if q.Kind == Score {
		ls := make([]map[string]string, 0, levelCount(q))
		for i := 0; i < levelCount(q); i++ {
			ls = append(ls, map[string]string{"label": fmt.Sprint(i), "description": fmt.Sprintf("Level %d on a scale from 0 to %d", i, levelCount(q)-1)})
		}
		m["levels"] = ls
	}
	return m
}

// OpenAIDecisions is the Decisions API adapter from decide/openai_decisions.py.
// Model is fixed to the endpoint's gpt-6-luna model, as in the reference.
type OpenAIDecisions struct {
	Model   string
	APIKey  string
	BaseURL string
	Client  *http.Client
}

func (d *OpenAIDecisions) Name() string { return "openai:" + d.Model }

func (d *OpenAIDecisions) Decide(ctx context.Context, qs []Question, in Input) ([]Answer, error) {
	if len(qs) == 0 {
		return []Answer{}, nil
	}
	if err := ValidateQuestions(qs); err != nil {
		return nil, err
	}
	start := time.Now()
	parts := []any{}
	if in.Text != "" {
		parts = append(parts, map[string]any{"type": "input_text", "text": in.Text})
	}
	if in.State != nil {
		parts = append(parts, map[string]any{"type": "input_json", "data": in.State})
	}
	for _, img := range in.Images {
		if len(img) > 0 {
			parts = append(parts, map[string]any{"type": "input_image", "image_url": "data:image/jpeg;base64," + b64(img)})
		}
	}
	questions := make([]map[string]any, 0, len(qs))
	for _, q := range qs {
		questions = append(questions, decisionQuestion(q))
	}
	body := map[string]any{
		"model":     d.Model,
		"input":     []map[string]any{{"role": "user", "content": parts}},
		"questions": questions,
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	if d.APIKey == "" {
		return nil, errors.New("no OpenAI API key for the Decisions backend")
	}
	base := strings.TrimRight(d.BaseURL, "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/decisions", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+d.APIKey)
	req.Header.Set("Content-Type", "application/json")
	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("OpenAI Decisions HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Answers []json.RawMessage `json:"answers"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Answers == nil {
		return nil, errors.New("Decision reply is not a JSON answers object")
	}
	return ParseAnswers(qs, parsed.Answers, d.Name(), time.Since(start))
}

// FromSpec resolves the decider strings Eddy supports. local is the
// default; openai[:gpt-6-luna] is the hosted Decisions API. Other backends
// remain explicit unimplemented errors rather than silently changing safety.
func FromSpec(spec, openAIKey, baseURL string) (Decider, error) {
	return FromSpecWithEnv(spec, SpecEnv{Keys: map[string]string{"openai": openAIKey}, Bases: map[string]string{"openai": baseURL}})
}

// FromSpecWithEnv resolves local, OpenAI Decisions, structured, TypeSafe Jev
// and Nemotron decider specs. Unknown/unported backends are explicit errors.
func FromSpecWithEnv(spec string, env SpecEnv) (Decider, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		spec = "local"
	}
	kind, rest, _ := strings.Cut(spec, ":")
	switch kind {
	case "local", "heuristic", "none":
		return Local{}, nil
	case "openai", "openai-decisions", "decisions":
		if rest == "" {
			rest = "gpt-6-luna"
		}
		if rest != "gpt-6-luna" {
			return nil, errors.New("Decisions requires gpt-6-luna")
		}
		base := env.base("openai", "https://api.openai.com/v1")
		return &OpenAIDecisions{Model: rest, APIKey: env.key("openai"), BaseURL: base}, nil
	case "jev", "typesafe":
		model := rest
		if model == "" {
			model = "jev-latest"
		}
		if strings.HasPrefix(model, "openrouter:") {
			model = strings.TrimPrefix(model, "openrouter:")
			base := env.base("openrouter", "https://openrouter.ai/api/v1")
			return &JevDecider{Model: model, APIKey: env.key("openrouter"), BaseURL: base, OpenRouter: true}, nil
		}
		base := env.base("typesafe", "https://api.typesafe.ai/v1")
		return &JevDecider{Model: model, APIKey: env.key("typesafe"), BaseURL: base}, nil
	case "nemotron":
		model := rest
		if model == "" {
			model = defaultNemotronModel
		}
		base := env.base("nemotron", "http://127.0.0.1:8000/v1")
		return &NemotronDecider{Model: model, BaseURL: base}, nil
	case "gemini-decision", "gemini":
		model := strings.TrimPrefix(rest, "models/")
		if model == "" {
			model = defaultGeminiDecisionModel
		}
		if model != "gemini-decision-2" && model != "gemini-decision-1" {
			return nil, fmt.Errorf("gemini-decision needs one of gemini-decision-2, gemini-decision-1")
		}
		base := env.base("gemini", "https://generativelanguage.googleapis.com/v1beta")
		return &GeminiDecider{Model: model, APIKey: env.key("gemini"), BaseURL: base}, nil
	default:
		return nil, fmt.Errorf("decider %q is not ported to the Go brain yet", spec)
	}
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
