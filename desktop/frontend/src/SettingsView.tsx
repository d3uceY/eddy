import { useEffect, useRef, useState } from "react";
import type { MemoryContents, OptionList, Settings, SpeechModelState } from "./types";
import { Button, CursorMark, GroupCard, Icon, type IconName, KeyCap, RangeControl, SelectPill, SpecRow, Toggle } from "./components";

type Pane = "general" | "voice" | "models" | "safety" | "shortcuts" | "privacy" | "about";
const PANES: { id: Pane; label: string; icon: IconName }[] = [
  { id: "general", label: "General", icon: "settings" },
  { id: "voice", label: "Voice", icon: "microphone" },
  { id: "models", label: "Models", icon: "cpu" },
  { id: "safety", label: "Safety", icon: "shieldCheck" },
  { id: "shortcuts", label: "Shortcuts", icon: "keyboard" },
  { id: "privacy", label: "Privacy", icon: "eyeOff" },
  { id: "about", label: "About", icon: "info" },
];
const COPY: Record<Pane, { title: string; sub: string }> = {
  general: { title: "General", sub: "How Eddy acts day to day." },
  voice: { title: "Voice", sub: "How Eddy listens and speaks." },
  models: { title: "Models", sub: "Choose how Eddy thinks." },
  safety: { title: "Safety", sub: "Decide what Eddy can do on its own." },
  shortcuts: { title: "Shortcuts", sub: "Keys for talking, opening the box and stopping." },
  privacy: { title: "Privacy", sub: "What Eddy sees and what it remembers." },
  about: { title: "About", sub: "Version and app info." },
};
const SPEECH_NOTES: Record<string, string> = {
  "parakeet:v3": "Recommended.",
  "canary:180m-flash": "Fast. Fewer languages.",
  "whisper:small": "Lightweight. 99 languages.",
  "whisper:turbo": "Accurate. Uses more memory.",
};
function nice(value: string): string { return value ? value[0].toUpperCase() + value.slice(1) : value; }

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
  busy: boolean;
  onSave: () => void;
}

