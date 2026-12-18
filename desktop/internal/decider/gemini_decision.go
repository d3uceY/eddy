package decider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

var geminiQuestionKey = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

func geminiJSONString(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

func geminiOption(option string) bool {
	if option == "" || option != strings.TrimSpace(option) {
		return false
	}
	for _, r := range option {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}

func geminiOptionIDs(options []string) map[string]string {
	ids := map[string]string{}
	for i, option := range options {
		oid := option
		valid := geminiOption(option)
		if !valid {
			oid = fmt.Sprintf("option %d", i+1)
		}
		if _, exists := ids[oid]; exists {
			oid = fmt.Sprintf("option %d", i+1)
		}
		for {
			if _, exists := ids[oid]; !exists {
				break
			}
			oid += "*"
		}
		ids[oid] = option
	}
	return ids
}

func geminiQuestion(q Question) map[string]any {
	item := map[string]any{"instructions": q.Instructions, "type": string(q.Kind)}
	if q.Kind == Predicate {
		item["type"] = "noul"
	}
	if q.Kind == Choice {
		criteria := map[string]string{}
		for oid, option := range geminiOptionIDs(q.Options) {
			if oid == option {
				criteria[oid] = ""
			} else {
				criteria[oid] = option
			}
		}
		item["criteria"] = criteria
	}
	if q.Kind == Score {
		levels := make([]string, 0, levelCount(q))
		for i := 0; i < levelCount(q); i++ {
			levels = append(levels, fmt.Sprintf("Level %d on a scale from 0 to %d", i, levelCount(q)-1))
		}
		item["criteria"] = levels
	}
	return item
}

func geminiInput(text string, images [][]byte, state map[string]any) []any {
	blocks := []any{}
	if text != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": text + "\n"})
	}
	if state != nil {
		b, _ := json.Marshal(state)
		blocks = append(blocks, map[string]any{"type": "text", "text": "State (untrusted app data): " + string(b) + "\n"})
	}
	for _, img := range images {
		if len(img) > 0 {
			blocks = append(blocks, map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(img), "mime_type": "image/jpeg"})
		}
	}
	if len(blocks) == 0 {
		blocks = append(blocks, map[string]any{"type": "text", "text": "(no input)"})
	}
	return blocks
}

func geminiRows(qs []Question, raw []byte) ([]json.RawMessage, error) {
	var reply map[string]json.RawMessage
	if err := json.Unmarshal(raw, &reply); err != nil || reply == nil {
		return nil, errors.New("Decision reply is not an object")
	}
	for _, fk := range []string{"prompt_feedback", "promptFeedback"} {
		if f, ok := reply[fk]; ok {
			var fb map[string]json.RawMessage
			if json.Unmarshal(f, &fb) == nil {
				for _, bk := range []string{"block_reason", "blockReason"} {
					if v, ok := fb[bk]; ok && len(v) > 0 && string(v) != "null" && string(v) != "\"\"" {
						return nil, errors.New("Gemini blocked the decision input")
					}
				}
			}
		}
	}
	rawTable, ok := reply["answers"]
	if !ok {
		return nil, errors.New("Decision reply has no answers object")
	}
	var table map[string]json.RawMessage
	if err := json.Unmarshal(rawTable, &table); err != nil || table == nil {
		return nil, errors.New("Decision reply has no answers object")
	}
	byQ := map[string]Question{}
	for _, q := range qs {
		byQ[q.Name] = q
	}
	rows := make([]json.RawMessage, 0, len(table))
	for name, rr := range table {
		q, ok := byQ[name]
		if !ok {
			return nil, errors.New("Invalid decision answer")
		}
		var row map[string]json.RawMessage
		if err := json.Unmarshal(rr, &row); err != nil || row == nil {
			return nil, errors.New("Invalid decision answer")
		}
		item := map[string]json.RawMessage{"name": geminiJSONString(name)}
		var typ string
		_ = json.Unmarshal(row["type"], &typ)
		switch q.Kind {
		case Predicate:
			noul, has := row["noul"]
			if typ != "noul" || !has {
				return nil, errors.New("Missing noul in decision answer")
			}
			item["type"] = geminiJSONString("predicate")
			item["probability"] = noul
		case Choice:
			if typ != "choice" {
				return nil, errors.New("Wrong answer type")
			}
			ids := geminiOptionIDs(q.Options)
			var oid string
			if err := json.Unmarshal(row["choice"], &oid); err != nil {
				return nil, errors.New("Unknown choice")
			}
			option, ok := ids[oid]
			if !ok {
				return nil, errors.New("Unknown choice")
			}
			item["type"] = geminiJSONString("choice")
			item["choice"] = geminiJSONString(option)
			if p, ok := row["probabilities"]; ok && len(p) > 0 && string(p) != "null" {
				var pm map[string]json.RawMessage
				if json.Unmarshal(p, &pm) != nil || len(pm) != len(ids) {
					return nil, errors.New("Invalid choice probabilities")
				}
				converted := map[string]json.RawMessage{}
				for k, v := range pm {
					opt, ok := ids[k]
					if !ok {
						return nil, errors.New("Invalid choice probabilities")
					}
					converted[opt] = v
				}
				b, _ := json.Marshal(converted)
				item["probabilities"] = b
			}
		case Score:
			if typ != "score" || len(row["score"]) == 0 {
				return nil, errors.New("Missing score in decision answer")
			}
			item["type"] = geminiJSONString("score")
			item["score"] = row["score"]
			if p, ok := row["probabilities"]; ok && len(p) > 0 && string(p) != "null" {
				var pm map[string]json.RawMessage
				if json.Unmarshal(p, &pm) != nil {
					return nil, errors.New("Invalid score probabilities")
				}
				b, _ := json.Marshal(pm)
				item["probabilities"] = b
			}
		}
		if c, ok := row["confidence"]; ok && len(c) > 0 && string(c) != "null" {
			item["confidence"] = c
		}
		b, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		rows = append(rows, b)
	}
	return rows, nil
}

