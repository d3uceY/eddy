package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/control"
	"github.com/d3uceY/eddy/desktop/internal/decider"
	"github.com/d3uceY/eddy/desktop/internal/demoagent"
	"github.com/d3uceY/eddy/desktop/internal/memory"
	"github.com/d3uceY/eddy/desktop/internal/modes"
	"github.com/d3uceY/eddy/desktop/internal/overlay"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
	"github.com/d3uceY/eddy/desktop/internal/pybridge"
	"github.com/d3uceY/eddy/desktop/internal/secrets"
	"github.com/d3uceY/eddy/desktop/internal/server"
	"github.com/d3uceY/eddy/desktop/internal/settings"
)

// Snapshot is everything the React window needs for one refresh.
type Snapshot struct {
	Settings     settings.Settings   `json:"settings"`
	Options      OptionList          `json:"options"`
	ConfigPath   string              `json:"config_path"`
	SecretsPath  string              `json:"secrets_path"`
	Version      string              `json:"version"`
	Status       string              `json:"status"`
	BrainNote    string              `json:"brain_note"`
	RuntimeURL   string              `json:"runtime_url"`
	SessionCount int                 `json:"session_count"`
	Tasks        []server.TaskRecord `json:"tasks"`
	HasFrame     bool                `json:"has_frame"`
	FrameSeq     uint32              `json:"frame_seq"`
	Label        string              `json:"label"`
	KeyPresent   map[string]bool     `json:"key_present"`
	ConfigError  string              `json:"config_error,omitempty"`
	Memory       MemoryView          `json:"memory"`
	SpeechModels []SpeechModelState  `json:"speech_models"`
}

type SpeechModelState struct {
	ID        string `json:"id"`
	Installed bool   `json:"installed"`
	Problem   string `json:"problem,omitempty"`
}

type MemoryEntryView struct {
	Text string `json:"text"`
	At   string `json:"at"`
}

type MemoryView struct {
	Version     int               `json:"version"`
	Tasks       []MemoryEntryView `json:"tasks"`
	Preferences []MemoryEntryView `json:"preferences"`
}

type App struct {
	ctx context.Context
	mu  sync.Mutex

	store   *settings.Store
	secrets *secrets.Store
	initErr string

	srv      *server.Server
	brain    *brainrpc.Client
	pybridge *pybridge.Client
	memory   *memory.Store

	clientMu      sync.Mutex
	clientRunning bool
	clientCmd     *exec.Cmd
	clientLog     *lockedBuffer
	backendCancel context.CancelFunc
	backendURL    string
	backendToken  string
	backendNote   string

	control         *control.Service
	noControl       bool
	hotkeys         *hotkeyManager
	talkMu          sync.Mutex
	talkBusy        bool
	speechMu        sync.Mutex
	speechInstallMu sync.Mutex
	speechModels    []SpeechModelState
	overlay         *overlay.Overlay
	tray            *trayController
	noTray          bool
}

func NewApp() *App {
	a := &App{}
	a.initStore()
	return a
}

func (a *App) initStore() {
	path := os.Getenv("EDDY_CONFIG_PATH")
	if path == "" {
		p, err := settings.DefaultPath()
		if err != nil {
			a.initErr = "find app data folder: " + err.Error()
			return
		}
		path = p
	}
	st, err := settings.Open(path)
	if err != nil {
		a.initErr = err.Error()
		return
	}
	a.store = st
	sec := os.Getenv("EDDY_SECRETS_PATH")
	if sec == "" {
		sec = filepath.Join(filepath.Dir(filepath.Dir(path)), "secrets.json")
	}
	s, err := secrets.Open(sec)
	if err != nil {
		a.initErr = "open secret store: " + err.Error()
		return
	}
	a.secrets = s
	memPath := os.Getenv("EDDY_MEMORY_PATH")
	if memPath == "" {
		memPath = filepath.Join(filepath.Dir(filepath.Dir(path)), "memory.json")
	}
	mem, err := memory.Open(memPath)
	if err != nil {
		a.initErr = "open memory store: " + err.Error()
		return
	}
	a.memory = mem
}