export default function SettingsView(props: Props) {
  const { draft, options, onChange, keyPresent } = props;
  const [pane, setPane] = useState<Pane>("general");
  const paneRef = useRef<HTMLElement>(null);
  const [account, setAccount] = useState(options.key_accounts[0] ?? "OPENAI_API_KEY");
  const [keyValue, setKeyValue] = useState("");
  const [noteApp, setNoteApp] = useState("");
  const [noteText, setNoteText] = useState("");
  const [report, setReport] = useState("");
  const [speechBusy, setSpeechBusy] = useState("");
  const installSpeech = async (id: string) => { setSpeechBusy(id); try { await props.onInstallSpeechModel(id); } finally { setSpeechBusy(""); } };
  useEffect(() => { paneRef.current?.scrollTo({ top: 0 }); }, [pane]);
  const set = <K extends keyof Settings>(key: K, value: Settings[K]) => onChange({ ...draft, [key]: value });
  const modeOptions = options.modes.filter((m) => m !== "drive" || draft.drive_consent).map((m) => ({ value: m as Settings["mode"], label: nice(m) }));
  const providerOptions = options.providers.map((p) => ({ value: p.name, label: p.name }));
  const countdownOptions = Array.from({ length: 10 }, (_, i) => ({ value: String(i + 1), label: `${i + 1} sec` }));
  const languageOptions = options.voice_languages.map((l) => ({ value: l.code, label: l.name }));
  const speechOptions = [{ value: "", label: "Cloud" }, ...options.speech_models.map((m) => ({ value: m.id, label: m.name }))];
  const voiceEngineOptions: { value: Settings["voice_engine"]; label: string }[] = options.voice_engines.map((e) => ({ value: e as Settings["voice_engine"], label: e === "system" ? "On this PC" : "OpenAI (cloud)" }));
  const pointerOptions = options.pointer_tolerances.map((p) => ({ value: p as Settings["pointer_tolerance"], label: nice(p) }));
  const cursorSpeedOptions = options.cursor_speeds.map((s) => ({ value: s as Settings["cursor_speed"], label: nice(s) }));
  const notes = draft.app_notes ?? {};
  const isDemo = draft.provider === "Demo";
  const providerHint = options.providers.find((p) => p.name === draft.provider)?.key_hint ?? "";

  const safetyRows = (<>
    <SpecRow icon="shieldCheck" label="Ask before risky actions" hint="Sending, deleting, paying or entering a password." control={<Toggle checked={draft.confirm_risky} onChange={(v) => set("confirm_risky", v)} label="Ask before risky actions" />} />
    <SpecRow icon="clock" label="Wait time" hint="How long Eddy waits for your answer." control={<SelectPill ariaLabel="Wait time" value={String(draft.countdown)} options={countdownOptions} onChange={(v) => set("countdown", Number(v))} />} />
    <SpecRow icon="shieldCheck" label="Allow Drive mode" hint="Uses your real mouse and keyboard." control={<Toggle checked={draft.drive_consent} onChange={(v) => set("drive_consent", v)} label="Allow Drive mode" />} />
    <SpecRow icon="pointer" label="Stop everything" hint="Always on." control={<span className="keys"><KeyCap>Esc</KeyCap><KeyCap>Esc</KeyCap></span>} />
    <SpecRow icon="mouse" label="Pointer tolerance" hint="How much your pointer can move before Eddy pauses." control={<SelectPill ariaLabel="Pointer tolerance" value={draft.pointer_tolerance} options={pointerOptions} onChange={(v) => set("pointer_tolerance", v)} />} />
  </>);

  const general = (
    <div className="pane-body">
      <div className="gen-grid">
        <div className="gen-col">
          <GroupCard title="Behaviour" icon="settings">
            <SpecRow icon="pointer" label="Input mode" hint="Shows each step. Nothing is clicked." control={<SelectPill ariaLabel="Input mode" value={draft.mode} options={modeOptions} onChange={(v) => set("mode", v)} />} />
            <SpecRow icon="clock" label="Speed" hint="How long Eddy waits after each step." control={<RangeControl value={draft.speed} onChange={(v) => set("speed", v)} min={0} max={1} step={0.5} label="Speed" format={(v) => v.toFixed(1)} />} />
            <SpecRow icon="eye" label="Show the buddy" hint="Keep Eddy's cursor visible." control={<Toggle checked={draft.show_buddy} onChange={(v) => set("show_buddy", v)} label="Show the buddy" />} />
            <SpecRow icon="mouse" label="Follow my cursor when idle" control={<Toggle checked={draft.follow_cursor} onChange={(v) => set("follow_cursor", v)} label="Follow my cursor when idle" />} />
          </GroupCard>
          <GroupCard title="Drawing on screen" icon="pen">
            <SpecRow icon="pen" label="Let Eddy draw on my screen" hint="Boxes, arrows and notes stay until Esc." control={<Toggle checked={draft.drawing_on} onChange={(v) => set("drawing_on", v)} label="Let Eddy draw on my screen" />} />
            <SpecRow icon="eye" label="Let Eddy see its drawings" control={<Toggle checked={draft.drawings_visible} onChange={(v) => set("drawings_visible", v)} label="Let Eddy see its drawings" />} />
            <SpecRow icon="pointer" label="Pointer speed" control={<SelectPill ariaLabel="Pointer speed" value={draft.cursor_speed} options={cursorSpeedOptions} onChange={(v) => set("cursor_speed", v)} />} />
          </GroupCard>
        </div>
        <div className="gen-col">
          <GroupCard title="Safety" icon="shieldCheck">{safetyRows}</GroupCard>
          <GroupCard title="Startup" icon="power">
            <SpecRow icon="power" label="Open Eddy at login" control={<Toggle checked={draft.launch_at_login} onChange={(v) => set("launch_at_login", v)} label="Open Eddy at login" />} />
          </GroupCard>
          <GroupCard title="Setup" icon="refresh">
            <div className="setup-line"><strong>Need the steps again?</strong><Button tone="quiet" onClick={props.onRunOnboarding}>Run setup again</Button></div>
          </GroupCard>
        </div>
      </div>
    </div>
  );

  const voice = (
    <div className="pane-body">
      <div className="voice-grid">
        <div className="voice-col">
          <GroupCard title="Microphone" icon="microphone">
            <SpecRow icon="microphone" label="Device" hint="Leave blank for the default." control={<input className="field-input" aria-label="Device" placeholder="System default" value={draft.microphone_uid} onChange={(e) => set("microphone_uid", e.target.value)} />} />
          </GroupCard>
          <GroupCard title="Speech to text" icon="microphone">
            <SpecRow icon="lock" label="Voice stays on this PC" control={<Toggle checked={draft.voice_local} onChange={(v) => set("voice_local", v)} label="Voice stays on this PC" />} />
            <SpecRow icon="list" label="Language" hint="The language you speak." control={<SelectPill ariaLabel="Language" value={draft.voice_language} options={languageOptions} onChange={(v) => set("voice_language", v)} />} />
            <SpecRow icon="cloud" label="Speech recognition" hint="Choose how speech becomes text." control={<SelectPill ariaLabel="Speech recognition" value={draft.speech_model} options={speechOptions} onChange={(v) => set("speech_model", v)} />} />
            <div className="speech-models">
              <div className="speech-models-head"><span className="kicker">Speech models</span></div>
              <div className="speech-grid">
                {options.speech_models.map((m) => {
                  const state = props.speechModels.find((s) => s.id === m.id);
                  return (
                    <div className="speech-model" key={m.id}>
                      <div className="speech-top"><span className="speech-name">{m.name}</span><span className="speech-size">{m.size}</span></div>
                      <p>{SPEECH_NOTES[m.id] ?? m.note}</p>
                      {state?.problem ? <p className="speech-problem">{state.problem}</p> : null}
                      <div className="speech-foot">{state?.installed ? <span className="speech-ready"><i />Ready</span> : <button type="button" className="mini-link" disabled={speechBusy !== ""} onClick={() => installSpeech(m.id)}>{speechBusy === m.id ? "Downloading..." : "Download"}</button>}</div>
                    </div>
                  );
                })}
              </div>
            </div>
          </GroupCard>
        </div>
        <div className="voice-col">
          <GroupCard title="Spoken replies" icon="volume">
            <SpecRow icon="volume" label="Speak replies" hint="Read answers aloud. They always appear on screen." control={<Toggle checked={draft.voice_on} onChange={(v) => set("voice_on", v)} label="Speak replies" />} />
            <SpecRow icon="cpu" label="Where replies play" control={<SelectPill ariaLabel="Where replies play" value={draft.voice_engine} options={voiceEngineOptions} onChange={(v) => set("voice_engine", v)} />} />
            <SpecRow icon="microphone" label="Voice" hint="Leave blank for the default voice." control={<input className="field-input" aria-label="Voice" placeholder="Default" value={draft.voice_name} onChange={(e) => set("voice_name", e.target.value)} />} />
            <SpecRow icon="clock" label="Rate" control={<RangeControl value={draft.voice_rate} onChange={(v) => set("voice_rate", v)} min={0} max={1} step={0.05} label="Rate" format={(v) => v.toFixed(2)} />} />
            <div className="test-reply">{draft.voice_on ? null : <span>Turn Speak replies on to try it.</span>}<Button tone="quiet" disabled={!draft.voice_on} onClick={() => { void props.onTestVoice(); }}>Play a test reply</Button></div>
          </GroupCard>
          <GroupCard title="Live" icon="sun"><p className="live-note">Live mode is not available yet.</p></GroupCard>
        </div>
      </div>
    </div>
  );

  const models = (
    <div className="pane-body">
      <div className="models-simple">
        <GroupCard title="Planner" icon="cpu">
          <div className="model-choice">
            <span className="model-mark"><CursorMark size="md" /></span>
            <div className="model-name"><h2>{draft.provider}</h2><p>{isDemo ? "Try it without a key." : providerHint || "Using your planner."}</p></div>
            <SelectPill ariaLabel="Planner" value={draft.provider} options={providerOptions} onChange={(name) => { const p = options.providers.find((x) => x.name === name); onChange({ ...draft, provider: name, model: p?.default_model ?? draft.model }); }} />
          </div>
          <div className="model-check"><Icon name="check" size={18} /><span>{isDemo ? "Shows what Eddy would do. It never clicks or types." : `Using ${draft.model}.`}</span></div>
        </GroupCard>
        <details className="advanced">
          <summary>Advanced settings</summary>
          <div className="advanced-body">
            <div className="advanced-grid">
              <GroupCard title="Connection" icon="server">
                <SpecRow icon="server" label="Brain URL" control={<input className="field-input mono" aria-label="Brain URL" value={draft.brain_url} onChange={(e) => set("brain_url", e.target.value)} />} />
                <SpecRow icon="power" label="Start the brain automatically" control={<Toggle checked={draft.auto_start_brain} onChange={(v) => set("auto_start_brain", v)} label="Start the brain automatically" />} />
                <SpecRow icon="cpu" label="Model" control={<input className="field-input" aria-label="Model" value={draft.model} onChange={(e) => set("model", e.target.value)} />} />
                <SpecRow icon="shieldCheck" label="Decider" control={<input className="field-input" aria-label="Decider" placeholder="local" value={draft.decider} onChange={(e) => set("decider", e.target.value)} />} />
              </GroupCard>
              <GroupCard title="API keys" icon="key">
                <div className="api-body">
                  <div><div className="api-field-label">Account</div><SelectPill ariaLabel="Key account" value={account} options={options.key_accounts.map((a) => ({ value: a, label: a }))} onChange={(v) => { setAccount(v); setKeyValue(""); }} /></div>
                  {keyPresent[account] ? (
                    <div className="api-saved"><span className="dot good" /><span>Saved on this PC.</span><button type="button" className="textlink" onClick={() => { void props.onClearKey(account); }}>Clear saved key</button></div>
                  ) : (
                    <div><div className="api-field-label">Key</div><div className="api-form-row"><input type="password" className="field-input" aria-label="Key" placeholder="Paste the key" value={keyValue} onChange={(e) => setKeyValue(e.target.value)} /><Button disabled={!keyValue.trim()} onClick={async () => { await props.onSaveKey(account, keyValue); setKeyValue(""); }}>Save</Button></div></div>
                  )}
                  <p className="api-note">Stored on this PC. Never included in a report.</p>
                  {props.configPath ? <p className="api-config">{props.configPath}</p> : null}
                </div>
              </GroupCard>
            </div>
          </div>
        </details>
      </div>
    </div>
  );

  const safety = (
    <div className="pane-body">
      <div className="safety-grid">
        <div className="safety-main"><GroupCard title="Rules" icon="shieldCheck">{safetyRows}</GroupCard></div>
        <aside className="stop-card">
          <span className="kicker">Quick stop</span>
          <div className="stop-keys"><KeyCap>Esc</KeyCap><KeyCap>Esc</KeyCap></div>
          <h2>Esc twice stops everything.</h2>
          <p>In every mode. From any app.</p>
        </aside>
      </div>
    </div>
  );

  const shortcuts = (
    <div className="pane-body">
      <div className="shortcuts-grid">
        <div className="shortcuts-main">
          <GroupCard title="Keys" icon="keyboard">
            <SpecRow icon="keyboard" label="Push to talk (hold)" control={<input className="shortcut-input" style={{ width: `${Math.max(11, draft.shortcuts.talk.length + 2)}ch` }} aria-label="Push to talk" value={draft.shortcuts.talk} onChange={(e) => set("shortcuts", { ...draft.shortcuts, talk: e.target.value })} />} />
            <SpecRow icon="list" label="Open the command box" control={<input className="shortcut-input" style={{ width: `${Math.max(17, draft.shortcuts.open.length + 2)}ch` }} aria-label="Open the command box" value={draft.shortcuts.open} onChange={(e) => set("shortcuts", { ...draft.shortcuts, open: e.target.value })} placeholder="Ctrl+Shift+Space" />} />
            <SpecRow icon="shieldCheck" label="Stop everything" hint="Always on." control={<span className="keys"><KeyCap>Esc</KeyCap><KeyCap>Esc</KeyCap></span>} />
            <SpecRow icon="power" label="Also stop with" control={<input className="shortcut-input" style={{ width: `${Math.max(9, (draft.shortcuts.stop || "Not set").length + 2)}ch` }} aria-label="Also stop with" value={draft.shortcuts.stop} onChange={(e) => set("shortcuts", { ...draft.shortcuts, stop: e.target.value })} placeholder="Not set" />} />
            <SpecRow icon="check" label="Confirm / cancel" control={<span className="keys"><KeyCap>Return</KeyCap><span className="slash">/</span><KeyCap>Esc</KeyCap></span>} />
            <div className="shortcut-actions"><Button tone="ghost" onClick={() => set("shortcuts", { ...draft.shortcuts, talk: "Ctrl+Space" })}>Restore Ctrl+Space</Button><Button tone="ghost" onClick={() => set("shortcuts", { ...draft.shortcuts, open: "Ctrl+Shift+Space" })}>Restore Ctrl+Shift+Space</Button></div>
          </GroupCard>
        </div>
        <aside className="shortcut-help">
          <p className="kicker">Good to know</p>
          <h2>Closing the window doesn’t stop the shortcuts.</h2>
          <p>Eddy moves to the tray. Use the Open shortcut or the tray menu to bring it back.</p>
        </aside>
      </div>
    </div>
  );

  const privacy = (
    <div className="pane-body">
      <div className="privacy-grid">
        <div className="privacy-col">
          <GroupCard title="What leaves your PC" icon="eye">
            <SpecRow icon="screen" label="Share" hint="Private mode shares only one app." control={<SelectPill ariaLabel="Share" value={draft.capture_mode} options={[{ value: "screen", label: "Whole screen" }, { value: "app", label: "Private mode: one app" }]} onChange={(v) => set("capture_mode", v as Settings["capture_mode"])} />} />
            {draft.capture_mode === "app" ? <SpecRow icon="screen" label="App to share" control={<input className="field-input" aria-label="App to share" value={draft.private_app} onChange={(e) => set("private_app", e.target.value)} placeholder="e.g. Notepad" />} /> : null}
          </GroupCard>
          <GroupCard title="What Eddy can see" icon="eyeOff">
            <SpecRow icon="eyeOff" label="Show Eddy its own window" hint="Off: Eddy's window stays hidden." control={<Toggle checked={draft.let_model_see_eddy} onChange={(v) => set("let_model_see_eddy", v)} label="Show Eddy its own window" />} />
            <SpecRow icon="screen" label="See my screen in real time" hint="Only while a task runs. Stays on this PC." control={<Toggle checked={draft.use_rust_client} onChange={(v) => set("use_rust_client", v)} label="See my screen in real time" />} />
            <SpecRow icon="history" label="Remember my recent tasks and preferences" control={<Toggle checked={draft.memory_enabled} onChange={(v) => set("memory_enabled", v)} label="Remember my recent tasks and preferences" />} />
            {(props.memory.tasks.length > 0 || props.memory.preferences.length > 0) ? (
              <div className="memory-box">
                <div className="memory-head"><strong>Stored memory</strong><button type="button" className="textlink" onClick={() => { void props.onClearMemory(); }}>Clear memory</button></div>
                <ul className="memory-list">
                  {props.memory.preferences.map((e, i) => <li key={"pref" + i}><span className="memory-kind">Preference</span><span>{e.text}</span></li>)}
                  {props.memory.tasks.map((e, i) => <li key={"task" + i}><span className="memory-kind">Task</span><span>{e.text}</span></li>)}
                </ul>
              </div>
            ) : <p className="memory-empty">No remembered tasks or preferences.</p>}
          </GroupCard>
        </div>
        <div className="privacy-col">
          <GroupCard title="Notes for one app" icon="list">
            <div className="notes-body">
              <p className="notes-intro">Notes apply in that app only. They never turn off confirmations.</p>
              {Object.entries(notes).length === 0 ? <p className="notes-empty">No notes yet.</p> : Object.entries(notes).sort(([a], [b]) => a.localeCompare(b)).map(([appName, list]) => (
                <div className="note-card" key={appName}>
                  <div className="note-head"><span className="note-title">{appName}</span><button type="button" className="textlink" onClick={() => { void props.onRemoveNotes(appName); }}>Remove all notes</button></div>
                  <ul>{(list ?? []).map((n, i) => <li key={i}>{n}</li>)}</ul>
                </div>
              ))}
              <div className="note-form">
                <label className="note-field"><span>App</span><input className="field-input" aria-label="App" placeholder="e.g. Notepad" value={noteApp} onChange={(e) => setNoteApp(e.target.value)} /></label>
                <label className="note-field"><span>Note</span><input className="field-input" aria-label="Note" placeholder="One line, up to 200 characters" value={noteText} onChange={(e) => setNoteText(e.target.value)} /></label>
              </div>
              <div className="note-add"><button type="button" className="textlink" disabled={!noteApp.trim() || !noteText.trim()} onClick={async () => { await props.onAddNote(noteApp, noteText); setNoteText(""); }}>Add note</button><span className="note-help">Notes stay on this PC.</span></div>
            </div>
          </GroupCard>
        </div>
      </div>
    </div>
  );

  const about = (
    <div className="pane-body">
      <div className="about-grid">
        <section className="about-hero">
          <div className="about-brand"><div className="about-mark"><CursorMark size="lg" /></div><div className="about-word"><h2>Eddy</h2><p>The cursor that does what you ask.</p></div></div>
          <p className="about-line">Turns what you ask into clicks and typing.</p>
          <div className="about-facts">
            <div className="about-fact"><span>Version</span><strong>{props.version}</strong></div>
            <div className="about-fact"><span>Platform</span><strong>Windows</strong></div>
            <div className="about-fact"><span>License</span><strong>MIT</strong></div>
          </div>
        </section>
        <div className="about-right">
          <GroupCard title="Something not working?" icon="shieldCheck">
            <div className="diag-body">
              <div className="diag-actions"><Button tone="ghost" onClick={async () => { const r = await props.onDiagnostic(); setReport(r); try { await navigator.clipboard.writeText(r); } catch { /* clipboard can be unavailable */ } }}>Copy a report</Button><span className="diag-safe"><span className="dot good" />No API keys</span></div>
              {report ? <pre className="report">{report}</pre> : null}
            </div>
          </GroupCard>
          <GroupCard title="Window" icon="screen">
            <div className="window-body"><p>Closing the window hides Eddy. Use Quit to stop it completely.</p><div className="window-actions"><Button tone="danger" onClick={props.onReset}>Reset settings</Button></div></div>
          </GroupCard>
        </div>
      </div>
    </div>
  );

  const meta = COPY[pane];
  return (
    <main className="settings-main">
      <aside className="sidebar">
        <h2 className="side-title">Settings</h2>
        <p className="side-sub">Eddy on this PC</p>
        <nav className="side-nav" aria-label="Settings sections">
          {PANES.map((p) => (
            <button type="button" key={p.id} className={`nav-item${pane === p.id ? " active" : ""}`} aria-current={pane === p.id ? "page" : undefined} onClick={() => setPane(p.id)}>
              <Icon name={p.icon} size={20} /><span>{p.label}</span>
            </button>
          ))}
        </nav>
        <div className="side-tip"><span className="kicker">Quick stop</span><div className="side-keys"><KeyCap>Esc</KeyCap><KeyCap>Esc</KeyCap></div><p>Press twice.</p></div>
      </aside>
      <section className="pane" ref={paneRef}>
        <header className="pane-head">
          <div><h1>{meta.title}</h1><p className="pane-sub">{meta.sub}</p></div>
          {pane === "about" ? null : <div className="save-box"><span className="save-note">Nothing changes until you save.</span><Button onClick={props.onSave} disabled={props.busy}>Save settings</Button></div>}
        </header>
        {pane === "general" && general}
        {pane === "voice" && voice}
        {pane === "models" && models}
        {pane === "safety" && safety}
        {pane === "shortcuts" && shortcuts}
        {pane === "privacy" && privacy}
        {pane === "about" && about}
      </section>
    </main>
  );
}
