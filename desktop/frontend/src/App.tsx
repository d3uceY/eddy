import { useEffect, useState } from "react";
import type { Settings, Snapshot } from "./types";
import { call } from "./types";
import SettingsView from "./SettingsView";
import Onboarding from "./Onboarding";

function errMessage(e: unknown): string { return e instanceof Error ? e.message : String(e); }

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
    try {
      const t = await call("Submit", text);
      setMessage("Task " + t.task_id + " started.");
      setText("");
      await refreshSnap();
    } catch (e) { setMessage(errMessage(e)); }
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
    try { applySaved(await call("RunOnboarding")); setView("home"); setMessage("Onboarding opened."); }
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
    try { await call("ActivateTask", taskId); setMessage("Task " + taskId + " activated."); await refreshSnap(); }
    catch (e) { setMessage(errMessage(e)); }
  };
  const installSpeechModel = async (spec: string) => {
    setBusy(true); setMessage("Downloading " + spec + "…");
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
    try { setFrame(await call("FrameJPEG")); }
    catch (e) { setMessage(errMessage(e)); }
  };

  if (!snap || !draft) {
    return <main className="app"><header className="topbar"><h1>Eddy</h1></header><p className="message">{message || "Loading Eddy..."}</p></main>;
  }

  if (snap.config_error) {
    return <main className="app"><header className="topbar"><h1>Eddy</h1></header>
      <p className="error">The settings file could not be loaded: {snap.config_error}</p>
      <p>Fix or move the file at {snap.config_path || "the AppData config path"} and restart Eddy.</p>
    </main>;
  }

  if (!draft.onboarded) {
    return <Onboarding draft={draft} options={snap.options} onFinish={finishOnboarding} onOpenSettings={skipOnboarding} />;
  }

  const tasks = snap.tasks ?? [];
  const status = snap.config_error ? "error" : snap.status;

  return (
    <main className="app">
      <header className="topbar">
        <div><strong>Eddy</strong> <span className="version">{snap.version}</span></div>
        <nav>
          <button type="button" className={view === "home" ? "active" : ""} onClick={() => setView("home")}>Home</button>
          <button type="button" className={view === "settings" ? "active" : ""} onClick={() => setView("settings")}>Settings</button>
        </nav>
        <div className="top-actions">
          <span className={"status " + status}>{status === "connected" ? "Connected" : status === "unreachable" ? "Unreachable" : status === "starting" ? "Starting" : "Off"}</span>
          <button type="button" onClick={() => call("Quit")}>Quit</button>
        </div>
      </header>
      {message && <p className="message" role="status">{message}</p>}

      {view === "home" && (
        <div className="home">
          <section className="card">
            <h2>Brain</h2>
            <p><strong>{snap.brain_note || "No brain yet."}</strong></p>
            {snap.runtime_url && <p className="hint">Go brain WebSocket: {snap.runtime_url}</p>}
            <p className="hint">Clients connected: {snap.session_count}{snap.has_frame ? " · frame #" + snap.frame_seq + " · " + snap.label : ""}</p>
            <p className="hint">Config file: {snap.config_path}</p>
          </section>
          <section className="card">
            <h2>Try a request</h2>
            <textarea value={text} onChange={(e) => setText(e.target.value)} rows={3} placeholder="Tell Eddy what to do (try: do the demo)" />
            <div className="row">
              <button type="button" disabled={busy || !text.trim()} onClick={submit}>Run</button>
              <button type="button" disabled={busy} onClick={stop}>Stop</button>
            </div>
            <p className="hint">Settings mode: {draft.mode}. The offline Demo planner always runs in dry-run (or Guide): it plans every click and key and posts nothing. Closing this window hides it; launch again to reopen.</p>
          </section>
          <section className="card">
            <h2>Tasks</h2>
            {tasks.length === 0 ? <p>No tasks yet.</p> : (
              <table>
                <thead><tr><th>ID</th><th>State</th><th>Request</th><th>Notes</th><th></th></tr></thead>
                <tbody>{tasks.slice().reverse().map((t) => (
                  <tr key={t.task_id}><td>{t.task_id}</td><td>{t.outcome ?? t.state}</td><td>{t.title}</td><td>{(t.notes ?? []).join(" · ")}</td><td><button type="button" onClick={() => activateTask(t.task_id)}>Activate</button></td></tr>
                ))}</tbody>
              </table>
            )}
          </section>
          <section className="card">
            <h2>Screen</h2>
            {snap.has_frame ? <p className="hint">Frame #{snap.frame_seq}</p> : <p className="hint">No frame yet. The Demo client sends a generated, non-captured placeholder frame.</p>}
            <button type="button" onClick={loadFrame}>Show current frame</button>
            {frame && <div><img className="frame" alt="Latest frame from the current session" src={"data:image/jpeg;base64," + frame} /></div>}
          </section>
        </div>
      )}

      {view === "settings" && (
        <div>
          <div className="save-row">
            <button type="button" disabled={busy} onClick={save}>Save settings</button>
            <span className="hint">Changes stay local until you press Save. Backend settings restart the brain.</span>
          </div>
          <SettingsView
            draft={draft} options={snap.options} keyPresent={snap.key_present} version={snap.version} configPath={snap.config_path}
            memory={snap.memory ?? { version: 1, tasks: [], preferences: [] }}
            onChange={setDraft} onSaveKey={saveKey} onClearKey={clearKey} onAddNote={addNote} onRemoveNotes={removeNotes} onClearMemory={clearMemory} onTestVoice={testVoice}
            speechModels={snap.speech_models ?? []} onInstallSpeechModel={installSpeechModel}
            onRunOnboarding={runOnboardingAgain} onReset={reset} onDiagnostic={diagnostic}
          />
        </div>
      )}
    </main>
  );
}
