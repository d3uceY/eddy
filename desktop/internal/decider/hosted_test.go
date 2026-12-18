package decider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAIDecisionsParsesStructuredAnswers(t *testing.T) {
	var gotAuth, gotModel string
	var gotQuestions int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/decisions" {
			t.Errorf("path %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotModel, _ = body["model"].(string)
		gotQuestions = len(body["questions"].([]any))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"answers":[{"name":"step_done","type":"predicate","probability":0.8},{"name":"target","type":"choice","choice":"b","probabilities":{"a":0.2,"b":0.8},"confidence":0.7},{"name":"risk","type":"score","score":2,"probabilities":{"0":0.1,"1":0.2,"2":0.7}}]}`))
	}))
	defer srv.Close()
	qs := []Question{StepDone(), Target([]string{"a", "b"}), Risk(3)}
	d := &OpenAIDecisions{Model: "gpt-6-luna", APIKey: "test-key", BaseURL: srv.URL}
	ans, err := d.Decide(context.Background(), qs, Input{Text: "hello", Images: [][]byte{{1, 2, 3}}})
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer test-key" || gotModel != "gpt-6-luna" || gotQuestions != 3 {
		t.Fatalf("request: %q %q %d", gotAuth, gotModel, gotQuestions)
	}
	if ans[0].Probability == nil || *ans[0].Probability != 0.8 || ans[1].Choice == nil || *ans[1].Choice != "b" {
		t.Fatalf("answers: %+v", ans)
	}
	if ans[1].Confidence == nil || *ans[1].Confidence != 0.7 || ans[1].Probabilities["b"] != 0.8 {
		t.Fatalf("choice extras: %+v", ans[1])
	}
	if ans[2].Score == nil || *ans[2].Score != 2 || ans[2].Backend != "openai:gpt-6-luna" {
		t.Fatalf("score: %+v", ans[2])
	}
}

func TestStructuredAnswersFailClosed(t *testing.T) {
	qs := []Question{Target([]string{"a", "b"})}
	rows := []json.RawMessage{json.RawMessage(`{"name":"target","type":"choice","choice":"not-an-option"}`)}
	if _, err := ParseAnswers(qs, rows, "test", 0); err == nil {
		t.Fatal("unknown choice accepted")
	}
	badProb := []json.RawMessage{json.RawMessage(`{"name":"target","type":"choice","choice":"a","probabilities":{"a":0.2,"b":2}}`)}
	if _, err := ParseAnswers(qs, badProb, "test", 0); err == nil {
		t.Fatal("out-of-range probability accepted")
	}
	if err := ValidateQuestions([]Question{Target([]string{"a", "a"})}); err == nil {
		t.Fatal("duplicate choices accepted")
	}
	if err := ValidateQuestions([]Question{StepDone(), StepDone()}); err == nil {
		t.Fatal("duplicate question names accepted")
	}
	if _, err := (&OpenAIDecisions{APIKey: "k", BaseURL: "http://127.0.0.1:1"}).Decide(context.Background(), nil, Input{}); err != nil {
		t.Fatalf("empty question set should not call the network: %v", err)
	}
}

func TestDeciderSpecFactory(t *testing.T) {
	d, err := FromSpec("local", "", "")
	if err != nil || d.Name() != "local" {
		t.Fatalf("local: %v %v", d, err)
	}
	d, err = FromSpec("openai:gpt-6-luna", "key", "https://example.invalid/v1")
	if err != nil || d.Name() != "openai:gpt-6-luna" {
		t.Fatalf("openai: %v %v", d, err)
	}
	if _, err := FromSpec("openai:other-model", "", ""); err == nil || !strings.Contains(err.Error(), "gpt-6-luna") {
		t.Fatalf("model guard: %v", err)
	}
	if _, err := FromSpec("unported-decider", "", ""); err == nil {
		t.Fatal("unknown backend silently accepted")
	}
}
