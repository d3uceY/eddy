package decider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const systemOneGood = `{"answers": {"done": {"type": "noul", "noul": 0.9, "probabilities": {"yes": 0.9, "no": 0.1}}, "target": {"type": "choice", "choice": "b", "probabilities": {"a": 0.2, "b": 0.8}}, "risk": {"type": "score", "score": 0.4, "confidence": 0.7}}}`

func TestNemotronSystemOneRequestAndAnswers(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/systemone" {
			t.Errorf("path %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(systemOneGood))
	}))
	defer srv.Close()
	d := &NemotronDecider{Model: defaultNemotronModel, BaseURL: srv.URL, Client: srv.Client()}
	qs := []Question{{Name: "done", Kind: Predicate, Instructions: "Open?"}, Target([]string{"a", "b"}), {Name: "risk", Kind: Score, Instructions: "Risk?", Levels: ptr(3)}}
	ans, err := d.Decide(context.Background(), qs, Input{Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if body["model"] != defaultNemotronModel {
		t.Fatalf("model: %v", body["model"])
	}
	if _, ok := body["assets"]; ok {
		t.Fatal("Nemotron must not send images")
	}
	if ans[0].Probability == nil || *ans[0].Probability != 0.9 || *ans[1].Choice != "b" || *ans[2].Score != 0.4 {
		t.Fatalf("answers: %+v", ans)
	}
	if ans[2].Confidence == nil || *ans[2].Confidence != 0.7 || ans[0].Backend != "nemotron:"+defaultNemotronModel {
		t.Fatalf("extras: %+v", ans[0])
	}
	if _, err := d.Decide(context.Background(), qs, Input{Images: [][]byte{{1}}}); err == nil {
		t.Fatal("image-only Nemotron question should fail")
	}
}

func TestJevSystemOneSendsImagesAsAssetsAndAuth(t *testing.T) {
	var gotPath, gotAuth, gotDanger string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotDanger = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("TypeSafe-Danger-Zone-Images")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(systemOneGood))
	}))
	defer srv.Close()
	d := &JevDecider{Model: "jev-latest", APIKey: "k", BaseURL: srv.URL, Client: srv.Client()}
	qs := []Question{{Name: "done", Kind: Predicate, Instructions: "Open?"}, Target([]string{"a", "b"}), {Name: "risk", Kind: Score, Instructions: "Risk?", Levels: ptr(3)}}
	if _, err := d.Decide(context.Background(), qs, Input{Text: "hi", Images: [][]byte{{0xff, 0xd8}}}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/systemone" || gotAuth != "Bearer k" || gotDanger != "true" {
		t.Fatalf("headers/path: %q %q %q", gotPath, gotAuth, gotDanger)
	}
	assets, _ := body["assets"].(map[string]any)
	if len(assets) != 1 {
		t.Fatalf("assets: %v", body["assets"])
	}
	if _, err := ParseSystemOneAnswers(qs, []byte(`{"answers":[]}`), "x", 0); err == nil {
		t.Fatal("empty answer table accepted")
	}
}

func TestJevOpenRouterUsesDecisionsAndSpecEnv(t *testing.T) {
	var gotPath string
	var gotState []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		gotState, _ = b["state"].([]any)
		_, _ = w.Write([]byte(systemOneGood))
	}))
	defer srv.Close()
	e := SpecEnv{Keys: map[string]string{"openrouter": "or-key"}, Bases: map[string]string{"openrouter": srv.URL, "typesafe": "https://unused.invalid", "nemotron": "http://127.0.0.1:9"}}
	d, err := FromSpecWithEnv("jev:openrouter:typesafe/jev-1.14", e)
	if err != nil {
		t.Fatal(err)
	}
	qs := []Question{{Name: "done", Kind: Predicate, Instructions: "Open?"}, Target([]string{"a", "b"}), {Name: "risk", Kind: Score, Instructions: "Risk?", Levels: ptr(3)}}
	if _, err := d.Decide(context.Background(), qs, Input{Text: "hi", Images: [][]byte{{1}}}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/decisions" || len(gotState) != 2 || !strings.Contains(d.Name(), "openrouter:") {
		t.Fatalf("openrouter: path=%q state=%v name=%s", gotPath, gotState, d.Name())
	}
	if _, err := FromSpecWithEnv("unported-decider", e); err == nil {
		t.Fatal("unknown decider accepted")
	}
	if d, err := FromSpecWithEnv("nemotron", e); err != nil || !strings.HasPrefix(d.Name(), "nemotron:") {
		t.Fatalf("nemotron spec: %v %v", d, err)
	}
}
