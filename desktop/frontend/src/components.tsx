import type { ButtonHTMLAttributes, ReactNode } from "react";

export type IconName = "settings" | "microphone" | "cpu" | "shieldCheck" | "keyboard" | "eyeOff" | "info" | "pointer" | "clock" | "pen" | "eye" | "mouse" | "volume" | "cloud" | "lock" | "list" | "check" | "sun" | "server" | "power" | "refresh" | "history" | "screen" | "chevron" | "key";

const ICONS: Record<IconName, ReactNode> = {
  settings: <><path d="M4 7h9M17 7h3M4 17h3M11 17h9" /><circle cx="15" cy="7" r="2" /><circle cx="9" cy="17" r="2" /></>,
  microphone: <><rect x="9" y="3" width="6" height="10" rx="3" /><path d="M5 11a7 7 0 0 0 14 0M12 18v3M8.5 21h7" /></>,
  cpu: <><rect x="5" y="5" width="14" height="14" rx="2" /><rect x="9" y="9" width="6" height="6" rx="1" /><path d="M9 2v3M15 2v3M9 19v3M15 19v3M2 9h3M2 15h3M19 9h3M19 15h3" /></>,
  shieldCheck: <><path d="M12 3 5 6v5c0 4.5 2.9 7.8 7 9 4.1-1.2 7-4.5 7-9V6l-7-3Z" /><path d="m9 12 2 2 4-4" /></>,
  keyboard: <><rect x="3" y="6" width="18" height="12" rx="2" /><path d="M7 10h.01M10 10h.01M13 10h.01M16 10h.01M8 14h8" /></>,
  eyeOff: <><path d="m3 3 18 18" /><path d="M10.6 6.2A10 10 0 0 1 12 6c5 0 8.5 4.3 9.5 6-.4.7-1.4 2.1-2.8 3.5M6.5 7.5C4.7 8.8 3.3 10.7 2.5 12c1 1.7 4.5 6 9.5 6 1.5 0 2.9-.4 4.1-1" /><path d="M9.9 9.9a3 3 0 0 0 4.2 4.2" /></>,
  info: <><circle cx="12" cy="12" r="9" /><path d="M12 11v5M12 8h.01" /></>,
  pointer: <path d="M6 3l13 8-6 2-2 6L6 3Z" />,
  clock: <><circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 2" /></>,
  pen: <><path d="m4 20 4.5-1 9.5-9.5a2.12 2.12 0 0 0-3-3L5.5 16 4 20Z" /><path d="m14 6 4 4" /></>,
  eye: <><path d="M2.5 12S6 6 12 6s9.5 6 9.5 6-3.5 6-9.5 6-9.5-6-9.5-6Z" /><circle cx="12" cy="12" r="3" /></>,
  mouse: <><rect x="7" y="3" width="10" height="18" rx="5" /><path d="M12 7v4" /></>,
  volume: <><path d="M11 5 6 9H3v6h3l5 4V5Z" /><path d="M15.5 9.5a3.5 3.5 0 0 1 0 5M18.5 6.5a8 8 0 0 1 0 11" /></>,
  cloud: <path d="M7 18a4 4 0 1 1 .8-7.9A5 5 0 0 1 17.5 10 4 4 0 0 1 17 18H7Z" />,
  lock: <><rect x="5" y="10" width="14" height="10" rx="2" /><path d="M8 10V7a4 4 0 0 1 8 0v3" /></>,
  list: <path d="M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01" />,
  check: <path d="m5 12 4 4L19 6" />,
  sun: <><circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" /></>,
  server: <><rect x="3" y="4" width="18" height="7" rx="2" /><rect x="3" y="13" width="18" height="7" rx="2" /><path d="M7 8h.01M7 17h.01" /></>,
  power: <path d="M18 6a8 8 0 1 1-12 0M12 2v10" />,
  refresh: <><path d="M20 11a8 8 0 0 0-14.6-4.2M4 4v4h4M4 13a8 8 0 0 0 14.6 4.2M20 20v-4h-4" /></>,
  history: <><path d="M3 12a9 9 0 1 0 3-6.7L3 8" /><path d="M3 3v5h5M12 7v5l3 2" /></>,
  screen: <><rect x="3" y="4" width="18" height="12" rx="2" /><path d="M8 20h8M12 16v4" /></>,
  chevron: <path d="m6 9 6 6 6-6" />,
  key: <><circle cx="7.5" cy="15.5" r="3.5" /><path d="m10 13 9-9 2 2-2 2 2 2-3 3-2-2-2 2" /></>,
};

