package chat

import (
	"context"
	"fmt"
	"time"

	"github.com/triageagent-dev/alwayson/internal/ax"
	mcpserver "github.com/triageagent-dev/alwayson/internal/mcp/server"
)

type AXTools struct {
	Base    Tools
	Confirm *ax.Confirmations
}
type spaceArgs struct {
	Atespace string `json:"atespace"`
}
type taskArgs struct {
	Atespace string `json:"atespace"`
	Name     string `json:"name"`
}

func (t *AXTools) Specs() []mcpserver.ToolSpec {
	var out []mcpserver.ToolSpec
	if t.Base != nil {
		out = append(out, t.Base.Specs()...)
	}
	return append(out,
		mcpserver.ToolSpec{Name: "list_ax_tasks", Description: "List AX tasks and observed actor states in an atespace (default: default).", InputSchema: schemaOf[spaceArgs]()},
		mcpserver.ToolSpec{Name: "get_ax_task", Description: "Describe the observed state of one AX task.", InputSchema: schemaOf[taskArgs]()},
		mcpserver.ToolSpec{Name: "suspend_ax_task", Description: "Propose suspension of an authorized AX task. The user must confirm in the UI.", InputSchema: schemaOf[taskArgs]()},
		mcpserver.ToolSpec{Name: "resume_ax_task", Description: "Propose resumption of an authorized AX task. The user must confirm in the UI.", InputSchema: schemaOf[taskArgs]()})
}
func (t *AXTools) Call(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	switch name {
	case "list_ax_tasks", "get_ax_task", "suspend_ax_task", "resume_ax_task":
	default:
		if t.Base == nil {
			return nil, fmt.Errorf("unknown tool")
		}
		return t.Base.Call(ctx, name, args)
	}
	if t.Confirm == nil || t.Confirm.Client == nil {
		return nil, fmt.Errorf("AX disabled")
	}
	var a taskArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.Atespace == "" {
		a.Atespace = "default"
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	switch name {
	case "list_ax_tasks":
		list, err := t.Confirm.Client.List(ctx, a.Atespace)
		return map[string]any{"tasks": list}, err
	case "get_ax_task":
		v, err := t.Confirm.Client.Get(ctx, a.Atespace, a.Name)
		return map[string]any{"task": v}, err
	default:
		op := "suspend"
		if name == "resume_ax_task" {
			op = "resume"
		}
		id, err := t.Confirm.Propose(ctx, op, a.Atespace, a.Name)
		if err != nil {
			return nil, err
		}
		return map[string]any{"confirmation_id": id, "operation": op, "atespace": a.Atespace, "name": a.Name, "status": "awaiting user confirmation"}, nil
	}
}
