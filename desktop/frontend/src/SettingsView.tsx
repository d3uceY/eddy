import { useState } from "react";
import type { MemoryContents, OptionList, Settings, SpeechModelState } from "./types";
import { Check, Field, NumberField, RangeField, Section, SelectField, TextField } from "./components";

type Pane = "general" | "voice" | "models" | "safety" | "shortcuts" | "privacy" | "about";
const PANES: { id: Pane; label: string }[] = [
  { id: "general", label: "General" }, { id: "voice", label: "Voice" }, { id: "models", label: "Models" },
  { id: "safety", label: "Safety" }, { id: "shortcuts", label: "Shortcuts" }, { id: "privacy", label: "Privacy" },
  { id: "about", label: "About" },
];

interface Props {
  draft: Settings;
  options: OptionList;
  keyPresent: Record<string, boolean>;
  version: string;
  configPath: string;
  memory: MemoryContents;
  onClearMemory: () => Promise<void>;
  onTestVoice: () => Promise<void>;
  speechModels: SpeechModelState[];
  onInstallSpeechModel: (spec: string) => Promise<void>;
  onChange: (next: Settings) => void;
  onSaveKey: (account: string, value: string) => Promise<void>;
  onClearKey: (account: string) => Promise<void>;
  onAddNote: (appName: string, note: string) => Promise<void>;
  onRemoveNotes: (appName: string) => Promise<void>;
  onRunOnboarding: () => void;
  onReset: () => void;
  onDiagnostic: () => Promise<string>;
}