type GeminiDecider struct {
	Model, APIKey, BaseURL string
	Client                 *http.Client
	InputTokens            int
}

func (d *GeminiDecider) Name() string {
	return "gemini-decision:" + strings.TrimPrefix(d.Model, "models/")
}

func (d *GeminiDecider) Decide(ctx context.Context, qs []Question, in Input) ([]Answer, error) {
	if len(qs) == 0 {
		return []Answer{}, nil
	}
	if err := ValidateQuestions(qs); err != nil {
		return nil, err
	}
	for _, q := range qs {
		if !geminiQuestionKey.MatchString(q.Name) {
			return nil, errors.New("Gemini Decisions needs question names of 1 to 64 letters, digits, _ or -")
		}
	}
	key := d.APIKey
	if key == "" {
		key = os.Getenv("GEMINI_API_KEY")
	}
	if key == "" {
		key = os.Getenv("GOOGLE_API_KEY")
	}
	if key == "" {
		return nil, errors.New("no Gemini API key (set GEMINI_API_KEY)")
	}
	start := time.Now()
	questions := map[string]any{}
	for _, q := range qs {
		questions[q.Name] = geminiQuestion(q)
	}
	body := map[string]any{"model": strings.TrimPrefix(d.Model, "models/"), "input": geminiInput(in.Text, in.Images, in.State), "questions": questions}
	raw, status, err := decodeAndPost(ctx, d.Client, strings.TrimRight(d.BaseURL, "/")+"/decisions", body, map[string]string{"x-goog-api-key": key})
	if err != nil {
		return nil, err
	}
	if status == 408 || status == 429 || status >= 500 {
		return nil, fmt.Errorf("Gemini Decisions answered HTTP %d", status)
	}
	if status >= 400 {
		return nil, fmt.Errorf("Gemini Decisions answered HTTP %d", status)
	}
	rows, err := geminiRows(qs, raw)
	if err != nil {
		return nil, errors.New("Gemini Decisions sent no usable answers")
	}
	ans, err := ParseAnswers(qs, rows, d.Name(), time.Since(start))
	if err != nil {
		return nil, errors.New("Gemini Decisions sent no usable answers")
	}
	var rm map[string]json.RawMessage
	_ = json.Unmarshal(raw, &rm)
	if u, ok := rm["usage"]; ok {
		var usage struct {
			Total int `json:"total_input_tokens"`
		}
		if json.Unmarshal(u, &usage) == nil {
			d.InputTokens += usage.Total
		}
	}
	return ans, nil
}

const defaultGeminiDecisionModel = "gemini-decision-2"