func (a *App) startup(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ctx = ctx
	if a.overlay == nil {
		a.overlay = overlay.New()
	}
	if a.store != nil && a.initErr == "" {
		a.startBackendLocked()
		a.startHotkeysLocked()
		a.startTrayLocked()
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopTrayLocked()
	a.stopHotkeysLocked()
	a.stopBackendLocked()
	if a.overlay != nil {
		a.overlay.Close()
	}
}

func (a *App) stopBackendLocked() {
	if a.control != nil {
		a.control.Close()
		a.control = nil
	}
	if a.backendCancel != nil {
		a.backendCancel()
		a.backendCancel = nil
	}
	a.clientMu.Lock()
	if a.clientCmd != nil && a.clientCmd.Process != nil {
		_ = a.clientCmd.Process.Kill()
		a.clientCmd = nil
	}
	a.clientRunning = false
	a.clientMu.Unlock()
	if a.srv != nil {
		_ = a.srv.Close()
		a.srv = nil
	}
	if a.pybridge != nil {
		_ = a.pybridge.Close()
		a.pybridge = nil
	}
	if a.brain != nil {
		_ = a.brain.Close()
		a.brain = nil
	}
	a.backendURL = ""
	a.backendToken = ""
	a.backendNote = ""
}

func localListenHostPort(raw string) (string, int, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", 0, fmt.Errorf("invalid Brain URL: %w", err)
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return "", 0, errors.New("Brain URL must start with ws:// or wss://")
	}
	h := u.Hostname()
	if h == "" {
		h = "127.0.0.1"
	}
	if h != "localhost" && h != "127.0.0.1" && h != "::1" {
		return "", 0, errors.New("this Windows preview hosts its Go brain on loopback; use ws://127.0.0.1:8765/v1/session")
	}
	p := u.Port()
	if p == "" {
		p = "8765"
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", 0, errors.New("Brain URL has an invalid port")
	}
	return h, n, nil
}