export function Icon({ name, size = 22, className = "" }: { name: IconName; size?: number; className?: string }) {
  return (
    <svg className={`icon ${className}`.trim()} width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.7} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {ICONS[name]}
    </svg>
  );
}

const CURSOR_SIL = "M 19.85 19.45 C 20.20 19.41 20.33 19.32 21.1 19.53 C 21.87 19.74 23.24 20.24 24.45 20.7 C 25.66 21.16 27.46 21.86 28.34 22.26 C 29.22 22.66 29.32 22.95 29.74 23.11 C 30.15 23.27 29.20 22.57 30.83 23.19 C 32.46 23.81 37.89 26.20 39.55 26.85 C 41.21 27.50 39.71 26.66 40.8 27.08 C 41.89 27.49 45.00 28.74 46.09 29.34 C 47.18 29.94 47.09 30.29 47.34 30.66 C 47.59 31.04 47.56 31.18 47.57 31.59 C 47.58 32.01 47.63 32.68 47.42 33.15 C 47.21 33.62 48.07 33.69 46.33 34.39 C 44.59 35.09 38.82 36.64 36.98 37.35 C 35.14 38.06 36.09 37.02 35.27 38.67 C 34.45 40.32 32.69 45.66 32.08 47.23 C 31.47 48.80 31.92 47.78 31.61 48.09 C 31.30 48.40 30.73 48.93 30.21 49.1 C 29.69 49.27 29.03 49.32 28.5 49.1 C 27.97 48.88 27.81 49.45 27.02 47.78 C 26.23 46.11 24.28 40.60 23.75 39.06 C 23.22 37.52 23.96 38.91 23.82 38.52 C 23.68 38.13 23.12 37.38 22.89 36.73 C 22.66 36.08 22.63 35.20 22.42 34.63 C 22.21 34.06 21.80 33.75 21.64 33.31 C 21.48 32.87 21.67 32.49 21.49 31.98 C 21.31 31.47 20.76 30.87 20.55 30.27 C 20.34 29.67 20.38 28.81 20.24 28.4 C 20.10 27.98 20.09 28.79 19.7 27.78 C 19.31 26.77 18.21 23.42 17.91 22.33 C 17.61 21.24 17.84 21.55 17.91 21.24 C 17.98 20.93 18.12 20.71 18.3 20.47 C 18.48 20.22 18.74 19.94 19 19.77 C 19.26 19.60 19.50 19.49 19.85 19.45 Z";
const CURSOR_BODY = "M 20.4 21.17 C 20.96 21.18 18.87 20.36 22.97 21.94 C 27.07 23.52 41.21 29.09 45 30.66 C 48.79 32.23 45.57 31.09 45.7 31.36 C 45.83 31.63 45.91 31.98 45.78 32.29 C 45.65 32.60 46.57 32.61 44.92 33.23 C 43.27 33.85 37.59 35.46 35.89 36.03 C 34.19 36.60 35.09 36.31 34.73 36.65 C 34.37 36.99 34.41 36.43 33.71 38.05 C 33.01 39.67 31.20 44.89 30.52 46.38 C 29.84 47.87 29.95 46.91 29.66 47 C 29.38 47.09 29.09 47.10 28.81 46.92 C 28.52 46.74 29.48 49.94 27.95 45.91 C 26.42 41.88 21.01 26.73 19.62 22.72 C 18.23 18.71 19.49 22.13 19.62 21.87 C 19.75 21.61 19.84 21.16 20.4 21.17 Z";
const CURSOR_FOLD = "M 30.91 28.48 C 31.88 28.44 32.61 28.44 34.8 28.79 C 36.99 29.14 42.30 30.15 44.07 30.58 C 45.84 31.01 45.14 31.09 45.39 31.36 C 45.64 31.63 45.68 31.93 45.55 32.22 C 45.42 32.50 46.27 32.46 44.61 33.07 C 42.95 33.68 37.28 35.29 35.58 35.87 C 33.88 36.45 34.77 36.19 34.41 36.57 C 34.05 36.95 34.07 36.53 33.4 38.13 C 32.73 39.73 30.94 44.74 30.36 46.15 C 29.78 47.56 30.11 46.51 29.9 46.61 C 29.69 46.71 29.37 46.82 29.12 46.77 C 28.87 46.72 28.67 46.75 28.42 46.3 C 28.17 45.84 27.90 45.27 27.64 44.04 C 27.38 42.81 27.04 40.65 26.86 38.91 C 26.68 37.17 26.55 34.83 26.55 33.62 C 26.55 32.41 26.68 32.26 26.86 31.67 C 27.04 31.09 27.29 30.55 27.64 30.11 C 27.99 29.67 28.41 29.30 28.96 29.03 C 29.51 28.76 29.94 28.52 30.91 28.48 Z";

