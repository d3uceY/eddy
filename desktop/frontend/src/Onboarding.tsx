import { useState } from "react";
import type { OptionList, Settings } from "./types";
import { Button, CursorMark, Icon, KeyCap, SelectPill, SpecRow } from "./components";

const STEPS = ["What this is", "Choose a planner", "Safety"];

function StepItem({ n, label, state }: { n: number; label: string; state: "done" | "active" | "upcoming" }) {
  return (
    <div className={`onb-step ${state}`} aria-current={state === "active" ? "step" : undefined}>
      <span className="onb-num">{n}</span><span>{label}</span>
    </div>
  );
}

export default function Onboarding({ draft, options, onFinish, onOpenSettings }: {
  draft: Settings; options: OptionList; onFinish: (next: Settings) => Promise<void>; onOpenSettings: () => void;
}) {
  const [step, setStep] = useState(0);
  const [s, setS] = useState<Settings>({ ...draft });
  const [understood, setUnderstood] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const provider = options.providers.find((p) => p.name === s.provider);
  const useDemo = () => setS({ ...s, provider: "Demo", model: "demo", mode: "dry-run" });

  const finish = async () => {
    setBusy(true);
    setError("");
    try { await onFinish({ ...s, onboarded: true, mode: s.provider === "Demo" ? "dry-run" : s.mode }); }
    catch (e) { setError(e instanceof Error ? e.message : String(e)); }
    finally { setBusy(false); }
  };

  return (
    <div className="window onboarding-window">
      <header className="topbar onboarding-topbar">
        <div className="brand"><CursorMark size="sm" /><span>Eddy</span></div>
        <div className="stepmeter">
          {[1, 2, 3].map((n) => <span key={n} className={`sbar${n <= step + 1 ? " on" : ""}`} />)}
          <span className="steptext">Step {step + 1} of 3</span>
        </div>
      </header>
      <main className="onb-main">
        <div className="onb-card">
          <aside className="onb-rail">
            <p className="kicker">Set up Eddy</p>
            <div className="rail-mark"><CursorMark size="lg" /></div>
            <div className="rail-title">Talk. It clicks.</div>
            <p className="rail-note">A cursor that does what you say.</p>
            <div className="rail-steps">
              {STEPS.map((label, i) => <StepItem key={label} n={i + 1} label={label} state={i === step ? "active" : i < step ? "done" : "upcoming"} />)}
            </div>
          </aside>
          <section className="onb-content">
            {step === 0 && <>
              <h1>What this is</h1>
              <p className="onb-lede">Eddy turns what you type into clicks and typing on this PC.</p>
              <div className="onb-rows">
                <SpecRow icon="pointer" label="Say what you need" />
                <SpecRow icon="eye" label="Watch it work" hint="Eddy finds the right spot." />
                <SpecRow icon="shieldCheck" label="Stay in control" hint="Press Esc twice to stop." />
              </div>
              <div className="demo-note"><div className="demo-icon"><CursorMark size="xs" /></div><div><strong>Start with the Demo.</strong><p>It shows what Eddy would do, but never clicks or types.</p></div></div>
              <div className="onb-actions"><button type="button" className="textlink" onClick={onOpenSettings}>Skip to Settings</button><Button onClick={() => setStep(1)}>Continue</Button></div>
            </>}
            {step === 1 && <>
              <h1>Choose a planner</h1>
              <p className="onb-lede">{s.provider === "Demo" ? "Demo is ready to use. No key needed." : "You can add a key for this planner in Settings."}</p>
              <div className="planner-panel">
                <div className="provider-line">
                  <div className="provider-main"><span className="provider-label">Planner</span><span className="provider-sub">{s.provider === "Demo" ? "A simple first look" : provider?.name ?? s.provider}</span></div>
                  <SelectPill ariaLabel="Planner" value={s.provider} options={options.providers.map((p) => ({ value: p.name, label: p.name }))} onChange={(name) => { const p = options.providers.find((x) => x.name === name); setS({ ...s, provider: name, model: p?.default_model ?? s.model }); }} />
                </div>
                <p className="provider-hint">{s.provider === "Demo" ? "It shows what Eddy would do. It never clicks or types." : "You can add this planner’s key in Settings."}</p>
                <div className="panel-actions"><Button tone="quiet" onClick={useDemo}>Use Demo</Button><p className="small-note">You can change this later in Settings.</p></div>
              </div>
              <div className="onb-actions"><button type="button" className="textlink" onClick={onOpenSettings}>Skip to Settings</button><Button onClick={() => setStep(2)}>Continue</Button></div>
            </>}
            {step === 2 && <>
              <h1>You’re in control.</h1>
              <p className="onb-lede">Press <span className="step-callout"><KeyCap>Esc</KeyCap><KeyCap>Esc</KeyCap></span> to stop everything.</p>
              <div className="promise-list">
                <div className="promise"><span className="promise-check"><Icon name="check" size={15} /></span><span>Eddy asks before anything risky.</span></div>
                <div className="promise"><span className="promise-check"><Icon name="check" size={15} /></span><span>Change these choices any time in Settings.</span></div>
              </div>
              <label className="consent"><input type="checkbox" checked={understood} onChange={(e) => setUnderstood(e.target.checked)} /><span>I understand the Demo never clicks or types.</span></label>
              {error ? <p className="error" role="alert">{error}</p> : null}
              <div className="onb-actions"><button type="button" className="textlink" onClick={onOpenSettings}>Skip to Settings</button><div className="actions-right"><Button tone="ghost" onClick={() => setStep(1)}>Back</Button><Button onClick={finish} disabled={!understood || busy}>Finish setup</Button></div></div>
            </>}
          </section>
        </div>
      </main>
    </div>
  );
}
