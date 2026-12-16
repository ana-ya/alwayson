package chat

import (
	"context"
	"testing"

	"github.com/triageagent-dev/alwayson/internal/ax"
)

func TestAXToolsRequireConfirmation(t *testing.T) {
	c := &ax.Confirmations{Client: ax.New(nil, []string{"default/sample-835359"})}
	tools := &AXTools{Base: &fakeTools{}, Confirm: c}
	for _, name := range []string{"suspend_ax_task", "resume_ax_task"} {
		result, err := tools.Call(context.Background(), name, map[string]any{"atespace": "default", "name": "sample-835359", "confirmed": true})
		if err != nil || result["confirmation_id"] == nil || result["status"] != "awaiting user confirmation" {
			t.Fatal(result, err)
		}
		if _, err := tools.Call(context.Background(), name, map[string]any{"atespace": "default", "name": "alwayson"}); err == nil {
			t.Fatal("self allowed")
		}
	}
}