export function CursorMark({ size = "sm", className = "" }: { size?: "xs" | "sm" | "md" | "lg"; className?: string }) {
  return (
    <span className={`cursor-mark cm-${size} ${className}`.trim()} aria-hidden="true">
      <svg viewBox="17.4 18.8 30.8 30.8" focusable="false">
        <path className="cm-sil" d={CURSOR_SIL} />
        <path className="cm-body" d={CURSOR_BODY} />
        <path className="cm-fold" d={CURSOR_FOLD} />
      </svg>
    </span>
  );
}

type ButtonTone = "primary" | "ghost" | "quiet" | "danger";
export function Button({ tone = "primary", className = "", type = "button", ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { tone?: ButtonTone }) {
  return <button type={type} className={`btn btn-${tone} ${className}`.trim()} {...rest} />;
}

export function Toggle({ checked, onChange, label }: { checked: boolean; onChange: (v: boolean) => void; label: string }) {
  return (
    <button type="button" role="switch" aria-label={label} aria-checked={checked} className={`toggle${checked ? " on" : ""}`} onClick={() => onChange(!checked)}>
      <span className="toggle-knob" />
    </button>
  );
}

export function KeyCap({ children }: { children: ReactNode }) {
  return <kbd className="keycap">{children}</kbd>;
}

export function SelectPill<T extends string>({ value, options, onChange, ariaLabel, className = "" }: {
  value: T; options: { value: T; label: string }[]; onChange: (v: T) => void; ariaLabel: string; className?: string;
}) {
  return (
    <span className={`select-pill ${className}`.trim()}>
      <select value={value} onChange={(e) => onChange(e.target.value as T)} aria-label={ariaLabel}>
        {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>
      <Icon name="chevron" size={15} className="select-chevron" />
    </span>
  );
}

export function SpecRow({ icon, label, hint, control, className = "" }: { icon?: IconName; label: string; hint?: ReactNode; control?: ReactNode; className?: string }) {
  return (
    <div className={`spec-row ${className}`.trim()}>
      {icon ? <span className="spec-icon"><Icon name={icon} /></span> : <span className="spec-icon" />}
      <span className="spec-main"><span className="spec-label">{label}</span>{hint ? <span className="spec-hint">{hint}</span> : null}</span>
      {control !== undefined ? <span className="spec-control">{control}</span> : null}
    </div>
  );
}

export function GroupCard({ title, icon, className = "", children }: { title: string; icon: IconName; className?: string; children: ReactNode }) {
  return (
    <section className={`group ${className}`.trim()}>
      <div className="group-head"><div className="group-title"><Icon name={icon} size={18} /><span>{title}</span></div></div>
      {children}
    </section>
  );
}

export function RangeControl({ value, onChange, min = 0, max = 1, step = 0.1, label, format }: { value: number; onChange: (v: number) => void; min?: number; max?: number; step?: number; label: string; format?: (v: number) => string }) {
  return (
    <span className="range-control">
      <input type="range" aria-label={label} value={value} min={min} max={max} step={step} onChange={(e) => onChange(Number(e.target.value))} />
      <output>{format ? format(value) : value}</output>
    </span>
  );
}
