package decider

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// SpecEnv carries the keys/base URLs for a decider backend. The app fills
// Keys from its DPAPI store; environment variables remain a CLI fallback.
type SpecEnv struct {
	Keys  map[string]string
	Bases map[string]string
}

func (e SpecEnv) key(vendor string) string {
	if e.Keys != nil {
		if v := e.Keys[vendor]; v != "" {
			return v
		}
	}
	if v := os.Getenv(strings.ToUpper(strings.ReplaceAll(vendor, "-", "_")) + "_API_KEY"); v != "" {
		return v
	}
	return os.Getenv("EDDY_" + strings.ToUpper(strings.ReplaceAll(vendor, "-", "_")) + "_API_KEY")
}
func (e SpecEnv) base(vendor, fallback string) string {
	if e.Bases != nil {
		if v := e.Bases[vendor]; v != "" {
			return strings.TrimRight(v, "/")
		}
	}
	if v := os.Getenv("EDDY_" + strings.ToUpper(strings.ReplaceAll(vendor, "-", "_")) + "_BASE_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return fallback
}

func systemOneQuestions(qs []Question) map[string]any {
	items := map[string]any{}
	for _, q := range qs {
		item := map[string]any{"instructions": q.Instructions, "type": string(q.Kind)}
		switch q.Kind {
		case Predicate:
			item["type"] = "noul"
		case Choice:
			criteria := map[string]string{}
			for _, o := range q.Options {
				criteria[o] = o
			}
			item["criteria"] = criteria
		case Score:
			levels := make([]string, 0, levelCount(q))
			for i := 0; i < levelCount(q); i++ {
				levels = append(levels, fmt.Sprintf("Level %d on a scale from 0 to %d", i, levelCount(q)-1))
			}
			item["criteria"] = levels
		}
		items[q.Name] = item
	}
	return items
}

// ParseSystemOneAnswers converts the name-keyed System One answer table into
// the shared row shape and validates it with the structured-decider rules.
func ParseSystemOneAnswers(qs []Question, reply []byte, backend string, elapsed time.Duration) ([]Answer, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(reply, &root); err != nil {
		return nil, errors.New("System One reply has no answers object")
	}
	rawTable, ok := root["answers"]
	if !ok {
		return nil, errors.New("System One reply has no answers object")
	}
	var table map[string]json.RawMessage
	if err := json.Unmarshal(rawTable, &table); err != nil || table == nil {
		return nil, errors.New("System One reply has no answers object")
	}
	rows := make([]json.RawMessage, 0, len(table))
	for name, raw := range table {
		var row map[string]json.RawMessage
		if err := json.Unmarshal(raw, &row); err != nil || row == nil {
			return nil, errors.New("Invalid decision answer")
		}
		var typ string
		_ = json.Unmarshal(row["type"], &typ)
		if typ == "noul" {
			noul, ok := row["noul"]
			if !ok {
				return nil, errors.New("Missing noul in decision answer")
			}
			delete(row, "noul")
			row["type"] = json.RawMessage("\"predicate\"")
			row["probability"] = noul
		}
		row["name"] = json.RawMessage(strconvQuote(name))
		b, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		rows = append(rows, b)
	}
	return ParseAnswers(qs, rows, backend, elapsed)
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func decodeAndPost(ctx context.Context, client *http.Client, url string, body any, headers map[string]string) ([]byte, int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

func randomUUID() string {
	var u [16]byte
	_, _ = rand.Read(u[:])
	u[6] = (u[6] & 0x0f) | 0x40
	u[8] = (u[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}

// JevDecider is the direct TypeSafe System One adapter (jev[:model]).
type JevDecider struct {
	Model      string
	APIKey     string
	BaseURL    string
	Client     *http.Client
	OpenRouter bool
}

func (d *JevDecider) Name() string {
	if d.OpenRouter {
		return "openrouter:" + d.Model
	}
	return "typesafe:" + d.Model
}
func (d *JevDecider) Decide(ctx context.Context, qs []Question, in Input) ([]Answer, error) {
	if len(qs) == 0 {
		return []Answer{}, nil
	}
	if err := ValidateQuestions(qs); err != nil {
		return nil, err
	}
	if d.APIKey == "" {
		return nil, errors.New("Jev needs an API key")
	}
	start := time.Now()
	evidence := map[string]any{"text": in.Text, "context": in.State}
	if in.State == nil {
		evidence["context"] = map[string]any{}
	}
	body := map[string]any{"model": d.Model, "state": evidence, "questions": systemOneQuestions(qs)}
	path := "systemone"
	if d.OpenRouter {
		path = "decisions"
		state := []any{}
		evb, _ := json.Marshal(evidence)
		state = append(state, string(evb))
		for _, img := range in.Images {
			if len(img) > 0 {
				state = append(state, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(img)}})
			}
		}
		body["state"] = state
	} else if len(in.Images) > 0 {
		assets := map[string]any{}
		frames := []string{}
		for _, img := range in.Images {
			if len(img) == 0 {
				continue
			}
			id := randomUUID()
			frames = append(frames, id)
			assets[id] = map[string]any{"type": "image", "format": "jpg", "data_base64": base64.StdEncoding.EncodeToString(img)}
		}
		evidence["frames"] = frames
		body["assets"] = assets
	}
	headers := map[string]string{"Authorization": "Bearer " + d.APIKey}
	if len(in.Images) > 0 && !d.OpenRouter {
		headers["TypeSafe-Danger-Zone-Images"] = "true"
	}
	raw, status, err := decodeAndPost(ctx, d.Client, strings.TrimRight(d.BaseURL, "/")+"/"+path, body, headers)
	if err != nil {
		return nil, err
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("Jev server answered HTTP %d", status)
	}
	return ParseSystemOneAnswers(qs, raw, d.Name(), time.Since(start))
}

// NemotronDecider is NVIDIA's text-only System One endpoint on a local server.
type NemotronDecider struct {
	Model, BaseURL string
	Client         *http.Client
}

func (d *NemotronDecider) Name() string { return "nemotron:" + d.Model }
func (d *NemotronDecider) Decide(ctx context.Context, qs []Question, in Input) ([]Answer, error) {
	if len(qs) == 0 {
		return []Answer{}, nil
	}
	if err := ValidateQuestions(qs); err != nil {
		return nil, err
	}
	if len(in.Images) > 0 && in.Text == "" && len(in.State) == 0 {
		return nil, errors.New("Nemotron Decision reads text only and got only a screenshot")
	}
	start := time.Now()
	ctxm := in.State
	if ctxm == nil {
		ctxm = map[string]any{}
	}
	body := map[string]any{"model": d.Model, "state": map[string]any{"text": in.Text, "context": ctxm}, "questions": systemOneQuestions(qs)}
	raw, status, err := decodeAndPost(ctx, d.Client, strings.TrimRight(d.BaseURL, "/")+"/systemone", body, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("Nemotron server answered HTTP %d", status)
	}
	return ParseSystemOneAnswers(qs, raw, d.Name(), time.Since(start))
}

const defaultNemotronModel = "nvidia/NVIDIA-Nemotron-3.5-Decision-8B-NVFP4"
