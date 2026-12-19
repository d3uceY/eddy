package plannerprompt

import (
	"encoding/json"
	"os"
	"testing"
)

type goldenSystem struct {
	Name        string `json:"name"`
	Space       string `json:"space"`
	Pointer     bool   `json:"pointer"`
	Elements    bool   `json:"elements"`
	Guide       bool   `json:"guide"`
	Platform    string `json:"platform"`
	Language    string `json:"language"`
	AppClient   bool   `json:"app_client"`
	Draw        bool   `json:"draw"`
	DrawVisible bool   `json:"draw_visible"`
	Expected    string `json:"expected"`
}

type goldenFrame struct {
	Width  int     `json:"width"`
	Height int     `json:"height"`
	T      float64 `json:"t"`
}

type goldenContextArgs struct {
	Task              string          `json:"task"`
	Frame             goldenFrame     `json:"frame"`
	Turn              int             `json:"turn"`
	MaxTurns          int             `json:"max_turns"`
	Held              string          `json:"held"`
	Confirmed         []string        `json:"confirmed"`
	Feedback          []string        `json:"feedback"`
	TasksSummary      string          `json:"tasks_summary"`
	Notes             []string        `json:"notes"`
	Hints             []string        `json:"hints"`
	DryRun            bool            `json:"dry_run"`
	Space             string          `json:"space"`
	Elements          []string        `json:"elements"`
	ElementsTruncated bool            `json:"elements_truncated"`
	Guide             bool            `json:"guide"`
	AppNotes          json.RawMessage `json:"app_notes"`
}

type goldenContext struct {
	Name     string            `json:"name"`
	Args     goldenContextArgs `json:"args"`
	Expected string            `json:"expected"`
}

func TestSystemPromptMatchesPythonGolden(t *testing.T) {
	b, err := os.ReadFile("testdata/prompt_golden.json")
	if err != nil {
		t.Skip("no golden file")
	}
	var g struct {
		System  []goldenSystem  `json:"system"`
		Context []goldenContext `json:"context"`
	}
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	for _, c := range g.System {
		got := SystemPrompt(SystemOptions{Space: c.Space, Pointer: c.Pointer, Elements: c.Elements, Guide: c.Guide,
			Platform: c.Platform, Language: c.Language, AppClient: c.AppClient, Draw: c.Draw, DrawVisible: c.DrawVisible})
		if got != c.Expected {
			t.Errorf("system %s differs (got %d chars, want %d)\n--- got ---\n%s\n--- want ---\n%s", c.Name, len(got), len(c.Expected), firstDiff(got, c.Expected), "")
		}
	}
	for _, c := range g.Context {
		a := c.Args
		in := ContextInput{Task: a.Task, Width: a.Frame.Width, Height: a.Frame.Height, Turn: a.Turn, MaxTurns: a.MaxTurns,
			Held: a.Held, Confirmed: a.Confirmed, Feedback: a.Feedback, Notes: a.Notes, Hints: a.Hints, DryRun: a.DryRun,
			Space: a.Space, Elements: a.Elements, ElementsTruncated: a.ElementsTruncated, Guide: a.Guide, TasksSummary: a.TasksSummary}
		if len(a.AppNotes) > 0 && string(a.AppNotes) != "null" {
			var an [2]json.RawMessage
			if json.Unmarshal(a.AppNotes, &an) == nil {
				_ = json.Unmarshal(an[0], &in.AppName)
				_ = json.Unmarshal(an[1], &in.AppNotes)
			}
		}
		got := BuildContext(in)
		if got != c.Expected {
			t.Errorf("context %s differs\n--- got ---\n%s\n--- want ---\n%s", c.Name, got, c.Expected)
		}
	}
}

func firstDiff(a, b string) string {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			lo := i - 40
			if lo < 0 {
				lo = 0
			}
			return a[lo:i] + " <<<DIFF>>> " + b[lo:i] + "\n at " + string(a[i]) + " vs " + string(b[i])
		}
	}
	return "length differs"
}

func BenchmarkPlannerPrompt(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = SystemPrompt(SystemOptions{Space: "pixels", Guide: false, Platform: "windows", Language: "", Draw: false, Elements: true})
		_ = BuildContext(ContextInput{Task: "send the report", Width: 800, Height: 600, Turn: 3, MaxTurns: 6,
			Confirmed: []string{"click 1 2"}, Feedback: []string{"did it"}, Notes: []string{"remember this"},
			Elements: []string{"#1 button \"Send\" @10,10"}, DryRun: true})
	}
}
