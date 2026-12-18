// Package mcp is the Go port of Eddy's MCP tools. Transport and JSON-RPC
// come from github.com/mark3labs/mcp-go; the controller is the same running
// session the WebSocket brain uses (so modes, gates and confirmations agree).
package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/d3uceY/eddy/desktop/internal/decider"
	"github.com/d3uceY/eddy/desktop/internal/server"
)

// Controller is the subset of the Go server the MCP tools need. Tests use a
// fake; the binary uses ForServer.
type Controller interface {
	Observe(ctx context.Context) (server.ObserveResult, error)
	RunTask(ctx context.Context, text, mode, provider, decider string) (server.TaskRecord, error)
	TaskStatus(ctx context.Context, id int64) (server.TaskRecord, error)
	Tasks(ctx context.Context) []server.TaskRecord
	Act(ctx context.Context, lines []string) ([]string, error)
	Decide(ctx context.Context, qs []decider.Question) ([]decider.Answer, error)
	Stop(ctx context.Context) error
	SetMode(ctx context.Context, mode string) error
}

type serverControl struct{ s *server.Server }

func ForServer(s *server.Server) Controller { return serverControl{s: s} }
func (c serverControl) Observe(ctx context.Context) (server.ObserveResult, error) {
	return c.s.Observe(ctx)
}
func (c serverControl) RunTask(ctx context.Context, text, mode, provider, deciderName string) (server.TaskRecord, error) {
	return c.s.RunTask(ctx, text, mode, provider, deciderName)
}
func (c serverControl) TaskStatus(ctx context.Context, id int64) (server.TaskRecord, error) {
	return c.s.TaskStatus(id)
}
func (c serverControl) Tasks(ctx context.Context) []server.TaskRecord { return c.s.Tasks() }
func (c serverControl) Act(ctx context.Context, lines []string) ([]string, error) {
	return c.s.Act(ctx, lines)
}
func (c serverControl) Decide(ctx context.Context, qs []decider.Question) ([]decider.Answer, error) {
	return c.s.Decide(ctx, qs)
}
func (c serverControl) Stop(ctx context.Context) error                 { return c.s.Stop(ctx) }
func (c serverControl) SetMode(ctx context.Context, mode string) error { return c.s.SetMode(ctx, mode) }

const instructions = "Eddy controls this computer through a live app session. " +
	"eddy_observe shows the latest screen frame; eddy_run_task starts a task; " +
	"poll eddy_task_status until its state is done or stopped. All actions go through the same safety gate and input mode as the desktop app."

// New builds the MCP server with the same nine tool names as the Python one.
func New(ctrl Controller) *mcpserver.MCPServer {
	s := mcpserver.NewMCPServer("eddy", "0.4.0",
		mcpserver.WithToolCapabilities(false), mcpserver.WithInstructions(instructions), mcpserver.WithRecovery())
	add := func(tool mcpgo.Tool, h mcpserver.ToolHandlerFunc) { s.AddTool(tool, h) }

	add(mcpgo.NewTool("eddy_observe", mcpgo.WithDescription("Return the latest JPEG, frame sequence, mode, label and task states.")), observeHandler(ctrl))
	add(mcpgo.NewTool("eddy_run_task",
		mcpgo.WithDescription("Start a task in mode, or in the app's current mode (Background by default; dry-run without the app). Poll eddy_task_status with task_id. Drive needs explicit app consent."),
		mcpgo.WithString("text", mcpgo.Required(), mcpgo.Description("The request to carry out.")),
		mcpgo.WithString("mode", mcpgo.Description("dry-run, background, drive or guide; leave empty for the session's mode."), mcpgo.Enum("dry-run", "background", "drive", "guide")),
		mcpgo.WithString("provider"), mcpgo.WithString("decider")), runTaskHandler(ctrl))
	add(mcpgo.NewTool("eddy_task_status",
		mcpgo.WithDescription("Look up one task by the numeric task_id eddy_run_task returned, as id. An unknown id never answers for another task."),
		mcpgo.WithInteger("id", mcpgo.Required(), mcpgo.Description("The task_id returned when the task started."))), taskStatusHandler(ctrl))
	add(mcpgo.NewTool("eddy_tasks", mcpgo.WithDescription("List this session's active, queued, done and stopped tasks. Each has outcome: needs_input, completed, stopped, or null while active/queued.")), tasksHandler(ctrl))
	add(mcpgo.NewTool("eddy_act",
		mcpgo.WithDescription("Run validated command lines in order through safety in the current mode. Coordinates are JPEG pixels."),
		mcpgo.WithArray("lines", mcpgo.Required(), mcpgo.Description("One command line per item."), mcpgo.Items(map[string]any{"type": "string"}))), actHandler(ctrl))
	add(mcpgo.NewTool("eddy_point",
		mcpgo.WithDescription("Hand one short mouse step, e.g. 'Click the Apply button', to the pointer lane. It runs through safety in the current mode."),
		mcpgo.WithString("instruction", mcpgo.Required())), pointHandler(ctrl))
	add(mcpgo.NewTool("eddy_decide",
		mcpgo.WithDescription("Ask predicate, choice (options) or score (levels) questions about the screen without acting."),
		mcpgo.WithArray("questions", mcpgo.Required(),
			mcpgo.Description("Typed questions: name, kind, instructions, optional options/levels."),
			mcpgo.Items(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":         map[string]any{"type": "string"},
					"kind":         map[string]any{"type": "string", "enum": []string{"predicate", "choice", "score"}},
					"instructions": map[string]any{"type": "string"},
					"options":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"levels":       map[string]any{"type": "integer", "minimum": 2, "maximum": 10},
				},
				"required": []string{"name", "kind", "instructions"},
			}))), decideHandler(ctrl))
	add(mcpgo.NewTool("eddy_stop", mcpgo.WithDescription("Cancel the current task and pending commands. A fresh frame is required to resume.")), stopHandler(ctrl))
	add(mcpgo.NewTool("eddy_set_mode",
		mcpgo.WithDescription("Select a supported input mode while idle. Only the app can grant drive consent."),
		mcpgo.WithString("mode", mcpgo.Required(), mcpgo.Enum("dry-run", "background", "drive", "guide"))), setModeHandler(ctrl))
	return s
}

