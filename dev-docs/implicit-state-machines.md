# Implicit state machines

The Windows port does not use a state-machine type. Instead, a handful of flags, strings, map entries, timers, and channel registrations decide what may happen next. This page lists every place in the app where that happens, the state that carries it, and the transitions that are not enforced in one place.

Scope: the `port` app on Windows: the Go app, server, and overlay; the Rust core client; and the React UI. The upstream Python code under `src/eddy/` and `reference/eddy/` is out of scope. The task/run and held-input leaks found in this audit were fixed on 2026-12-19; their regression tests are in [state_machine_test.go](../desktop/internal/server/state_machine_test.go). The onboarding save error and stop-button hover were also fixed. Only the mode copy is still open. The rest of the page describes the state after those fixes.

## At a glance

| Machine | State is stored in | Main risk |
|---|---|---|
| Task lifecycle | `TaskRecord.State` and `Outcome` | stop paths now guard terminal state; explicit planner and client writes still bypass one table |
| Planner run and status label | `busy`, `currentTask`, `taskCancel`; locals in `planTask`; `status` and the wire label | run ownership is split between the busy slot and the task record |
| Confirmation and command waits | `pendingConfirms`, `pendingResults`, `pendingAX`, channel entries | waits rely on timeouts and cancellation reaching them |
| Held input and the safety gate | Rust `Held`; `client.state.held`; brain `Rules.held` | three copies, now reconciled at task end, Act end, and NACK, with client reports reaching the gate |
| User takeover and kill switch | `InputArbiter`, `KillSwitch`, client `stopped` | sticky stop and a short move window live outside one obvious owner |
| Rust command queue | `queue`, `wake`, `finished`, `stopped` | queue clearing is tied to label text and user events |
| Drop animation | `Flight`, `HoldUntil`, `Ripple`, `Ready` plus the spring | three overlapping timers, not one enum |
| Drawing lifecycle and hover | `start`, `drawTime`, `until`, `keep`, `uid`, `hover` | removal is lazy; shape and stop-button hover share one pointer state |
| Backend lifecycle | nil/non-nil fields, `backendNote`, `clientRunning`, `clientCmd`, `backendCancel` | state is inferred from which fields happen to be populated |
| Onboarding and shell | `draft`, `snap`, `view`, `busy`, `onboarded`; wizard `step`, `s`, `understood` | duplicated draft can outlive a server-side settings change |
| Voice capture and speech install | `talkBusy`, `speechInstallMu`, `speechModels`; UI `speechBusy` | one pass at a time; install state is only refreshed at a couple of points |

## 1. Task lifecycle

