package decider

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestStructuredDeciderBuildsPromptAndParsesFencedAnswers(t *testing.T) {
	var gotProvider string
	var gotMsgs []ChatMessage
	var gotMax int
	d := &StructuredDecider{Provider: "openai:fake", Chat: func(ctx context.Context, provider string, msgs []ChatMessage, images [][]byte, maxTokens int) (string, error) {
		gotProvider, gotMsgs, gotMax = provider, msgs, maxTokens
		return "```json\n" + `{"answers":[{"name":"step_done","type":"predicate","probability":0.7},{"name":"target","type":"choice","choice":"b","probabilities":{"a":0.3,"b":0.7}},{"name":"risk","type":"score","score":1}]}` + "\n```", nil
	}}
	qs := []Question{StepDone(), Target([]string{"a", "b"}), Risk(3)}
	ans, err := d.Decide(context.Background(), qs, Input{Text: "evidence text", State: map[string]any{"k": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	if gotProvider != "openai:fake" || len(gotMsgs) != 2 || gotMsgs[0].Role != "system" {
		t.Fatalf("chat call: %q %+v", gotProvider, gotMsgs)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(gotMsgs[1].Content), &payload); err != nil {
		t.Fatalf("payload not JSON: %v", err)
	}
	if payload["text"] != "evidence text" || len(payload["questions"].([]any)) != 3 {
		t.Fatalf("payload: %+v", payload)
	}
	if gotMax < 800 {
		t.Fatalf("max tokens: %d", gotMax)
	}
	if ans[0].Probability == nil || *ans[0].Probability != 0.7 || *ans[1].Choice != "b" || *ans[2].Score != 1 {
		t.Fatalf("answers: %+v", ans)
	}
	if ans[0].Backend != "structured:openai:fake" {
		t.Fatalf("backend: %s", ans[0].Backend)
	}
}

func TestStructuredDeciderRejectsInvalidReplies(t *testing.T) {
	d := &StructuredDecider{Provider: "p", Chat: func(ctx context.Context, provider string, msgs []ChatMessage, images [][]byte, maxTokens int) (string, error) {
		return "not JSON", nil
	}}
	if _, err := d.Decide(context.Background(), []Question{StepDone()}, Input{}); err == nil {
		t.Fatal("non-JSON accepted")
	}
	d.Chat = func(ctx context.Context, provider string, msgs []ChatMessage, images [][]byte, maxTokens int) (string, error) {
		return `{"answers":[{"name":"target","type":"choice","choice":"zzz"}]}`, nil
	}
	if _, err := d.Decide(context.Background(), []Question{Target([]string{"a", "b"})}, Input{}); err == nil || !strings.Contains(err.Error(), "Unknown choice") {
		t.Fatalf("unknown choice: %v", err)
	}
}