export default function SettingsView(props: Props) {
  const { draft, options, keyPresent, onChange } = props;
  const [pane, setPane] = useState<Pane>("general");
  const [account, setAccount] = useState(options.key_accounts[0] ?? "OPENAI_API_KEY");
  const [keyValue, setKeyValue] = useState("");
  const [noteApp, setNoteApp] = useState("");
  const [noteText, setNoteText] = useState("");
  const [report, setReport] = useState("");
  const [speechBusy, setSpeechBusy] = useState("");
  const installSpeech = async (id: string) => { setSpeechBusy(id); try { await props.onInstallSpeechModel(id); } finally { setSpeechBusy(""); } };

  const set = <K extends keyof Settings>(key: K, value: Settings[K]) => onChange({ ...draft, [key]: value });
  const modeOptions = options.modes.filter((m) => m !== "drive" || draft.drive_consent).map((m) => ({ value: m, label: m }));
  const providerOptions = options.providers.map((p) => ({ value: p.name, label: p.name }));

  const brain = (
    <>
      <TextField label="Brain URL" value={draft.brain_url} onChange={(v) => set("brain_url", v)} hint="ws://127.0.0.1:8765/v1/session — loopback only in this preview." />
      <Check label="Start the brain automatically" checked={draft.auto_start_brain} onChange={(v) => set("auto_start_brain", v)} hint="When on, Eddy starts its Go server and Rust sidecar at launch." />
      <SelectField label="Provider" value={draft.provider} options={providerOptions} onChange={(name) => {
        const p = options.providers.find((x) => x.name === name);
        onChange({ ...draft, provider: name, model: p?.default_model ?? draft.model });
      }} />
      <TextField label="Model" value={draft.model} onChange={(v) => set("model", v)} />
      <p className="hint">{options.providers.find((p) => p.name === draft.provider)?.key_hint} · This phase ships the offline Demo planner only.</p>
    </>
  );

  const safety = (
    <>
      <Check label="Ask before sending, deleting, paying or entering a password" checked={draft.confirm_risky} onChange={(v) => set("confirm_risky", v)} hint="Off: it still asks before quitting an app or closing a window or tab." />
      <NumberField label="Countdown (seconds)" value={draft.countdown} min={1} max={10} onChange={(v) => set("countdown", Math.min(10, Math.max(1, v || 1)))} hint="How long a confirmation waits. If you do not choose Now, Eddy does not do it." />
      <Check label="Allow Drive mode" checked={draft.drive_consent} onChange={(v) => set("drive_consent", v)} hint="Drive uses the real mouse and keyboard. Press Esc twice to stop." />
      <Field label="Stop"><span>Esc twice, always on</span></Field>
      <SelectField label="Pointer tolerance" value={draft.pointer_tolerance} options={options.pointer_tolerances.map((p) => ({ value: p as Settings["pointer_tolerance"], label: p }))} onChange={(v) => set("pointer_tolerance", v)} hint="Only pointer motion changes this: a click, key, scroll or drag interrupts in every tolerance." />
    </>
  );

  const voice = (
    <>
      <Section title="Voice">
        <TextField label="Microphone UID" value={draft.microphone_uid} onChange={(v) => set("microphone_uid", v)} placeholder="System default" hint="Leave blank for the system default. An unplugged choice falls back to the default." />
        <p className="hint">Format: 24 kHz mono, 40 ms chunks.</p>
      </Section>
      <Section title="Speech to text">
        <Check label="Voice stays on this PC" checked={draft.voice_local} onChange={(v) => set("voice_local", v)} hint="A loopback Whisper server turns speech into text locally; Live mode stays off while this or an on-device model is selected." />
        <SelectField label="Language" value={draft.voice_language} options={options.voice_languages.map((l) => ({ value: l.code, label: l.name }))} onChange={(v) => set("voice_language", v)} hint="The language you speak. Commands stay English." />
        <SelectField label="Speech recognition" value={draft.speech_model} options={[{ value: "", label: "Cloud" }, ...options.speech_models.map((m) => ({ value: m.id, label: m.name + " (on this PC)" }))]} onChange={(v) => set("speech_model", v)} />
        <p className="hint">Models are downloaded on demand from their pinned Hugging Face revision, checked by SHA-256, and saved in the user profile. They are not part of the app.</p>
        <ul>
          {(options.speech_models ?? []).map((m) => {
            const state = (props.speechModels ?? []).find((s) => s.id === m.id);
            return (
              <li key={m.id}>{m.name} — {m.size}: {m.note}{" "}
                {state?.installed ? <strong>Ready</strong> : (
                  <button type="button" disabled={speechBusy !== ""} onClick={() => installSpeech(m.id)}>{speechBusy === m.id ? "Downloading…" : "Download"}</button>
                )}
                {state?.problem ? <span> — {state.problem}</span> : null}
              </li>
            );
          })}
        </ul>
      </Section>
      <Section title="Spoken replies">
        <Check label="Speak replies" checked={draft.voice_on} onChange={(v) => set("voice_on", v)} hint="Off by default. Answers are always written on screen." />
        <SelectField label="Voice engine" value={draft.voice_engine} options={options.voice_engines.map((e) => ({ value: e as Settings["voice_engine"], label: e === "system" ? "On this PC" : "OpenAI (cloud)" }))} onChange={(v) => set("voice_engine", v)} />
        <TextField label="Voice" value={draft.voice_name} onChange={(v) => set("voice_name", v)} placeholder="Default" hint="System voice id or an OpenAI voice: alloy, ash, coral, echo, fable, nova, onyx, sage, shimmer." />
        <RangeField label="Rate" value={draft.voice_rate} min={0} max={1} step={0.05} onChange={(v) => set("voice_rate", v)} />
        <button type="button" onClick={() => props.onTestVoice()} disabled={!draft.voice_on}>Play a test reply</button>
      </Section>
      <Section title="Live">
        <TextField label="Live provider" value={draft.live_provider} onChange={(v) => set("live_provider", v)} placeholder="gemini-live:..." hint="The Live provider is stored for parity. Live mode itself is not available in this preview." />
      </Section>
    </>
  );

  const models = (
    <>
      <Section title="Brain">{brain}</Section>
      <Section title="Safety checker (decider)">
        <TextField label="Decider" value={draft.decider} onChange={(v) => set("decider", v)} placeholder="local" hint="local = offline heuristic. openai:gpt-6-luna = hosted OpenAI Decisions API. structured:<provider spec> = JSON decision via any bundled provider. jev[:model] / nemotron[:model] = TypeSafe/NVIDIA System One. gemini-decision[:model] / gemini:<model> = Google Gemini Decisions." />
      </Section>
      <Section title="API keys">
        <SelectField label="Key" value={account} options={options.key_accounts.map((a) => ({ value: a, label: a }))} onChange={(v) => { setAccount(v); setKeyValue(""); }} />
        {keyPresent[account] ? (
          <>
            <p>Saved — encrypted with Windows DPAPI in the separate secrets file, not in config.json.</p>
            <button type="button" onClick={() => props.onClearKey(account)}>Clear saved key</button>
          </>
        ) : (
          <>
            <TextField label="Paste the key" type="password" value={keyValue} onChange={setKeyValue} placeholder="Paste the key" />
            <button type="button" disabled={!keyValue.trim()} onClick={async () => { await props.onSaveKey(account, keyValue); setKeyValue(""); }}>Save</button>
          </>
        )}
        <p className="hint">Keys are never written to config.json. Hosted planners use the bundled Python provider bridge with only the selected provider key; the offline Demo needs no key.</p>
      </Section>
    </>
  );

  const general = (
    <>
      <Section title="Behaviour">
        <SelectField label="Input mode" value={draft.mode} options={modeOptions} onChange={(v) => set("mode", v)} hint="Dry-run plans and posts nothing. Background acts only in one target app. Drive uses the real mouse and keyboard. Guide explains and points, never acts." />
        <RangeField label="Speed" value={draft.speed} min={0} max={1} step={0.5} onChange={(v) => set("speed", v)} hint="Careful waits for the screen to settle after every step." />
        <Check label="Show the buddy" checked={draft.show_buddy} onChange={(v) => set("show_buddy", v)} />
        <Check label="Follow my cursor when idle" checked={draft.follow_cursor} onChange={(v) => set("follow_cursor", v)} />
      </Section>
      <Section title="Drawing on screen">
        <Check label="Let Eddy draw on my screen" checked={draft.drawing_on} onChange={(v) => set("drawing_on", v)} hint="Boxes, arrows, numbered steps, notes and written answers. Esc clears them." />
        <Check label="Let the model see its drawings" checked={draft.drawings_visible} onChange={(v) => set("drawings_visible", v)} />
        <SelectField label="Pointer speed" value={draft.cursor_speed} options={options.cursor_speeds.map((s) => ({ value: s as Settings["cursor_speed"], label: s }))} onChange={(v) => set("cursor_speed", v)} />
      </Section>
      <Section title="Startup">
        <Check label="Open Eddy at login" checked={draft.launch_at_login} onChange={(v) => set("launch_at_login", v)} />
        <Check label="Check for updates once a day" checked={draft.update_daily} onChange={(v) => set("update_daily", v)} hint="Off by default. Updates are not implemented in this preview." />
      </Section>
      <Section title="Safety">{safety}</Section>
      <Section title="Brain">{brain}</Section>
      <Section title="Setup"><button type="button" onClick={props.onRunOnboarding}>Run onboarding again</button></Section>
    </>
  );

  const shortcuts = (
    <Section title="Keys">
      <TextField label="Push to talk (hold)" value={draft.shortcuts.talk} onChange={(v) => set("shortcuts", { ...draft.shortcuts, talk: v })} />
      <TextField label="Open the command box" value={draft.shortcuts.open} onChange={(v) => set("shortcuts", { ...draft.shortcuts, open: v })} placeholder="Ctrl+Shift+Space" />
      <Field label="Stop everything"><span>Esc Esc</span></Field>
      <TextField label="Also stop with" value={draft.shortcuts.stop} onChange={(v) => set("shortcuts", { ...draft.shortcuts, stop: v })} placeholder="Not set" />
      <Field label="Confirm / cancel"><span>Return / Esc</span></Field>
      <button type="button" onClick={() => set("shortcuts", { ...draft.shortcuts, talk: "Ctrl+Space" })}>Restore Ctrl+Space</button>
      <button type="button" onClick={() => set("shortcuts", { ...draft.shortcuts, open: "Ctrl+Shift+Space" })}>Restore Ctrl+Shift+Space</button>
      <p className="hint">Esc twice always stops everything and cannot be changed. Open and Stop shortcuts are registered globally while Eddy runs. Closing the window hides it to the tray; the Open shortcut or tray menu brings it back. Hold-to-talk starts one Windows System.Speech dictation pass; the recognized text is submitted as a task.</p>
    </Section>
  );

  const notes = draft.app_notes ?? {};
  const privacy = (
    <>
      <Section title="What leaves your PC">
        <SelectField label="Share" value={draft.capture_mode} options={[{ value: "screen", label: "Whole screen" }, { value: "app", label: "Private mode: one app" }]} onChange={(v) => set("capture_mode", v as Settings["capture_mode"])} />
        {draft.capture_mode === "app" && <TextField label="App to share" value={draft.private_app} onChange={(v) => set("private_app", v)} placeholder="e.g. notepad" />}
        <p className="hint">Private mode streams only that app's windows, blacking out the rest; Eddy reads and acts in that app only.</p>
      </Section>
      <Section title="What the model sees">
        <Check label="Let the model see Eddy" checked={draft.let_model_see_eddy} onChange={(v) => set("let_model_see_eddy", v)} hint="Off: Eddy's windows are hidden from capture by the Windows client." />
        <Check label="Use the Rust Windows client for real screen capture" checked={draft.use_rust_client} onChange={(v) => set("use_rust_client", v)} hint="On: each Run starts the Rust Windows capture/input client against the local Go brain. Frames stay on this PC. Off: the offline Demo client sends only a generated frame." />
        <Check label="Remember my recent tasks and preferences" checked={draft.memory_enabled} onChange={(v) => set("memory_enabled", v)} hint="Recent tasks and stated preferences are stored locally in memory.json and sent only in the planner prompt." />
        {(props.memory.tasks.length > 0 || props.memory.preferences.length > 0) ? (
          <div className="note-group">
            <strong>Stored memory</strong>
            <ul>
              {props.memory.preferences.map((e, i) => <li key={"pref" + i}>Preference: {e.text}</li>)}
              {props.memory.tasks.map((e, i) => <li key={"task" + i}>Task: {e.text}</li>)}
            </ul>
            <button type="button" onClick={() => props.onClearMemory()}>Clear memory</button>
          </div>
        ) : <p className="hint">No remembered tasks or preferences.</p>}
      </Section>
      <Section title="Notes for one app">
        <p className="hint">Notes are sent only while that app is the one Eddy works in or the one in front. They never turn confirmations off.</p>
        {Object.entries(notes).length === 0 && <p>No app notes.</p>}
        {Object.entries(notes).sort(([a], [b]) => a.localeCompare(b)).map(([appName, list]) => (
          <div className="note-group" key={appName}>
            <strong>{appName}</strong>
            <ul>{(list ?? []).map((n, i) => <li key={i}>{n}</li>)}</ul>
            <button type="button" onClick={() => props.onRemoveNotes(appName)}>Remove all notes</button>
          </div>
        ))}
        <TextField label="App" value={noteApp} onChange={setNoteApp} placeholder="App name (for example Notepad)" />
        <TextField label="Note" value={noteText} onChange={setNoteText} placeholder="One line, up to 200 characters" />
        <button type="button" disabled={!noteApp.trim() || !noteText.trim()} onClick={async () => { await props.onAddNote(noteApp, noteText); setNoteText(""); }}>Add note</button>
      </Section>
      <Section title="Permissions">
        <p>Screen capture, UI Automation and input hooks are provided by the Rust Windows client. This preview uses the in-process Demo client and does not capture the screen. Windows itself does not use macOS Screen Recording or Accessibility prompts.</p>
      </Section>
    </>
  );

  const about = (
    <>
      <Section title="Eddy">
        <p><strong>Eddy {props.version}</strong> — Windows port, open source, model-agnostic.</p>
        <p className="hint">Config: {props.configPath || "(unavailable)"}</p>
      </Section>
      <Section title="Something not working?">
        <button type="button" onClick={async () => { const r = await props.onDiagnostic(); setReport(r); try { await navigator.clipboard.writeText(r); } catch { /* clipboard can be unavailable */ } }}>Copy a report</button>
        {report ? <pre className="report">{report}</pre> : <p className="hint">Copies versions, paths, status and counts — never API keys.</p>}
      </Section>
      <Section title="Window">
        <button type="button" onClick={props.onReset}>Reset settings</button>
        <p className="hint">Closing the window hides Eddy. Launch it again to show the same window; use Quit to stop the brain and sidecar.</p>
      </Section>
    </>
  );

  return (
    <div className="settings-layout">
      <nav className="settings-nav" aria-label="Settings sections">
        {PANES.map((p) => <button type="button" key={p.id} className={pane === p.id ? "active" : ""} onClick={() => setPane(p.id)}>{p.label}</button>)}
      </nav>
      <div className="settings-pane">
        <h2>{PANES.find((p) => p.id === pane)?.label}</h2>
        {pane === "general" && general}
        {pane === "voice" && voice}
        {pane === "models" && models}
        {pane === "safety" && <Section title="Safety">{safety}</Section>}
        {pane === "shortcuts" && shortcuts}
        {pane === "privacy" && privacy}
        {pane === "about" && about}
      </div>
    </div>
  );
}