// startBackendLocked stops the previous backend and starts the Go server,
// Rust sidecar and (for the Demo planner) the in-process WebSocket client.
// Callers hold a.mu.
func (a *App) startBackendLocked() {
	a.stopBackendLocked()
	st := a.store.Get()
	if !st.AutoStartBrain {
		a.backendNote = "Start the brain automatically is off."
		return
	}
	spec := providerSpec(st.Provider, st.Model)
	if spec == "" {
		a.backendNote = "Unknown provider in settings: " + st.Provider
		return
	}
	host, port, err := localListenHostPort(st.BrainURL)
	if err != nil {
		a.backendNote = err.Error()
		return
	}
	sidecar := findBrainSidecar()
	if sidecar == "" {
		a.backendNote = "Rust brain sidecar (eddy-brain-rs.exe) not found. Build clients/brain/daemon or set EDDY_BRAIN_RS."
		return
	}
	brain, err := brainrpc.Start(brainrpc.Options{Path: sidecar})
	if err != nil {
		a.backendNote = "start Rust brain: " + err.Error()
		return
	}
	token, err := protocol.NewOwnerToken()
	if err != nil {
		_ = brain.Close()
		a.backendNote = "create owner token: " + err.Error()
		return
	}

	// Python keeps the original provider adapters; it is optional. Demo has a
	// static fallback, so a missing runtime never breaks the offline app.
	var bridge *pybridge.Client
	var planner server.PlannerFunc
	bridgeNote := ""
	if python := bundledPython(); python != "" {
		if script := bundledFile("python/eddy_pybridge.py"); script != "" {
			vendor := spec
			if i := strings.IndexByte(vendor, ':'); i >= 0 {
				vendor = vendor[:i]
			}
			vendors := []string{vendor}
			if dv := deciderProviderVendor(st.Decider); dv != "" {
				vendors = append(vendors, dv)
			}
			pc, perr := pybridge.Start(python, script, pythonBridgeEnv(vendors, a.secrets))
			if perr == nil {
				pctx, pcancel := context.WithTimeout(context.Background(), 8*time.Second)
				perr = pc.Ping(pctx)
				pcancel()
				if perr == nil {
					bridge = pc
					bridgeNote = "Python provider bridge ready."
				} else {
					_ = pc.Close()
				}
			}
			if bridge == nil {
				bridgeNote = "Python planner bridge unavailable: " + fmt.Sprint(perr)
			}
		}
	}
	if bridge != nil {
		bc := bridge
		planner = func(ctx context.Context, q server.PlanRequest) (string, string, error) {
			appNotes := []string(nil)
			memoryText := ""
			if a.store != nil {
				stNow := a.store.Get()
				if q.AppName != "" {
					appNotes = append(appNotes, stNow.AppNotes[q.AppName]...)
				}
				if stNow.MemoryEnabled && a.memory != nil {
					memoryText = a.memory.Context()
				}
			}
			if q.Memory != "" {
				memoryText = q.Memory
			}
			r, err := bc.Plan(ctx, pybridge.PlanRequest{
				Provider: q.Provider, Task: q.Task, Mode: q.Mode, Width: q.Frame.Width, Height: q.Frame.Height,
				FrameSeq: q.Frame.Seq, JPEG: q.Frame.JPEG, Language: q.Language,
				Turn: q.Turn, MaxTurns: q.MaxTurns, Confirmed: q.Confirmed, Feedback: q.Feedback, Notes: q.Notes,
				AppName: q.AppName, AppNotes: appNotes, Memory: memoryText, TasksSummary: q.TasksSummary, Elements: q.Elements, ElementsTruncated: q.ElementsTruncated,
			})
			if err != nil {
				return "", "", err
			}
			return r.Text, r.Space, nil
		}
	}

	engine, deciderNote := a.buildDecider(st, bridge)

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	var sv *server.Server
	var lastErr error
	for i := 0; i < 10; i++ {
		if i > 0 {
			addr = net.JoinHostPort(host, strconv.Itoa(port+i))
		}
		candidate := server.New(server.Config{
			Addr: addr, OwnerToken: token, Provider: spec, Decider: deciderSpec(st), STT: sttDefault(st.VoiceLocalSpec()), VoiceLocal: st.VoiceLocal || st.SpeechModel != "",
			Brain: brain, Planner: planner, DeciderEngine: engine, OnSay: a.speakReply, Overlay: a.overlay, Language: st.VoiceLanguage, ConfirmSeconds: float64(st.Countdown), CommandTimeout: 30 * time.Second,
		})
		if lastErr = candidate.Start(); lastErr == nil {
			sv = candidate
			break
		}
	}
	if sv == nil {
		if bridge != nil {
			_ = bridge.Close()
		}
		_ = brain.Close()
		a.backendNote = "start local brain server: " + lastErr.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.srv = sv
	if a.overlay != nil {
		// A click on a drawing's close button is planner feedback, the same
		// note a draw.event from a client would leave.
		a.overlay.SetOnDismiss(func(ids []string) { sv.UserDismissedDraw(ids) })
		a.overlay.SetOnStop(func() { _ = sv.StopAll(context.Background()) })
	}
	a.brain = brain
	a.pybridge = bridge
	a.speechModels = nil
	if bridge != nil {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		if ms, err := bridge.SpeechStatus(sctx); err == nil {
			a.speechModels = speechStateRows(ms)
		}
		scancel()
	}
	a.backendCancel = cancel
	a.backendURL = sv.URL()
	a.backendToken = token
	controlNote := ""
	if !a.noControl && a.store != nil {
		if cs, cerr := control.Serve(sv, control.InfoPath(a.store.Path())); cerr == nil {
			a.control = cs
		} else {
			controlNote = " Control channel unavailable: " + cerr.Error()
		}
	}
	if strings.HasPrefix(spec, "fake:") && !st.UseRustClient {
		agent := &demoagent.Agent{URL: sv.URL(), OwnerToken: token, Logf: func(format string, args ...any) { fmt.Fprintf(os.Stderr, "eddy demo agent: "+format+"\n", args...) }}
		go func() { _ = agent.Run(ctx) }()
	}
	a.backendNote = "Go brain listening on " + sv.Addr() + " (Rust sidecar pid " + strconv.Itoa(brain.PID()) + ")."
	if bridgeNote != "" {
		a.backendNote += " " + bridgeNote
	}
	if deciderNote != "" {
		a.backendNote += " " + deciderNote
	}
	if a.control != nil {
		a.backendNote += " MCP control ready."
	}
	if controlNote != "" {
		a.backendNote += controlNote
	}
	if st.UseRustClient {
		if err := a.startPersistentRustClientLocked(st); err != nil {
			a.backendNote += " Rust Windows client: " + err.Error()
		} else {
			a.backendNote += " Rust Windows client starting."
		}
	}
	if !strings.HasPrefix(spec, "fake:") {
		a.backendNote += " This phase only has the offline Demo planner; the Go session is waiting for a real client."
	}
}

func findBrainSidecar() string {
	if p := bundledFile("eddy-brain-rs.exe"); p != "" {
		return p
	}
	if p := os.Getenv("EDDY_BRAIN_RS"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	name := "eddy-brain-rs.exe"
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		for _, c := range []string{filepath.Join(d, name), filepath.Join(d, "runtime", name), filepath.Join(d, "..", "runtime", name)} {
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return c
			}
		}
	}
	if wd, err := os.Getwd(); err == nil {
		d := wd
		for {
			for _, rel := range []string{filepath.Join("clients", "target", "debug", name), filepath.Join("clients", "target", "release", name)} {
				if st, err := os.Stat(filepath.Join(d, rel)); err == nil && !st.IsDir() {
					return filepath.Join(d, rel)
				}
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
	return ""
}

func backendRelevantChanged(a, b settings.Settings) bool {
	return a.BrainURL != b.BrainURL || a.Provider != b.Provider || a.Model != b.Model || a.Decider != b.Decider || a.AutoStartBrain != b.AutoStartBrain ||
		a.Countdown != b.Countdown || a.VoiceLocal != b.VoiceLocal || a.VoiceLanguage != b.VoiceLanguage || a.SpeechModel != b.SpeechModel || a.LiveProvider != b.LiveProvider ||
		a.Mode != b.Mode || a.UseRustClient != b.UseRustClient || a.CaptureMode != b.CaptureMode || a.PrivateApp != b.PrivateApp || a.DriveConsent != b.DriveConsent
}

// GetSnapshot is called by the React frontend on a short poll.
func (a *App) GetSnapshot() Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	snap := Snapshot{Options: optionList(), Version: AppVersion, ConfigError: a.initErr, KeyPresent: map[string]bool{}, Tasks: []server.TaskRecord{}}
	if a.store != nil {
		snap.Settings = a.store.Get()
		snap.ConfigPath = a.store.Path()
	}
	if a.secrets != nil {
		snap.SecretsPath = a.secrets.Path()
		for _, acct := range snap.Options.KeyAccounts {
			snap.KeyPresent[acct] = a.secrets.Has(acct)
		}
	}
	snap.BrainNote = a.backendNote
	snap.RuntimeURL = a.backendURL
	if a.srv != nil {
		snap.Status = "connected"
		snap.SessionCount = a.srv.SessionCount()
		snap.Tasks = a.srv.Tasks()
		if obs, err := a.srv.Observe(context.Background()); err == nil {
			snap.HasFrame = true
			snap.FrameSeq = obs.Seq
			snap.Label = obs.Label
		}
	} else if a.backendNote != "" {
		snap.Status = "unreachable"
	} else {
		snap.Status = "off"
	}
	if snap.Settings.AppNotes == nil {
		snap.Settings.AppNotes = map[string][]string{}
	}
	snap.Memory = MemoryView{Version: 1, Tasks: []MemoryEntryView{}, Preferences: []MemoryEntryView{}}
	if a.memory != nil {
		snap.Memory = memoryView(a.memory.Snapshot())
	}
	snap.SpeechModels = append([]SpeechModelState{}, a.speechModels...)
	if len(snap.SpeechModels) == 0 {
		for _, m := range snap.Options.SpeechModels {
			snap.SpeechModels = append(snap.SpeechModels, SpeechModelState{ID: m.ID})
		}
	}
	return snap
}

func (a *App) SaveSettings(next settings.Settings) (settings.Settings, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return next, errors.New("settings are unavailable: " + a.initErr)
	}
	old := a.store.Get()
	saved, err := a.store.Save(next)
	if err != nil {
		return old, err
	}
	if old.LaunchAtLogin != saved.LaunchAtLogin {
		if err := applyLaunchAtLogin(saved.LaunchAtLogin); err != nil {
			// Keep the file consistent with what Windows actually does.
			if reverted, e := a.store.Save(old); e == nil {
				saved = reverted
			}
			return saved, err
		}
	}
	if a.ctx != nil && backendRelevantChanged(old, saved) {
		a.startBackendLocked()
	}
	if old.Shortcuts != saved.Shortcuts {
		a.startHotkeysLocked()
	}
	return saved, nil
}

func (a *App) ResetSettings() (settings.Settings, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return settings.Defaults(), errors.New("settings are unavailable: " + a.initErr)
	}
	old := a.store.Get()
	saved, err := a.store.Save(settings.Defaults())
	if err != nil {
		return old, err
	}
	if a.ctx != nil && backendRelevantChanged(old, saved) {
		a.startBackendLocked()
	}
	return saved, nil
}

