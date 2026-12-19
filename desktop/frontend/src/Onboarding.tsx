import { useState } from "react";
import type { OptionList, Settings } from "./types";
import { SelectField } from "./components";

export default function Onboarding({ draft, options, onFinish, onOpenSettings }: {
  draft: Settings; options: OptionList; onFinish: (next: Settings) => Promise<void>; onOpenSettings: () => void;
}) {
  const [step, setStep] = useState(0);
  const [s, setS] = useState<Settings>({ ...draft });
  const [understood, setUnderstood] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const finish = async () => {
    setBusy(true);
    setError("");
    try { await onFinish({ ...s, onboarded: true, mode: s.provider === "Demo" ? "dry-run" : s.mode }); }
    catch (e) { setError(e instanceof Error ? e.message : String(e)); }
    finally { setBusy(false); }
  };

  return (
    <div className="onboarding">
      <div className="onboarding-box">
        <h1>Set up Eddy</h1>
        <p className="hint">Step {step + 1} of 3</p>
        {step === 0 && <>
          <h2>What this is</h2>
          <p>Eddy turns a typed request into screen actions. This Windows preview has a Go server (network, modes, deciders, MCP), a Rust brain sidecar (streamed command lines and gate rules), and this React window.</p>
          <p>The included Demo planner is offline and scripted. It runs in dry-run: it plans clicks and keys and posts nothing. No screen is captured.</p>
          <button type="button" onClick={() => setStep(1)}>Continue</button>
        </>}
        {step === 1 && <>
          <h2>Choose a planner</h2>
          <SelectField label="Provider" value={s.provider} options={options.providers.map((p) => ({ value: p.name, label: p.name }))} onChange={(name) => {
            const p = options.providers.find((x) => x.name === name);
            setS({ ...s, provider: name, model: p?.default_model ?? s.model });
          }} />
          <p className="hint">{options.providers.find((p) => p.name === s.provider)?.key_hint}. Hosted planners are not wired in this phase; choose Demo for the working offline preview.</p>
          <button type="button" onClick={() => setS({ ...s, provider: "Demo", model: "demo", mode: "dry-run" })}>Use the offline Demo</button>
          <button type="button" onClick={() => setStep(2)}>Continue</button>
        </>}
        {step === 2 && <>
          <h2>Safety</h2>
          <p>Dry-run is the safe default. Background can only act in one target app. Drive uses your real mouse and keyboard and needs explicit consent. Guide never acts. Esc twice always stops.</p>
          <p>You can change all of these in Settings after setup.</p>
          <label className="check"><input type="checkbox" checked={understood} onChange={(e) => setUnderstood(e.target.checked)} /><span>I understand the Demo planner never clicks or types.</span></label>
          {error && <p className="error" role="alert">{error}</p>}
          <button type="button" disabled={!understood || busy} onClick={finish}>Finish setup</button>
          <button type="button" onClick={() => setStep(1)}>Back</button>
        </>}
        <hr />
        <button type="button" onClick={onOpenSettings}>Skip — open Settings</button>
      </div>
    </div>
  );
}
