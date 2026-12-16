package chat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/triageagent-dev/alwayson/internal/browsersession"
	"github.com/triageagent-dev/alwayson/internal/scheduler"
)

func schedulerSession(m *browsersession.Manager) context.Context {
	var ctx context.Context
	m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { ctx = r.Context() })).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://localhost/", nil))
	return ctx
}
func TestSchedulerToolsValidationAndOwnership(t *testing.T) {
	m := browsersession.New()
	owner, other := schedulerSession(m), schedulerSession(m)
	s := scheduler.New(nil, nil)
	s.Start(context.Background())
	defer s.Stop()
	tools := &SchedulerTools{Scheduler: s}
	for _, args := range []map[string]any{
		{}, {"delay_seconds": 0}, {"delay_seconds": 86401}, {"delay_seconds": 1.5},
		{"delay_seconds": 300, "session_id": "forged"}, {"delay_seconds": "300"},
	} {
		if _, err := tools.Call(owner, "schedule_cluster_report", args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	task, err := tools.Call(owner, "schedule_cluster_report", map[string]any{"delay_seconds": 300})
	if err != nil {
		t.Fatal(err)
	}
	id := task["id"].(string)
	if _, err = tools.Call(other, "get_scheduled_task", map[string]any{"id": id}); err == nil {
		t.Fatal("cross-session access")
	}
	if _, err = tools.Call(owner, "get_scheduled_task", map[string]any{"id": id}); err != nil {
		t.Fatal(err)
	}
	if _, err = tools.Call(context.Background(), "schedule_cluster_report", map[string]any{"delay_seconds": 1}); err == nil {
		t.Fatal("missing session")
	}
	if _, err = tools.Call(owner, "list_scheduled_tasks", map[string]any{"session_id": "forged"}); err == nil {
		t.Fatal("unexpected argument")
	}
}
