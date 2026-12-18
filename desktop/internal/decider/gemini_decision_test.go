package decider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGeminiDecisionsRequestAndAnswers(t *testing.T) {
	var gotKey string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		if r.URL.Path != "/decisions" {
			t.Errorf("path %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"answers":{"step_done":{"type":"noul","noul":0.8,"confidence":0.6},"target":{"type":"choice","choice":"approve","probabilities":{"approve":0.7,"reject":0.3}},"risk":{"type":"score","score":1,"probabilities":{"0":0.1,"1":0.6,"2":0.3}}},"usage":{"total_input_tokens":12}}`))
	}))
	defer srv.Close()
	d := &GeminiDecider{Model: "gemini-decision-2", APIKey: "gem-key", BaseURL: srv.URL, Client: srv.Client()}
	qs := []Question{StepDone(), Target([]string{"approve", "reject"}), Risk(3)}
	ans, err := d.Decide(context.Background(), qs, Input{Text: "evidence", State: map[string]any{"k": "v"}, Images: [][]byte{{1, 2, 3}}})
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "gem-key" || body["model"] != "gemini-decision-2" {
		t.Fatalf("header/model: %q %v", gotKey, body["model"])
	}
	blocks := body["input"].([]any)
	if len(blocks) != 3 {
		t.Fatalf("input blocks: %v", blocks)
	}
	qsBody := body["questions"].(map[string]any)
	if qsBody["step_done"].(map[string]any)["type"] != "noul" {
		t.Fatalf("predicate question: %v", qsBody)
	}
	if ans[0].Probability == nil || *ans[0].Probability != 0.8 || ans[0].Confidence == nil || *ans[0].Confidence != 0.6 {
		t.Fatalf("pred: %+v", ans[0])
	}
	if ans[1].Choice == nil || *ans[1].Choice != "approve" || ans[1].Probabilities["approve"] != 0.7 {
		t.Fatalf("choice: %+v", ans[1])
	}
	if ans[2].Score == nil || *ans[2].Score != 1 || ans[2].Backend != "gemini-decision:gemini-decision-2" {
		t.Fatalf("score: %+v", ans[2])
	}
	if d.InputTokens != 12 {
		t.Fatalf("input tokens: %d", d.InputTokens)
	}
}

func TestGeminiOptionIDsAreMappedBackToOriginalOptions(t *testing.T) {
	ids := geminiOptionIDs([]string{" yes", "no"})
	if ids["option 1"] != " yes" || ids["no"] != "no" {
		t.Fatalf("ids: %v", ids)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"answers":{"target":{"type":"choice","choice":"option 1","probabilities":{"option 1":0.6,"no":0.4}}}}`))
	}))
	defer srv.Close()
	d := &GeminiDecider{Model: "gemini-decision-2", APIKey: "k", BaseURL: srv.URL, Client: srv.Client()}
	ans, err := d.Decide(context.Background(), []Question{Target([]string{" yes", "no"})}, Input{Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if ans[0].Choice == nil || *ans[0].Choice != " yes" || ans[0].Probabilities[" yes"] != 0.6 {
		t.Fatalf("mapped answer: %+v", ans[0])
	}
	if _, err := d.Decide(context.Background(), []Question{{Name: "bad name!", Kind: Predicate, Instructions: "x"}}, Input{Text: "hi"}); err == nil || !strings.Contains(err.Error(), "question names") {
		t.Fatalf("bad name: %v", err)
	}
	if _, err := FromSpecWithEnv("gemini-decision:not-a-model", SpecEnv{}); err == nil {
		t.Fatal("unsupported Gemini model accepted")
	}
	ds, err := FromSpecWithEnv("gemini:models/gemini-decision-1", SpecEnv{Keys: map[string]string{"gemini": "z"}, Bases: map[string]string{"gemini": "https://example.invalid/v1beta"}})
	if err != nil || ds.Name() != "gemini-decision:gemini-decision-1" {
		t.Fatalf("gemini spec: %v %v", ds, err)
	}
}
