import { useEffect, useState } from "react";
import type { Settings, Snapshot, TaskRecord } from "./types";
import { call } from "./types";
import SettingsView from "./SettingsView";
import Onboarding from "./Onboarding";
import { Button, CursorMark, Icon } from "./components";

function errMessage(e: unknown): string { return e instanceof Error ? e.message : String(e); }

const MODE_LABELS: Record<Settings["mode"], string> = {
  "dry-run": "Dry-run", background: "Background", drive: "Drive", guide: "Guide",
};
const SUGGESTIONS = ["Scroll down", "Type hello", "Open Notepad"];

function nice(value: string): string { return value ? value[0].toUpperCase() + value.slice(1) : value; }

function statusMeta(status: Snapshot["status"]): { label: string; tone: "good" | "info" | "danger" | "quiet" } {
  if (status === "connected") return { label: "Ready", tone: "good" };
  if (status === "starting") return { label: "Starting", tone: "info" };
  if (status === "unreachable") return { label: "Unreachable", tone: "danger" };
  return { label: "Off", tone: "quiet" };
}

function Topbar({ view, status, onView }: { view: "home" | "settings"; status: Snapshot["status"]; onView: (v: "home" | "settings") => void }) {
  const meta = statusMeta(status);
  return (
    <header className="topbar">
      <div className="brand"><CursorMark size="sm" /><span>Eddy</span></div>
      <nav className="topnav-track" aria-label="Main">
        <button type="button" className={`top-tab${view === "home" ? " active" : ""}`} aria-current={view === "home" ? "page" : undefined} onClick={() => onView("home")}>Home</button>
        <button type="button" className={`top-tab${view === "settings" ? " active" : ""}`} aria-current={view === "settings" ? "page" : undefined} onClick={() => onView("settings")}>Settings</button>
      </nav>
      <div className="top-right">
        <span className={`status-badge ${meta.tone}`}><i />{meta.label}</span>
        <button type="button" className="quit-btn" onClick={() => { void call("Quit"); }}><Icon name="power" size={17} /><span>Quit</span></button>
      </div>
    </header>
  );
}

function HomeView({ snap, draft, text, setText, busy, frame, onSubmit, onStop, onActivate, onLoadFrame }: {
  snap: Snapshot; draft: Settings; text: string; setText: (v: string) => void; busy: boolean; frame: string;
  onSubmit: () => void; onStop: () => void; onActivate: (id: number) => void; onLoadFrame: () => void;
}) {
  const tasks = snap.tasks ?? [];
  const connected = snap.status === "connected";
  const meta = statusMeta(snap.status);
  const statusCopy = connected
    ? draft.provider === "Demo" ? "Demo shows what Eddy would do. It never clicks or types." : `${draft.provider} is connected.`
    : snap.status === "starting" ? "Eddy is starting."
    : snap.status === "unreachable" ? "Eddy cannot reach its brain."
    : "Eddy is off.";
  return (
    <main className="home-main">
      <div className="home-left">
        <section className="request-card">
          <div className="request-top"><div><p className="kicker">Try a request</p><h1>Tell Eddy what to do.</h1></div></div>
          <textarea className="request-input" aria-label="Request" placeholder="Type a request..." value={text} onChange={(e) => setText(e.target.value)} rows={3} />
          <div className="request-suggest"><span className="request-try">Try</span>{SUGGESTIONS.map((s) => (
            <button className="prompt-chip" type="button" key={s} onClick={() => setText(s)}><span>{s}</span><span className="prompt-plus" aria-hidden="true">+</span></button>
          ))}</div>
          <div className="request-foot">
            <span className="mode-note"><i className="dot blue" />{MODE_LABELS[draft.mode]} is on</span>
            <div className="request-actions"><Button onClick={onSubmit} disabled={busy || !text.trim()}>Run</Button><Button tone="ghost" onClick={onStop} disabled={busy}>Stop</Button></div>
          </div>
        </section>
        <section className="screen-card">
          <div className="screen-top"><div><p className="kicker">Screen</p><h2>Preview</h2></div><Button tone="ghost" onClick={onLoadFrame}>Show screen</Button></div>
          {frame ? (
            <div className="screen-preview"><img className="screen-image" alt="Latest screen preview" src={"data:image/jpeg;base64," + frame} /><p className="screen-caption">Frame #{snap.frame_seq}{snap.label ? " · " + snap.label : ""}</p></div>
          ) : (
            <div className="screen-empty"><span className="screen-tile"><Icon name="screen" /></span><div><strong>Nothing here yet</strong><p>Press Show screen.</p></div></div>
          )}
        </section>
      </div>
      <div className="home-right">
        <section className="status-card">
          <div className="card-head"><div><p className="kicker">Status</p><h2>{connected ? "Ready to help" : meta.label}</h2></div></div>
          <p className="status-copy">{statusCopy}</p>
        </section>
        <section className="tasks-card">
          <div className="tasks-head"><div><p className="kicker">Tasks</p><h2>Recent requests</h2></div><span className="tasks-count">{tasks.length} total</span></div>
          <div className="tasks-list">
            {tasks.length === 0 ? <div className="tasks-empty">No requests yet.</div> : tasks.slice().reverse().map((t: TaskRecord) => {
              const metaLine = t.notes && t.notes.length > 0 ? t.notes.join(" · ") : undefined;
              return (
                <button type="button" className="task-row" key={t.task_id} data-state={t.state} onClick={() => onActivate(t.task_id)} title="Activate this request">
                  <span className="task-id">#{String(t.task_id).padStart(3, "0")}</span>
                  <span className="task-main"><span className="task-title">{t.title}</span>{metaLine ? <span className="task-meta">{metaLine}</span> : null}</span>
                  <span className="task-state">{nice(t.outcome ?? t.state)}</span>
                </button>
              );
            })}
          </div>
        </section>
      </div>
    </main>
  );
}