func (a *App) SetMode(mode string) error {
	if _, ok := modes.Parse(mode); !ok {
		return errors.New("mode must be dry-run, background, drive or guide")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return errors.New("settings are unavailable: " + a.initErr)
	}
	_, err := a.store.Update(func(s *settings.Settings) error { s.Mode = mode; return nil })
	return err
}

// Submit sends a typed task into the Go session. With the Demo planner it is
// the in-process WebSocket client which receives the same wire commands.
func (a *App) Submit(text string) (server.TaskRecord, error) {
	if strings.TrimSpace(text) == "" {
		return server.TaskRecord{}, errors.New("type a request first")
	}
	a.mu.Lock()
	sv, st := a.srv, settings.Settings{}
	if a.store != nil {
		st = a.store.Get()
	}
	a.mu.Unlock()
	if sv == nil {
		return server.TaskRecord{}, errors.New("the brain is not running: " + a.backendNoteOrLocked())
	}
	if st.MemoryEnabled && st.Onboarded && a.memory != nil {
		a.memory.Record(text, time.Now())
	}
	if st.UseRustClient {
		// The live Rust client was started with the backend (startup or
		// SaveSettings). MCP acts on that same session, so Submit just starts
		// the task instead of spawning a second, short-lived client.
		deadline := time.Now().Add(2 * time.Second)
		for sv.SessionCount() == 0 && time.Now().Before(deadline) {
			time.Sleep(25 * time.Millisecond)
		}
		return sv.RunTask(context.Background(), text, "", "", "")
	}
	spec := providerSpec(st.Provider, st.Model)
	if !strings.HasPrefix(spec, "fake:") {
		return server.TaskRecord{}, fmt.Errorf("enable Privacy > Use the Rust Windows client for real screen capture to use %s; the in-process Demo client only supports the offline Demo planner", spec)
	}
	md, ok := modes.Parse(st.Mode)
	if !ok {
		md = modes.DryRun
	}
	md = modes.Effective(md, spec, st.DriveConsent)
	deadline := time.Now().Add(2 * time.Second)
	for sv.SessionCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	return sv.RunTask(context.Background(), text, string(md), "", "")
}

