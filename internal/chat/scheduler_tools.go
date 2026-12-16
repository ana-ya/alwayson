package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	mcpserver "github.com/triageagent-dev/alwayson/internal/mcp/server"
	"github.com/triageagent-dev/alwayson/internal/scheduler"
)

// SchedulerTools is attached only to interactive text chat.
type SchedulerTools struct {
	Base      Tools
	Scheduler *scheduler.Scheduler
}
type scheduleArgs struct {
	DelaySeconds int `json:"delay_seconds" jsonschema:"Delay in seconds, from 1 to 86400"`
}
type scheduledID struct {
	ID string `json:"id"`
}

func (t *SchedulerTools) Specs() []mcpserver.ToolSpec {
	var specs []mcpserver.ToolSpec
	if t.Base != nil {
		specs = append(specs, t.Base.Specs()...)
	}
	return append(specs,
		mcpserver.ToolSpec{Name: "schedule_cluster_report", Description: "Schedule a live cluster report after delay_seconds. For five minutes use 300 seconds.", InputSchema: schemaOf[scheduleArgs]()},
		mcpserver.ToolSpec{Name: "list_scheduled_tasks", Description: "List scheduled tasks belonging to this browser session.", InputSchema: schemaOf[struct{}]()},
		mcpserver.ToolSpec{Name: "get_scheduled_task", Description: "Retrieve a scheduled task's status and report by ID.", InputSchema: schemaOf[scheduledID]()})
}
func strictArgs(args map[string]any, dst any) error {
	if args == nil {
		args = map[string]any{}
	}
	b, err := json.Marshal(args)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}
func taskOutput(t scheduler.Task) map[string]any {
	b, _ := json.Marshal(t)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}
func (t *SchedulerTools) Call(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	switch name {
	case "schedule_cluster_report", "list_scheduled_tasks", "get_scheduled_task":
	default:
		if t.Base == nil {
			return nil, fmt.Errorf("unknown tool")
		}
		return t.Base.Call(ctx, name, args)
	}
	if t.Scheduler == nil {
		return nil, fmt.Errorf("scheduler unavailable")
	}
	switch name {
	case "schedule_cluster_report":
		var a scheduleArgs
		if err := strictArgs(args, &a); err != nil {
			return nil, err
		}
		if a.DelaySeconds < 1 || a.DelaySeconds > 86400 {
			return nil, fmt.Errorf("delay_seconds must be between 1 and 86400")
		}
		task, err := t.Scheduler.Schedule(ctx, time.Duration(a.DelaySeconds)*time.Second)
		if err != nil {
			return nil, err
		}
		return taskOutput(task), nil
	case "list_scheduled_tasks":
		if err := strictArgs(args, &struct{}{}); err != nil {
			return nil, err
		}
		return map[string]any{"tasks": t.Scheduler.List(ctx)}, nil
	default:
		var a scheduledID
		if err := strictArgs(args, &a); err != nil {
			return nil, err
		}
		if len(a.ID) != 32 {
			return nil, fmt.Errorf("invalid task ID")
		}
		task, err := t.Scheduler.Get(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		return taskOutput(task), nil
	}
}