`TaskRecord.State` is an untyped string. A new user task starts `active`. A task written by the planner starts `queued`. The terminal values are `done` and `stopped`; `Outcome` adds `completed`, `needs_input`, or `stopped`. See [server.go](../desktop/internal/server/server.go#L292-L317) and [TaskRecord](../desktop/internal/server/server.go#L123-L132).

Writers:

- `startTaskWithID` sets a task `active` and clears its outcome ([planning.go](../desktop/internal/server/planning.go#L46-L128)).
- `task add` creates `queued`; planner `task done` and client `task.finish`/`task.dismiss` call `setTaskState`, which has no guard ([server.go](../desktop/internal/server/server.go#L378-L381), [session.go](../desktop/internal/server/session.go#L392-L419), [planning.go](../desktop/internal/server/planning.go#L304-L330)).
- `task.activate` sets any existing task `active` without cancelling the current run when the planner writes the line; the client event stops the current run first ([session.go](../desktop/internal/server/session.go#L380-L391), [planning.go](../desktop/internal/server/planning.go#L1047-L1073)).
- `finishTaskOutcome` and `failTask` change only a task whose state is `active` ([planning.go](../desktop/internal/server/planning.go#L618-L694)).
- `Session.close` calls `stopTaskIfActive(taskID)`, so closing the socket cannot overwrite a task that is already terminal ([session.go](../desktop/internal/server/session.go#L606-L635)).

So the practical graph is `queued → active | done | stopped`, `active → done | stopped`, any state → `done | stopped` through `setTaskState`, and any state → `active` through activation. None of those edges is declared in one place.

**Fixed (2026-12-19).** The session's stop paths now call `stopTaskIfActive`, which changes only an `active` task. `Session.close` uses it, so a client that disconnects after the planner emits `task done` can no longer overwrite `done` with `stopped`. `planTask` also checks the task state at the top of each turn and finishes the run instead of calling the planner again after its task is terminal. A temporary reproduction before the fix turned `done` into `stopped`; `TestPlannerTaskDoneSurvivesClientDisconnect` in [state_machine_test.go](../desktop/internal/server/state_machine_test.go) now keeps it `done` and checks that no second planner call happens.

## 2. Planner run and status label

A run lives in `Session.busy`, `currentTask`, and `taskCancel` ([session.go](../desktop/internal/server/session.go#L66-L72)). The rest of the state is local to `planTask`: `turn`, `confirmed`, `feedback`, `prevActions`, `repeatStreak`, `zooms`, and `zoomLabels` ([planning.go](../desktop/internal/server/planning.go#L439-L608)). In effect: idle → planning → acting/confirming/verifying → next turn → done, stopped, or failed.

Two turns are linked by the repeated-action guard. `repeatStreak` counts consecutive turns whose mutating action list is identical and whose screen did not move. One repeat adds a warning; a second blocks the repeated lines; if every action is blocked the task fails with `stuck` ([planning.go](../desktop/internal/server/planning.go#L523-L551)). Visibility and completion checks add `moved`, `noVisibleKind`, and the done verifier. These are transition rules that only exist as local variables and branches.

The visible status is a separate string, `Session.status`, sent by `sendLabel` and copied to `Server.label` and the overlay ([session.go](../desktop/internal/server/session.go#L574-L583)). The writers are scattered:

- `Listening` at handshake, task finish, failure, and after `Act`;
- `Thinking` when a task starts;
- `Waiting for you` while a confirmation is open;
- `Working` after a confirmation reply or timeout.

Nothing emits `Error` or `Done`, even though the overlay has colours for them ([state_pill_windows.go](../desktop/internal/overlay/state_pill_windows.go#L26-L37)). The label is descriptive text; it does not gate any transition.

**Fixed (2026-12-19).** `Act` now creates a cancellable child context, stores its cancel function in `taskCancel`, and clears that slot in its defer ([planning.go](../desktop/internal/server/planning.go#L872-L931)). `stopCurrent` and `Session.close` both call that cancel function, so Stop and a client disconnect reach an in-flight confirmation. Before the fix, `Act` set only `busy`; with a risky line waiting on `confirm.request`, `Server.Stop` left it blocked until the confirmation countdown expired. `TestActStopCancelsPendingConfirmation` in [state_machine_test.go](../desktop/internal/server/state_machine_test.go) now requires the stop to land within 500 ms.

## 3. Confirmation and command waits

`pendingConfirms`, `pendingResults`, and `pendingAX` map a generated id to a buffered channel ([session.go](../desktop/internal/server/session.go#L69-L72)). An entry exists only while a goroutine is waiting; a deferred delete removes it. A reply sent to an id that is no longer registered is ignored ([session.go](../desktop/internal/server/session.go#L301-L331)).

The confirmation machine is: register → emit `safety.started` and `confirm.request` → wait on approve, deny, timeout, or task-context cancel → emit `safety.finished` when a reply or timeout ends it. `askConfirm` also writes the `Waiting for you` and `Working` labels ([planning.go](../desktop/internal/server/planning.go#L717-L750)). A command wait has the same shape with `CommandTimeout`; the result channel is registered before the `computer.commands` envelope is sent ([planning.go](../desktop/internal/server/planning.go#L832-L867)).

These machines are local to one call and depend on `Stop` reaching their context; the `Act` gap above is closed. An `InputNack` clears held input; a NACK with scope `escape` also calls `stopCurrent`. Other NACK scopes are not handled directly in `handleText`; the client also sends failed results for the drained command ids ([session.go](../desktop/internal/server/session.go#L332-L343)).

## 4. Held input and the safety gate

Four pieces of code model what is held:

1. The Rust client's `Held` tracks keys, mouse buttons, pointer position, and where a button went down; it produces the release events ([plan.rs](../clients/core/src/plan.rs#L86-L180)).
2. `send_state` reports those names in `client.state.held`; the Go session stores the whole struct in `state` ([session.rs](../clients/core/src/session.rs#L759-L776), [session.go](../desktop/internal/server/session.go#L344-L352)).
3. The Rust brain sidecar keeps its own `Rules.held`. `note_ran` adds a key on `hold`, removes it on `release`, and clears on `release all` ([rules.rs](../clients/brain/gate/src/rules.rs#L238-L246), [rules.rs](../clients/brain/gate/src/rules.rs#L451-L463)).
4. `GateCheck` accepts a `held` list and merges it with the gate's own set ([brainrpc client](../desktop/internal/brainrpc/client.go#L346-L366)).

The copies have to be reconciled when the client lets go. `runParsed` now snapshots `s.state.Held` and passes it to `GateCheck`; the daemon maps those reported names with `reported_held`, so `ctrl` becomes `control` and `mouse_left` becomes `mouse` ([planning.go](../desktop/internal/server/planning.go#L763-L769), [main.rs](../clients/brain/daemon/src/main.rs)). A task end, the end of `Act`, or any input NACK calls `clearHeldInput`: it clears the stored report and sends the gate a synthetic `release all`, which is the gate's existing way to clear its own set ([session.go](../desktop/internal/server/session.go#L604-L619)). The client releases its input on a `Listening` or `Paused` label, on a user interrupt, after a failed post, and on exit ([session.rs](../clients/core/src/session.rs#L410-L421), [session.rs](../clients/core/src/session.rs#L719-L757)).

Before the fix, `runParsed` always passed `nil` and the gate kept its committed `held` set for the whole session. A `hold control` committed in a task stayed in `Rules.held` after the client released it at the task's `Listening` label, and a reported user hold never reached the gate; the gate could then see phantom modifiers or miss real ones. The regression tests cover a reported `ctrl` making `press w` ask as `control+w`, task end clearing a committed hold, and a user-input NACK clearing both copies.

## 5. User takeover and kill switch

`KillSwitch` is a small three-mode machine: fresh; one Esc recorded with a timestamp; stopped with a reason. A second Esc within one second calls `trigger`; `reset` exists but the client never calls it, so the stopped state is sticky for that session ([safety.rs](../clients/core/src/safety.rs#L11-L54)). The client has a second sticky boolean, `stopped` ([session.rs](../clients/core/src/session.rs#L122-L153)).

`InputArbiter.observe` adds the context: events tagged with `EVENT_TAG` are the agent's and are ignored; a single Esc interrupts only while commands are queued or input is held; a second Esc always kills; a key down, mouse down, or scroll interrupts while busy; three mouse moves within 0.25 s interrupt ([safety.rs](../clients/core/src/safety.rs#L83-L127)). In background and guide mode, non-Esc takeover is disabled ([session.rs](../clients/core/src/session.rs#L719-L731)). An interrupt drains the queue, releases held input, NACKs the drained command ids, and sends their failed results; kill does the same and latches `stopped`. `poll_user` runs between incoming messages and before every queued command ([session.rs](../clients/core/src/session.rs#L468-L490)).

## 6. Rust command queue

The client's command machine is `queue` (front is running), `wake` (the deadline for a `wait` at the front), `finished` (results not sent yet), and `stopped` ([session.rs](../clients/core/src/session.rs#L122-L153)). New `computer.commands` append to the queue and run immediately. A `wait` at the front stays there until its deadline, so it holds later commands; an ordinary command runs and pops at once. A `Listening` or `Paused` label clears the queue, sets `wake` to nil, and releases input ([session.rs](../clients/core/src/session.rs#L410-L421)). User takeover drains the queue and records NACK results instead. The run loop never sleeps; `pump` uses the shorter of its timeout and the wait deadline ([session.rs](../clients/core/src/session.rs#L393-L407), [session.rs](../clients/core/src/session.rs#L468-L491)).

## 7. Drop animation

`cursorModel` is not one state enum. It has a spring position and velocity, an optional `cursorFlight`, a `HoldUntil` deadline, an optional `rippleState`, and `Ready` ([cursor.go](../desktop/internal/overlay/cursor.go#L119-L157)). The modes overlap:

- before the first tick, `Ready` is false;
- a flight moves the Drop along the Bézier and returns early from `step`;
- landing clears the flight, sets a ripple, and starts hold;
- during hold the ripple expires after 600 ms, then the spring pulls the Drop toward the real pointer plus `(24, 20)`;
- `FlyTo` can replace a flight from the current pose and clears the hold; it does not clear an existing ripple ([cursor.go](../desktop/internal/overlay/cursor.go#L162-L220), [overlay_windows.go](../desktop/internal/overlay/overlay_windows.go#L399-L428)).

An explicit single enum would lose the valid flight+ripple or hold+ripple combinations. The independent fields are the more accurate model.

## 8. Drawing lifecycle and hover

Each `Shape` carries `start`, `drawTime`, `until`, and `keep` ([shape.go](../desktop/internal/overlay/shape.go#L14-L35)). Its visual state is derived from the clock: fade in over 150 ms, draw over `drawTime`, hold until `until`, fade out over 800 ms, then the tick removes it. `keep` and zero `until` suppress expiry; answers never get an `until` ([render_windows.go](../desktop/internal/overlay/render_windows.go#L444-L471), [overlay_windows.go](../desktop/internal/overlay/overlay_windows.go#L286-L309), [overlay_windows.go](../desktop/internal/overlay/overlay_windows.go#L713-L737)). The list is capped at 24, a new shape with the same `@id` replaces the old one, and `erase`, `clear`, a dismiss click, and `DrawEvent` remove shapes ([overlay_windows.go](../desktop/internal/overlay/overlay_windows.go#L120-L156), [overlay_windows.go](../desktop/internal/overlay/overlay_windows.go#L343-L395)).

Hover is its own small state: `Overlay.hover` holds a shape `uid`; the tick recomputes it from the pointer and a hit test; the close button exists only for the hovered shape. The same tick writes `cursorModel.StopHover` from the stop-button rect when no shape was hit, so the pill draws its hover disc from the same pointer state ([interact_windows.go](../desktop/internal/overlay/interact_windows.go#L77-L126), [overlay_windows.go](../desktop/internal/overlay/overlay_windows.go#L683-L711), [state_pill_windows.go](../desktop/internal/overlay/state_pill_windows.go#L40-L69)).

## 9. Backend process lifecycle

`App` has no lifecycle enum. Running means `srv != nil`; the rest is inferred from nil or non-nil `brain`, `pybridge`, `control`, `clientCmd`, `backendCancel`, `backendURL`, `backendToken`, and the text in `backendNote` ([app.go](../desktop/app.go#L72-L105)). `GetSnapshot` turns this into `connected`, `unreachable`, or `off` ([app.go](../desktop/app.go#L461-L505)). The UI also accepts `starting`, which the backend never produces ([App.tsx](../desktop/frontend/src/App.tsx#L17-L21)).

`startBackendLocked` always stops the old backend first, then walks: sidecar → optional Python bridge → decider → server → control server → demo agent or persistent Rust client ([app.go](../desktop/app.go#L238-L416)). Backend-relevant settings changes, key saves/clears, and reset call the same restart path. Partial failures leave a half-populated backend plus a note. `stopBackendLocked` clears those fields; the overlay shapes and label are not reset by a restart.

## 10. Onboarding and the shell

The root UI gate is `!draft.onboarded`: loading → onboarding → shell, with shell views `home` and `settings` ([App.tsx](../desktop/frontend/src/App.tsx#L229-L250)). The wizard adds `step` (0, 1, 2), a copied settings object `s`, an `understood` checkbox, and its own `busy` and `error` ([Onboarding.tsx](../desktop/frontend/src/Onboarding.tsx#L18-L30)). Skip saves `onboarded: true` and jumps to Settings. Finish saves `onboarded: true` and the Demo mode override.

Two copies of the settings draft are live at once. The 900 ms snapshot poll updates `snap.settings` but never `draft`, so a server-side change is not reflected in an unsaved form. A save error during Finish is now shown by the wizard: `finishOnboarding` rethrows after setting the shell message, and [Onboarding.tsx](../desktop/frontend/src/Onboarding.tsx) catches it into a local error shown beside the Finish button ([App.tsx](../desktop/frontend/src/App.tsx#L178-L181), [Onboarding.tsx](../desktop/frontend/src/Onboarding.tsx#L26-L31)).

## 11. Voice capture and speech installs

`talkBusy` is a one-slot machine: idle → recognizing in a goroutine → `Submit` or return → idle. Presses during a pass are ignored; key-up is a no-op ([app.go](../desktop/app.go#L1006-L1029)). `speechInstallMu` serializes installs; `speechModels` holds only `installed` and `problem` flags, refreshed at backend start and around an install, so there is no persisted downloading state ([app.go](../desktop/app.go#L1039-L1096)). The Settings UI keeps its own `speechBusy` string alongside the app's lock. `speechMu` serializes spoken replies but has no visible state ([app.go](../desktop/app.go#L996-L1004)).

## Mode is explicit, but copied between processes

`modes.Mode` is a real enum and is not an implicit machine. Its copies are still state that has to agree. `settings.Mode` is reduced by `modes.Effective` for the provider and consent, `Session.mode` is chosen at handshake, every `WireCommand.Mode` repeats it, and the Rust client's `cfg.mode` is fixed when its process starts ([app.go](../desktop/app.go#L594-L607), [planning.go](../desktop/internal/server/planning.go#L841), [session.rs](../clients/core/src/session.rs#L523-L533)). Saving settings restarts the backend and refreshes all copies. `Server.SetMode` (the MCP `eddy_set_mode` path) changes only `Session.mode`; the running Rust client still checks commands against its launch mode and rejects the mismatch ([planning.go](../desktop/internal/server/planning.go#L973-L992), [safety.rs](../clients/core/src/safety.rs#L137-L158)).

## Small things not counted as machines

- `pendingRoutine` is a one-shot handoff from `input.text.append` to the next `planTask`; it is consumed once and cleared on start failure ([routines.go](../desktop/internal/server/routines.go#L221-L235)).
- Frame mappings, the 24-shape cap, element tables, and RPC request ids are caches or guards, not multi-state domain machines.
- `Mode`, `Decision`, `UserEventKind`, `ConfirmPolicy`, and `Platform` are explicit enums; their values label transitions in the machines above.
- `brainrpc.Client` and `pybridge.Client` each serialize id-tagged requests and close themselves after a timeout or context cancel; they have no multi-mode lifecycle beyond usable/closed.

## Still open

- `Session.mode` and the Rust client's launch mode still need one source, or a mode-change event sent to the client (see the mode section).
- Onboarding still keeps a copied draft that the snapshot poll never refreshes.
- Task states are still strings with several writers. The stop paths now refuse to overwrite a terminal task, but a single transition function or state type would be a larger refactor.
