# Request and planner flow

This is the path from a user request or MCP tool call to a line that runs, gets refused, or is drawn. The Go session owns the loop; the Python and Rust children answer narrow questions.

## Planning the next turn

`Server.RunTask` creates a task. The planner loop takes the latest frame and assembles a `PlanRequest` with the task, mode, language, frame, prior feedback, notes, memory, task list, and accessibility element lines where the client supplies them. The Python bridge receives that request and returns planner text using the original provider adapters and prompt code from `src/eddy/`. Provider keys are passed only to the bridge process through environment variables supplied from the DPAPI store. Demo has a built-in fallback when Python or a provider key is not available.

Planner text is split into command lines. The Rust sidecar parses each line through `brainrpc.Client`; the parsed result is what the session acts on. The Rust brain also holds the hard gate rules. The Go decider answers bounded questions such as risk, plan staleness, and completion. Mode rules and the decider feed the gate; neither bypasses it.

The planner loop owns turns, confirmations, feedback, and the next fresh frame. The Python bridge never sends input. The client acknowledges commands, and the next frame comes back through the server.

After a turn that ran commands, the loop waits up to 1.5 s (`AppResponseTimeout`) for a newer frame. The Windows capture sends a change within its 250 ms poll and sends a 1 s heartbeat when the screen did not change, so the wait gets a fresh timestamp either way. It counts as a visible change only when `frameChanges` rose or the mean abs difference is at least `ChangeThreshold` (1.5).

After a planner call returns, the loop compares the newest frame with the one the planner saw. `changed_rect` smaller than 2% of the frame, an empty heartbeat rect, or an area already recorded as changing on its own is ignored. Any other unexpected change asks the decider's `needs_replan` question; at p >= 0.6 the loop drops that script and re-plans from the new screenshot with the reference's feedback. The Go planner bridge is not streamed, so this runs when the call returns, not while the model writes.

## One parsed line

`Session.runParsed` is the shared path for a parsed line, whether it came from the planner or from `eddy_act`. In order, it:

1. Checks the mode. Guide uses its own allow list; drive needs app consent; the rest use the regular mode rules.
2. Asks the Rust gate with a gate handle. A `deny` result stops here. A `confirm` result, a risk check, or the decider's score may require user confirmation; a refusal returns `denied`.
3. For a non-overlay pointer action, maps the target to a screen point and calls `Overlay.FlyTo`. The action is not delayed by the flight.
4. For an overlay verb, calls `Overlay.ApplyDraw` with mapped screen arguments and commits the gate. `point_at` also starts its own flight here.
5. Otherwise creates a wire command with a new command id and the frame sequence, sends it to the client, and waits for its `command.result`.
6. After success, records the result time, commits the gate decision, and applies any remaining overlay arguments.

A `clear` line goes through the overlay path too. A failed client result returns `command_failed` to the caller. The result channel is registered before the command is sent, so a fast client cannot race the wait.

Confirmation and command waits are cancellable. Stop, session close, and task cancellation reach the run's context, including an MCP `Act` run. When a task or `Act` ends, or an input NACK arrives, the server clears the stored held-input report and commits a release-all to the gate, so a held modifier cannot outlive the client releasing it. A gate check also receives the held keys reported by the client, normalized by the Rust gate.

## From a frame point to a screen point

Frame pixels are converted before either a drawing or a pointer action is sent. The session looks up the frame mapping by sequence. It uses the display origin and point size from the client's session handshake, or the private capture region from `frame.meta`, scaled against the JPEG frame size. The details and the box half-pixel adjustment are in [Runtime architecture](architecture.md#wire-protocol-frames-and-coordinates).

## Pointer lane

`desktop/internal/server/pointerlane.go` handles a `point "click the Save button"` line. It matches the words against visible names in the latest accessibility element table, then turns the best element into a click, double-click, or `point_at` line. That line goes through the same gate and result path as any other command.

This is a word-overlap heuristic. It is not the reference's external Dexter pointer server and it does not use a model.

## Worked example

An MCP `eddy_act` with `click 480 270` uses the latest frame, parses the line in the Rust brain, and reaches `runParsed`. The gate allows it. `actionTarget` maps `(480, 270)` through the frame mapping and calls `Overlay.FlyTo`. The session sends the same click to the Rust Windows client, waits for its result, and commits the gate. The click happens at once; the Drop flight and ripple are visual feedback.