func (a *App) backendNoteOrLocked() string { a.mu.Lock(); defer a.mu.Unlock(); return a.backendNote }

func (a *App) StopTask() error {
	a.mu.Lock()
	sv := a.srv
	a.mu.Unlock()
	if sv == nil {
		return errors.New("the brain is not running")
	}
	return sv.StopAll(context.Background())
}

func (a *App) FrameJPEG() (string, error) {
	a.mu.Lock()
	sv := a.srv
	a.mu.Unlock()
	if sv == nil {
		return "", errors.New("the brain is not running")
	}
	obs, err := sv.Observe(context.Background())
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(obs.JPEG), nil
}

func (a *App) SaveAPIKey(account, value string) error {
	if !accountAllowed(account) {
		return errors.New("unknown API key account: " + account)
	}
	if strings.TrimSpace(value) == "" {
		return errors.New("the key is empty")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.secrets == nil {
		return errors.New("secret store unavailable: " + a.initErr)
	}
	if err := a.secrets.Save(account, value); err != nil {
		return err
	}
	if a.ctx != nil && a.store != nil {
		a.startBackendLocked()
	}
	return nil
}

func accountAllowed(account string) bool {
	if account == "TYPESAFE_API_KEY" {
		return true
	}
	for _, p := range providerOptions {
		if p.KeyAccount == account {
			return true
		}
	}
	return false
}

func (a *App) ClearAPIKey(account string) error {
	if !accountAllowed(account) {
		return errors.New("unknown API key account: " + account)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.secrets == nil {
		return errors.New("secret store unavailable: " + a.initErr)
	}
	if err := a.secrets.Delete(account); err != nil {
		return err
	}
	if a.ctx != nil && a.store != nil {
		a.startBackendLocked()
	}
	return nil
}

func (a *App) AddAppNote(appName, note string) (settings.Settings, error) {
	appName = strings.TrimSpace(appName)
	note = strings.Join(strings.Fields(note), " ")
	if appName == "" {
		return settings.Settings{}, errors.New("pick an app first")
	}
	if note == "" {
		return settings.Settings{}, errors.New("the note is empty")
	}
	if len([]rune(note)) > 200 {
		return settings.Settings{}, errors.New("a note is at most 200 characters")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return settings.Settings{}, errors.New("settings are unavailable: " + a.initErr)
	}
	return a.store.Update(func(s *settings.Settings) error {
		if s.AppNotes == nil {
			s.AppNotes = map[string][]string{}
		}
		if len(s.AppNotes[appName]) >= 20 {
			return errors.New("an app can have at most 20 notes")
		}
		s.AppNotes[appName] = append(append([]string(nil), s.AppNotes[appName]...), note)
		return nil
	})
}

func (a *App) RemoveAppNotes(appName string) (settings.Settings, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return settings.Settings{}, errors.New("settings are unavailable: " + a.initErr)
	}
	return a.store.Update(func(s *settings.Settings) error {
		if s.AppNotes != nil {
			delete(s.AppNotes, appName)
		}
		return nil
	})
}

func (a *App) RunOnboarding() (settings.Settings, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return settings.Settings{}, errors.New("settings are unavailable: " + a.initErr)
	}
	return a.store.Update(func(s *settings.Settings) error { s.Onboarded = false; return nil })
}

