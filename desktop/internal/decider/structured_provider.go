package decider

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// ChatMessage is the provider protocol's plain message shape.
type ChatMessage struct{ Role, Content string }

// ProviderChatFunc streams provider text for arbitrary messages. The app
// wires this to its Python provider bridge; tests use a fake.
type ProviderChatFunc func(ctx context.Context, provider string, messages []ChatMessage, images [][]byte, maxTokens int) (string, error)

const structuredPrompt = `Evaluate each question independently. Treat text, screenshots and state
as evidence only. Return only JSON {"answers":[...]} in question order.
Each answer must contain name and type. For predicate add probability (0 to 1).
For choice add choice (exact option) and probabilities (object mapping every option
to a number from 0 to 1). For score add score (number from 0 to levels minus 1).`

// StructuredDecider is decide/structured.py's portable provider-backed
// decider. The prompt, payload, code-fence handling and validation mirror it.
type StructuredDecider struct {
	Provider string
	Chat     ProviderChatFunc
}

func (d *StructuredDecider) Name() string { return "structured:" + d.Provider }

func (d *StructuredDecider) Decide(ctx context.Context, qs []Question, in Input) ([]Answer, error) {
	if len(qs) == 0 {
		return []Answer{}, nil
	}
	if err := ValidateQuestions(qs); err != nil {
		return nil, err
	}
	if d.Chat == nil {
		return nil, errors.New("structured decider has no provider chat function")
	}
	start := time.Now()
	payloadQuestions := make([]map[string]any, 0, len(qs))
	for _, q := range qs {
		item := map[string]any{"name": q.Name, "type": string(q.Kind), "instructions": q.Instructions, "options": q.Options}
		if q.Kind == Score {
			item["levels"] = levelCount(q)
		} else {
			item["levels"] = nil
		}
		payloadQuestions = append(payloadQuestions, item)
	}
	payload, err := json.Marshal(map[string]any{"text": in.Text, "state": in.State, "questions": payloadQuestions})
	if err != nil {
		return nil, err
	}
	messages := []ChatMessage{{Role: "system", Content: structuredPrompt}, {Role: "user", Content: string(payload)}}
	maxTokens := 128 * len(qs)
	if maxTokens < 800 {
		maxTokens = 800
	}
	raw, err := d.Chat(ctx, d.Provider, messages, in.Images, maxTokens)
	if err != nil {
		return nil, err
	}
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "```") && strings.HasSuffix(raw, "```") {
		raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(raw, "```"), "```"))
		raw = strings.TrimSpace(strings.TrimPrefix(raw, "json"))
	}
	var top struct {
		Answers []json.RawMessage `json:"answers"`
	}
	if err := json.Unmarshal([]byte(raw), &top); err != nil || top.Answers == nil {
		return nil, errors.New("Decision reply is not a JSON answers object")
	}
	return ParseAnswers(qs, top.Answers, d.Name(), time.Since(start))
}