function LoadingScreen({ message }: { message: string }) {
  return (
    <div className="window boot-window">
      <header className="topbar"><div className="brand"><CursorMark size="sm" /><span>Eddy</span></div></header>
      <main className="boot-main"><span className="boot-mark"><CursorMark size="lg" /></span><h1>Loading Eddy...</h1>{message ? <p>{message}</p> : null}</main>
    </div>
  );
}

export default function App() {
  const [snap, setSnap] = useState<Snapshot | null>(null);
  const [draft, setDraft] = useState<Settings | null>(null);
  const [view, setView] = useState<"home" | "settings">("home");
  const [text, setText] = useState("");
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const [frame, setFrame] = useState("");

  useEffect(() => {
    let alive = true;
    let first = true;
    const pull = async () => {
      try {
        const s = await call("GetSnapshot");
        if (!alive) return;
        setSnap(s);
        if (first) { first = false; setDraft(s.settings); }
      } catch (e) { if (alive && first) { first = false; setMessage(errMessage(e)); } }
    };
    void pull();
    const id = window.setInterval(pull, 900);
    return () => { alive = false; window.clearInterval(id); };
  }, []);

  const refreshSnap = async () => {
    try { const s = await call("GetSnapshot"); setSnap(s); } catch (e) { setMessage(errMessage(e)); }
  };

  const applySaved = (saved: Settings) => {
    setDraft(saved);
    setSnap((prev) => prev ? { ...prev, settings: saved } : prev);
  };

  const save = async () => {
    if (!draft) return;
    setBusy(true);
    try { applySaved(await call("SaveSettings", draft)); setMessage("Saved."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
    finally { setBusy(false); }
  };

  const submit = async () => {
    if (!text.trim()) { setMessage("Type a request first."); return; }
    setBusy(true);
    try { await call("Submit", text); setMessage("Task started."); setText(""); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
    finally { setBusy(false); }
  };

  const stop = async () => {
    try { await call("StopTask"); setMessage("Stopped."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
  };

  const reset = async () => {
    if (!window.confirm("Reset all settings to their defaults?")) return;
    setBusy(true);
    try { applySaved(await call("ResetSettings")); setMessage("Settings reset."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
    finally { setBusy(false); }
  };

  const runOnboardingAgain = async () => {
    try { applySaved(await call("RunOnboarding")); setView("home"); setMessage("Starting setup."); }
    catch (e) { setMessage(errMessage(e)); }
  };

  const finishOnboarding = async (next: Settings) => {
    try { applySaved(await call("SaveSettings", next)); setMessage("Setup complete."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); throw e; }
  };

  const skipOnboarding = async () => {
    if (!draft) return;
    try { applySaved(await call("SaveSettings", { ...draft, onboarded: true })); setView("settings"); }
    catch (e) { setMessage(errMessage(e)); }
  };

  const saveKey = async (account: string, value: string) => {
    try { await call("SaveAPIKey", account, value); setMessage("Key saved."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
  };
  const clearKey = async (account: string) => {
    try { await call("ClearAPIKey", account); setMessage("Key cleared."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
  };
  const addNote = async (appName: string, note: string) => {
    try { applySaved(await call("AddAppNote", appName, note)); setMessage("Note added."); }
    catch (e) { setMessage(errMessage(e)); }
  };
  const removeNotes = async (appName: string) => {
    try { applySaved(await call("RemoveAppNotes", appName)); setMessage("Notes removed."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
  };
  const diagnostic = async (): Promise<string> => { try { return await call("DiagnosticReport"); } catch (e) { return errMessage(e); } };
  const activateTask = async (taskId: number) => {
    try { await call("ActivateTask", taskId); setMessage("Task activated."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
  };
  const installSpeechModel = async (spec: string) => {
    setBusy(true); setMessage("Downloading speech model...");
    try { await call("InstallSpeechModel", spec); setMessage("Speech model downloaded."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
    finally { setBusy(false); }
  };
  const testVoice = async () => {
    try { await call("SpeakTest"); setMessage("Playing a test reply."); }
    catch (e) { setMessage(errMessage(e)); }
  };
  const clearMemory = async () => {
    try { await call("ClearMemory"); setMessage("Memory cleared."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
  };
  const loadFrame = async () => {
    try { const f = await call("FrameJPEG"); if (f) setFrame(f); }
    catch (e) { setMessage(errMessage(e)); }
  };

  if (!snap || !draft) return <LoadingScreen message={message} />;

  if (snap.config_error) {
    return (
      <div className="window boot-window">
        <header className="topbar"><div className="brand"><CursorMark size="sm" /><span>Eddy</span></div></header>
        <main className="boot-main">
          <div className="error-card">
            <p className="kicker">Settings</p>
            <h1>Eddy could not read its settings.</h1>
            <p>{snap.config_error}</p>
            <p>Fix or move the file, then restart Eddy.</p>
            {snap.config_path ? <code>{snap.config_path}</code> : null}
          </div>
        </main>
      </div>
    );
  }

  if (!draft.onboarded) {
    return <Onboarding draft={draft} options={snap.options} onFinish={finishOnboarding} onOpenSettings={skipOnboarding} />;
  }

  return (
    <div className="window">
      <Topbar view={view} status={snap.status} onView={setView} />
      {message ? <div className="toast" role="status">{message}</div> : null}
      {view === "home" ? (
        <HomeView snap={snap} draft={draft} text={text} setText={setText} busy={busy} frame={frame} onSubmit={submit} onStop={stop} onActivate={activateTask} onLoadFrame={loadFrame} />
      ) : (
        <SettingsView
          draft={draft} options={snap.options} keyPresent={snap.key_present} version={snap.version} configPath={snap.config_path}
          memory={snap.memory ?? { version: 1, tasks: [], preferences: [] }}
          speechModels={snap.speech_models ?? []} busy={busy} onSave={save}
          onChange={setDraft} onSaveKey={saveKey} onClearKey={clearKey} onAddNote={addNote} onRemoveNotes={removeNotes} onClearMemory={clearMemory} onTestVoice={testVoice}
          onInstallSpeechModel={installSpeechModel} onRunOnboarding={runOnboardingAgain} onReset={reset} onDiagnostic={diagnostic}
        />
      )}
    </div>
  );
}