func (a *App) DiagnosticReport() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := settings.Defaults()
	if a.store != nil {
		st = a.store.Get()
	}
	lines := []string{
		"Eddy for Windows " + AppVersion,
		"config: " + func() string {
			if a.store != nil {
				return a.store.Path()
			}
			return "(unavailable)"
		}(),
		"brain status: " + func() string {
			if a.srv != nil {
				return "connected"
			}
			return "not running"
		}(),
		"brain note: " + a.backendNote,
		"provider: " + st.Provider + " / " + st.Model,
		"mode: " + st.Mode,
		"capture: " + st.CaptureMode + " (" + st.PrivateApp + ")",
		"rust sidecar: " + findBrainSidecar(),
		"embedded bundle: " + bundleSummary(),
		"config error: " + a.initErr,
	}
	if a.srv != nil {
		lines = append(lines, fmt.Sprintf("sessions: %d, tasks: %d", a.srv.SessionCount(), len(a.srv.Tasks())))
	}
	return strings.Join(lines, "\n")
}

func (a *App) Quit() {
	if a.ctx != nil {
		wailsruntime.Quit(a.ctx)
	}
}

func (a *App) ShowWindow() {
	if a.ctx != nil {
		wailsruntime.WindowShow(a.ctx)
		wailsruntime.WindowUnminimise(a.ctx)
	}
}

// sttDefault keeps SessionCreated's stt field non-null so the Rust client's
// disclosure can correctly say there is no hosted speech service.
func sttDefault(spec string) string {
	if spec == "" {
		return "off"
	}
	return spec
}
func vendorKeyAccount(vendor string) string {
	switch strings.ToLower(vendor) {
	case "openrouter":
		return "OPENROUTER_API_KEY"
	case "openai", "openai-responses", "openai-realtime", "realtime":
		return "OPENAI_API_KEY"
	case "anthropic", "claude":
		return "ANTHROPIC_API_KEY"
	case "gemini", "google", "gemini-live", "gemini-computer-use":
		return "GEMINI_API_KEY"
	case "deepseek":
		return "DEEPSEEK_API_KEY"
	}
	return ""
}

// pythonBridgeEnv passes only the selected provider's stored key (plus the
// normal process environment) to the Python child. Other model keys are
// removed so a provider adapter cannot pick up a different company's key.
func pythonBridgeEnv(vendors []string, store *secrets.Store) []string {
	selected := map[string]bool{}
	for _, v := range vendors {
		if acct := vendorKeyAccount(v); acct != "" {
			selected[acct] = true
		}
	}
	known := map[string]bool{"OPENROUTER_API_KEY": true, "OPENAI_API_KEY": true, "ANTHROPIC_API_KEY": true, "GEMINI_API_KEY": true, "DEEPSEEK_API_KEY": true}
	env := make([]string, 0, len(os.Environ())+len(selected))
	for _, e := range os.Environ() {
		name := e
		if i := strings.IndexByte(name, '='); i >= 0 {
			name = name[:i]
		}
		upper := strings.ToUpper(name)
		if known[upper] {
			continue
		}
		env = append(env, e)
	}
	if store != nil {
		for acct := range selected {
			if key, err := store.Read(acct); err == nil && key != "" {
				env = append(env, acct+"="+key)
			}
		}
	}
	return env
}
func deciderSpec(st settings.Settings) string {
	s := strings.TrimSpace(st.Decider)
	if s == "" {
		return "local"
	}
	return s
}

