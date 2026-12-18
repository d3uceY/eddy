export type Mode = "dry-run" | "background" | "drive" | "guide";

export interface Shortcuts { talk: string; open: string; stop: string; }

export interface Settings {
  version: number;
  mode: Mode;
  brain_url: string;
  provider: string;
  decider: string;
  model: string;
  provider_picked_for_me: boolean;
  drive_consent: boolean;
  confirm_risky: boolean;
  countdown: number;
  show_buddy: boolean;
  follow_cursor: boolean;
  speed: number;
  let_model_see_eddy: boolean;
  drawing_on: boolean;
  drawings_visible: boolean;
  cursor_speed: "slow" | "normal" | "fast";
  onboarded: boolean;
  capture_mode: "screen" | "app";
  private_app: string;
  disclosure_recipients: string[];
  auto_start_brain: boolean;
  update_daily: boolean;
  voice_local: boolean;
  voice_language: string;
  voice_on: boolean;
  voice_engine: "system" | "openai";
  voice_name: string;
  voice_rate: number;
  pointer_tolerance: "sensitive" | "standard" | "assistive";
  speech_model: string;
  live_provider: string;
  memory_enabled: boolean;
  microphone_uid: string;
  shortcuts: Shortcuts;
  launch_at_login: boolean;
  app_notes?: Record<string, string[]>;
  use_rust_client: boolean;
}

export interface ProviderOption {
  name: string; vendor: string; key_account?: string; default_model: string; key_hint: string; scripted?: boolean;
}
export interface NameCode { code: string; name: string; }
export interface SpeechModelOption { id: string; name: string; size: string; note: string; }
export interface SpeechModelState { id: string; installed: boolean; problem?: string; }
export interface OptionList {
  providers: ProviderOption[];
  modes: Mode[];
  cursor_speeds: string[];
  pointer_tolerances: string[];
  voice_languages: NameCode[];
  voice_engines: string[];
  cloud_voices: string[];
  speech_models: SpeechModelOption[];
  key_accounts: string[];
}
export interface MemoryEntry { text: string; at: string; }
export interface MemoryContents { version: number; tasks: MemoryEntry[]; preferences: MemoryEntry[]; }
export interface TaskRecord {
  task_id: number; title: string; state: "active" | "queued" | "done" | "stopped";
  notes: string[] | null; origin: string; outcome: string | null;
}
export interface Snapshot {
  settings: Settings;
  options: OptionList;
  config_path: string;
  secrets_path: string;
  version: string;
  status: "off" | "starting" | "connected" | "unreachable";
  brain_note: string;
  runtime_url: string;
  session_count: number;
  tasks: TaskRecord[];
  has_frame: boolean;
  frame_seq: number;
  label: string;
  key_present: Record<string, boolean>;
  memory: MemoryContents;
  speech_models: SpeechModelState[];
  config_error?: string;
}

// Wails' generated JS bindings are available as window.go.main.App on the
// runtime window. Keeping this small shim means the frontend has no generate
// step and still type-checks under plain tsc/vite.
type AppBindings = {
  GetSnapshot(): Promise<Snapshot>;
  SaveSettings(next: Settings): Promise<Settings>;
  ResetSettings(): Promise<Settings>;
  SetMode(mode: string): Promise<void>;
  Submit(text: string): Promise<TaskRecord>;
  StopTask(): Promise<void>;
  FrameJPEG(): Promise<string>;
  SaveAPIKey(account: string, value: string): Promise<void>;
  ClearAPIKey(account: string): Promise<void>;
  AddAppNote(appName: string, note: string): Promise<Settings>;
  RemoveAppNotes(appName: string): Promise<Settings>;
  ActivateTask(taskId: number): Promise<void>;
  SpeakTest(): Promise<void>;
  InstallSpeechModel(spec: string): Promise<void>;
  ClearMemory(): Promise<void>;
  RunOnboarding(): Promise<Settings>;
  DiagnosticReport(): Promise<string>;
  Quit(): Promise<void>;
  ShowWindow(): Promise<void>;
};

declare global {
  interface Window {
    go?: { main?: { App?: Partial<AppBindings> } };
  }
}

export async function call<K extends keyof AppBindings>(
  name: K,
  ...args: Parameters<AppBindings[K]>
): Promise<Awaited<ReturnType<AppBindings[K]>>> {
  const app = window.go?.main?.App;
  const fn = app?.[name];
  if (!fn) throw new Error("Wails bindings are not ready. Run the app with 'wails dev' or 'wails build'.");
  return (fn as (...a: unknown[]) => Promise<unknown>)(...args) as never;
}