func toolError(err error) *mcpgo.CallToolResult {
	if err == nil {
		return mcpgo.NewToolResultError("unknown error")
	}
	return mcpgo.NewToolResultError(err.Error())
}

func observeHandler(c Controller) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		o, err := c.Observe(ctx)
		if err != nil {
			return toolError(err), nil
		}
		meta, err := json.Marshal(struct {
			Seq   uint32              `json:"seq"`
			Label string              `json:"label"`
			Mode  string              `json:"mode"`
			Tasks []server.TaskRecord `json:"tasks"`
		}{o.Seq, o.Label, o.Mode, o.Tasks})
		if err != nil {
			return toolError(err), nil
		}
		return &mcpgo.CallToolResult{Content: []mcpgo.Content{
			mcpgo.NewTextContent(string(meta)),
			mcpgo.NewImageContent(base64.StdEncoding.EncodeToString(o.JPEG), "image/jpeg"),
		}}, nil
	}
}

func runTaskHandler(c Controller) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		text, err := req.RequireString("text")
		if err != nil {
			return toolError(err), nil
		}
		t, err := c.RunTask(ctx, text, req.GetString("mode", ""), req.GetString("provider", ""), req.GetString("decider", ""))
		if err != nil {
			return toolError(err), nil
		}
		return mcpgo.NewToolResultJSON(t)
	}
}
func taskStatusHandler(c Controller) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		id, err := req.RequireInt("id")
		if err != nil {
			return toolError(err), nil
		}
		t, err := c.TaskStatus(ctx, int64(id))
		if err != nil {
			return toolError(err), nil
		}
		return mcpgo.NewToolResultJSON(t)
	}
}
func tasksHandler(c Controller) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		return mcpgo.NewToolResultJSON(c.Tasks(ctx))
	}
}
func actHandler(c Controller) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		lines, err := req.RequireStringSlice("lines")
		if err != nil {
			return toolError(err), nil
		}
		if len(lines) == 0 {
			return toolError(errors.New("lines needs at least one command line")), nil
		}
		out, err := c.Act(ctx, lines)
		if err != nil {
			return toolError(err), nil
		}
		return mcpgo.NewToolResultJSON(out)
	}
}
func pointHandler(c Controller) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		instruction, err := req.RequireString("instruction")
		if err != nil {
			return toolError(err), nil
		}
		instruction = strings.TrimSpace(instruction)
		if instruction == "" {
			return toolError(errors.New("point needs an instruction, e.g. 'Click the \"Apply\" button'")), nil
		}
		quoted := strings.ReplaceAll(strings.ReplaceAll(instruction, "\\", "\\\\"), "\"", "\\\"")
		out, err := c.Act(ctx, []string{"point \"" + quoted + "\""})
		if err != nil {
			return toolError(err), nil
		}
		return mcpgo.NewToolResultJSON(out)
	}
}
func decideHandler(c Controller) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		args := req.GetArguments()
		raw, ok := args["questions"]
		if !ok {
			return toolError(errors.New("questions is required")), nil
		}
		b, err := json.Marshal(raw)
		if err != nil {
			return toolError(err), nil
		}
		var qs []decider.Question
		if err := json.Unmarshal(b, &qs); err != nil {
			return toolError(fmt.Errorf("invalid questions: %w", err)), nil
		}
		if len(qs) == 0 {
			return toolError(errors.New("questions needs at least one question")), nil
		}
		for i := range qs {
			if err := ValidateQuestion(qs[i]); err != nil {
				return toolError(fmt.Errorf("question %d: %w", i, err)), nil
			}
		}
		ans, err := c.Decide(ctx, qs)
		if err != nil {
			return toolError(err), nil
		}
		return mcpgo.NewToolResultJSON(ans)
	}
}
func stopHandler(c Controller) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		if err := c.Stop(ctx); err != nil {
			return toolError(err), nil
		}
		return mcpgo.NewToolResultJSON(map[string]bool{"stopped": true})
	}
}
func setModeHandler(c Controller) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		mode, err := req.RequireString("mode")
		if err != nil {
			return toolError(err), nil
		}
		if err := c.SetMode(ctx, mode); err != nil {
			return toolError(err), nil
		}
		return mcpgo.NewToolResultJSON(map[string]string{"mode": mode})
	}
}

// ValidateQuestion mirrors the Python Decision pydantic model limits.
func ValidateQuestion(q decider.Question) error {
	if strings.TrimSpace(q.Name) == "" {
		return errors.New("name is required")
	}
	switch q.Kind {
	case decider.Predicate, decider.Choice, decider.Score:
	default:
		return errors.New("kind must be predicate, choice or score")
	}
	if strings.TrimSpace(q.Instructions) == "" {
		return errors.New("instructions is required")
	}
	if q.Levels != nil && (*q.Levels < 2 || *q.Levels > 10) {
		return errors.New("levels must be between 2 and 10")
	}
	return nil
}

// ServeStdio runs the mcp-go stdio transport until EOF (the binary's `mcp` mode).
func ServeStdio(ctrl Controller) error { return mcpserver.ServeStdio(New(ctrl)) }
