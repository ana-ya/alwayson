package main

import (
	"context"
	"flag"
	"testing"

	"github.com/triageagent-dev/alwayson/internal/ax"
	"github.com/triageagent-dev/alwayson/internal/chat"
	"github.com/triageagent-dev/alwayson/internal/config"
	"github.com/triageagent-dev/alwayson/internal/llm"
	mcpserver "github.com/triageagent-dev/alwayson/internal/mcp/server"
	"github.com/triageagent-dev/alwayson/internal/scheduler"
	"github.com/triageagent-dev/alwayson/internal/ui"
)

type schedulerTestTools struct{ missing bool }

func (f schedulerTestTools) Specs() []mcpserver.ToolSpec {
	out := []mcpserver.ToolSpec{{Name: "get_issues"}, {Name: "k8s_resources_list"}}
	if !f.missing {
		out = append(out, mcpserver.ToolSpec{Name: "k8s_events_list"})
	}
	return out
}
func (schedulerTestTools) Call(_ context.Context, name string, _ map[string]any) (map[string]any, error) {
	return map[string]any{"tool": name}, nil
}

type schedulerTestModel struct{}

func (schedulerTestModel) Generate(_ context.Context, req llm.Request) (llm.Response, error) {
	if len(req.Turns) > 0 && req.Turns[len(req.Turns)-1].Role == "tool" {
		return llm.Response{Text: "Issues retrieved."}, nil
	}
	return llm.Response{Calls: []llm.ToolCall{{Name: "get_issues"}}}, nil
}
func TestSchedulerOptIn(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		args                     []string
		gem, xray, missing, want bool
	}{
		{"default", nil, true, true, false, false},
		{"gemini and UI", []string{"--gemini", "--ui", "--mcp-listen=:8090"}, true, true, false, false},
		{"explicit", []string{"--gemini", "--mcp-listen=:8090", "--scheduler-enabled"}, true, true, false, true},
		{"no Gemini client", []string{"--gemini", "--mcp-listen=:8090", "--scheduler-enabled"}, false, true, false, false},
		{"no X-Ray", []string{"--gemini", "--mcp-listen=:8090", "--scheduler-enabled"}, true, false, false, false},
		{"missing Kubernetes tool", []string{"--gemini", "--mcp-listen=:8090", "--scheduler-enabled"}, true, true, true, false},
		{"UI disabled", []string{"--gemini", "--ui=false", "--mcp-listen=:8090", "--scheduler-enabled"}, true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Default()
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			cfg.AddFlags(fs)
			if err := fs.Parse(tc.args); err != nil {
				t.Fatal(err)
			}
			if got := schedulerReady(cfg, tc.gem, tc.xray, schedulerTestTools{tc.missing}); got != tc.want {
				t.Fatalf("ready=%v want %v", got, tc.want)
			}
			if tc.name == "default" && cfg.SchedulerEnabled {
				t.Fatal("scheduler enabled by default")
			}
		})
	}
}
func TestInteractiveSchedulerWiring(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		tools := schedulerTestTools{}
		engine := &chat.Engine{Tools: tools, LLM: schedulerTestModel{}}
		opts := ui.Options{Chat: engine}
		var sched *scheduler.Scheduler
		if enabled {
			sched = scheduler.New(nil, nil)
		}
		wireInteractiveTools(&opts, engine, tools, &ax.Confirmations{}, sched)
		names := map[string]bool{}
		for _, d := range engine.ToolDecls() {
			names[d.Name] = true
		}
		if names["schedule_cluster_report"] != enabled || names["list_scheduled_tasks"] != enabled || names["get_scheduled_task"] != enabled {
			t.Fatalf("enabled=%v unexpected tools %v", enabled, names)
		}
		if !names["get_issues"] || !names["suspend_ax_task"] {
			t.Fatal("existing chat or AX tools missing")
		}
		if (opts.Scheduler != nil) != enabled {
			t.Fatal("notification polling configuration mismatch")
		}
		for _, d := range opts.VoiceChat.ToolDecls() {
			if d.Name == "schedule_cluster_report" || d.Name == "suspend_ax_task" {
				t.Fatal("interactive tool leaked to voice")
			}
		}
		var answer string
		err := engine.Run(context.Background(), []chat.Message{{Role: "user", Text: "List issues"}}, func(e chat.Event) {
			if e.Type == "text" {
				answer = e.Text
			}
		})
		if err != nil || answer != "Issues retrieved." {
			t.Fatalf("chat: %q %v", answer, err)
		}
	}
}