// buildDecider resolves the configured decider using the saved OpenAI key.
// Unknown/unported specs fall back to the conservative local checker while
// the note explains why, so the session remains usable.
func deciderProviderVendor(spec string) string {
	if !strings.HasPrefix(spec, "structured:") {
		return ""
	}
	rest := strings.TrimPrefix(spec, "structured:")
	if i := strings.IndexByte(rest, ':'); i >= 0 {
		return rest[:i]
	}
	return ""
}

func (a *App) buildDecider(st settings.Settings, bridge *pybridge.Client) (decider.Decider, string) {
	spec := deciderSpec(st)
	if strings.HasPrefix(spec, "structured:") {
		if bridge == nil {
			return decider.Local{}, "Decider " + spec + " unavailable (the Python provider bridge is not running); using the offline local decider."
		}
		rest := strings.TrimPrefix(spec, "structured:")
		if rest == "" {
			return decider.Local{}, "Decider structured: needs a provider spec; using the offline local decider."
		}
		bc := bridge
		return &decider.StructuredDecider{Provider: rest, Chat: func(ctx context.Context, provider string, msgs []decider.ChatMessage, images [][]byte, maxTokens int) (string, error) {
			out := make([]pybridge.ChatMessage, 0, len(msgs))
			for _, m := range msgs {
				out = append(out, pybridge.ChatMessage{Role: m.Role, Content: m.Content})
			}
			return bc.Chat(ctx, pybridge.ChatRequest{Provider: provider, Messages: out, Images: images, MaxTokens: maxTokens})
		}}, ""
	}
	env := decider.SpecEnv{Keys: map[string]string{}, Bases: map[string]string{}}
	if a.secrets != nil {
		for vendor, acct := range map[string]string{"openai": "OPENAI_API_KEY", "openrouter": "OPENROUTER_API_KEY", "typesafe": "TYPESAFE_API_KEY", "gemini": "GEMINI_API_KEY"} {
			if key, err := a.secrets.Read(acct); err == nil && key != "" {
				env.Keys[vendor] = key
			}
		}
	}
	for vendor, name := range map[string]string{"openai": "EDDY_OPENAI_BASE_URL", "openrouter": "EDDY_OPENROUTER_BASE_URL", "typesafe": "EDDY_TYPESAFE_BASE_URL", "nemotron": "EDDY_NEMOTRON_BASE_URL", "gemini": "EDDY_GEMINI_BASE_URL"} {
		if v := os.Getenv(name); v != "" {
			env.Bases[vendor] = v
		}
	}
	d, err := decider.FromSpecWithEnv(spec, env)
	if err != nil {
		return decider.Local{}, "Decider " + spec + " unavailable (" + err.Error() + "); using the offline local decider."
	}
	return d, ""
}
func (a *App) stopHotkeysLocked() {
	if a.hotkeys != nil {
		a.hotkeys.Stop()
		a.hotkeys = nil
	}
}

// startHotkeysLocked re-reads the shortcut strings. Failure is a note, not a
// failed save: a shortcut can be owned by another program.
func (a *App) startHotkeysLocked() {
	a.stopHotkeysLocked()
	if a.store == nil {
		return
	}
	sc := a.store.Get().Shortcuts
	m, err := startHotkeys(sc,
		func() { go a.ShowWindow() },
		func() { go a.StopTask() },
		func() { a.beginTalk() },
		func() {},
	)
	if err != nil {
		a.backendNote += " Hotkeys unavailable: " + err.Error()
		return
	}
	a.hotkeys = m
}

// ClearMemory forgets the local recent-task / preference memory.
func (a *App) ClearMemory() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.memory == nil {
		return errors.New("memory is unavailable: " + a.initErr)
	}
	return a.memory.Clear()
}
func memoryView(c memory.Contents) MemoryView {
	v := MemoryView{Version: c.Version, Tasks: []MemoryEntryView{}, Preferences: []MemoryEntryView{}}
	if v.Version == 0 {
		v.Version = 1
	}
	for _, e := range c.Tasks {
		v.Tasks = append(v.Tasks, MemoryEntryView{Text: e.Text, At: e.At.Format(time.RFC3339)})
	}
	for _, e := range c.Preferences {
		v.Preferences = append(v.Preferences, MemoryEntryView{Text: e.Text, At: e.At.Format(time.RFC3339)})
	}
	return v
}

// ActivateTask restarts an existing task from the desktop task list, keeping
// its id, title and origin.
func (a *App) ActivateTask(id int64) error {
	a.mu.Lock()
	sv := a.srv
	a.mu.Unlock()
	if sv == nil {
		return errors.New("the brain is not running")
	}
	return sv.ActivateTask(context.Background(), id)
}

// speakReply is the server OnSay hook. It reads the current voice settings on
// each reply, so changing them takes effect without a backend restart. Only
// the system (Windows SAPI) engine is wired; the OpenAI voice engine is not.
func (a *App) speakReply(text string) {
	if a.store == nil || text == "" {
		return
	}
	st := a.store.Get()
	if !st.VoiceOn || st.VoiceEngine != "system" {
		return
	}
	a.speakQueued(text, st.VoiceName, st.VoiceRate)
}

// SpeakTest plays one short reply through the configured system voice.
func (a *App) SpeakTest() error {
	if a.store == nil {
		return errors.New("settings unavailable")
	}
	st := a.store.Get()
	if !st.VoiceOn {
		return errors.New("turn Speak replies on first")
	}
	if st.VoiceEngine != "system" {
		return errors.New("the OpenAI voice engine is not ported yet; use the system voice")
	}
	a.speakQueued("This is a Eddy test reply.", st.VoiceName, st.VoiceRate)
	return nil
}

// speakQueued serializes SAPI calls so back-to-back say events do not talk
// over one another.
func (a *App) speakQueued(text, voice string, rate float64) {
	go func() {
		a.speechMu.Lock()
		defer a.speechMu.Unlock()
		speakWithSystemVoice(text, voice, rate)
	}()
}

// beginTalk starts one Windows speech-recognition pass on the hold key.
// Recognizing already ends at the utterance (or its timeout), so key-up is a
// no-op; the next press is ignored while one pass is still running.
func (a *App) beginTalk() {
	a.talkMu.Lock()
	if a.talkBusy {
		a.talkMu.Unlock()
		return
	}
	a.talkBusy = true
	a.talkMu.Unlock()
	go func() {
		defer func() { a.talkMu.Lock(); a.talkBusy = false; a.talkMu.Unlock() }()
		lang := ""
		if a.store != nil {
			lang = a.store.Get().VoiceLanguage
		}
		text, err := recognizeSpeechOnce(lang)
		if err != nil || strings.TrimSpace(text) == "" {
			return
		}
		_, _ = a.Submit(strings.TrimSpace(text))
	}()
}

func speechStateRows(ms []pybridge.SpeechModelStatus) []SpeechModelState {
	out := make([]SpeechModelState, 0, len(ms))
	for _, m := range ms {
		out = append(out, SpeechModelState{ID: m.ID, Installed: m.Installed, Problem: m.Problem})
	}
	return out
}

// InstallSpeechModel downloads one of the reference local speech models using
// local_speech.install (pinned Hugging Face revision, per-file SHA-256). It
// runs on a separate Python bridge process so the planner stays responsive.
// The model weights go to the user's ~/.eddy/models, never into the app.
func (a *App) InstallSpeechModel(spec string) error {
	a.speechInstallMu.Lock()
	defer a.speechInstallMu.Unlock()
	allowed := false
	for _, m := range optionList().SpeechModels {
		if m.ID == spec {
			allowed = true
			break
		}
	}
	if !allowed {
		return errors.New("unknown speech model: " + spec)
	}
	py, script := bundledPython(), bundledFile("python/eddy_pybridge.py")
	if py == "" || script == "" {
		return errors.New("bundled Python runtime is unavailable")
	}
	var env []string
	if a.secrets != nil {
		env = pythonBridgeEnv(nil, a.secrets)
	} else {
		env = os.Environ()
	}
	c, err := pybridge.Start(py, script, env)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if err := c.Ping(ctx); err != nil {
		return err
	}
	if ms, err := c.SpeechStatus(ctx); err == nil {
		a.mu.Lock()
		a.speechModels = speechStateRows(ms)
		a.mu.Unlock()
		for _, m := range ms {
			if m.ID == spec && m.Installed {
				return nil
			}
		}
	}
	if _, err := c.SpeechInstall(ctx, spec); err != nil {
		return err
	}
	sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
	if ms, err := c.SpeechStatus(sctx); err == nil {
		a.mu.Lock()
		a.speechModels = speechStateRows(ms)
		a.mu.Unlock()
	}
	scancel()
	return nil
}
