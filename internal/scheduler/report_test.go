package scheduler

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeKube struct {
	fail  string
	calls int
}

func (f *fakeKube) Call(_ context.Context, name string, a map[string]any) (map[string]any, error) {
	f.calls++
	if f.fail == "all" || f.fail == name {
		return nil, errors.New("unavailable")
	}
	if name == "k8s_events_list" {
		if a["fieldSelector"] != "type=Warning" {
			return nil, errors.New("bad selector")
		}
		return map[string]any{"items": []any{
			map[string]any{"Type": "Warning", "Timestamp": time.Now().UTC().Format(time.RFC3339), "Reason": "FailedScheduling", "InvolvedObject": "Pod/p"},
			map[string]any{"Type": "Warning", "Timestamp": time.Now().Add(-2 * time.Hour).Format(time.RFC3339), "Reason": "OldWarning"},
		}}, nil
	}
	if name != "k8s_resources_list" {
		return nil, errors.New("unexpected tool")
	}
	switch a["kind"] {
	case "Node":
		if a["continue"] == "next" {
			return map[string]any{"result": []any{map[string]any{"Name": "node/b", "Status": "NotReady"}}}, nil
		}
		return map[string]any{"result": []any{map[string]any{"Name": "node/a", "Status": "Ready"}}, "continue": "next"}, nil
	case "Pod":
		return map[string]any{"result": []any{
			map[string]any{"Name": "pod/system", "Namespace": "kube-system", "Status": "Running", "Ready": "1/1"},
			map[string]any{"Name": "pod/bad", "Namespace": "default", "Status": "CrashLoopBackOff", "Ready": "0/1"},
		}}, nil
	case "Deployment":
		return map[string]any{"result": []any{map[string]any{"Name": "deployment/app", "Namespace": "default", "Ready": "0/2"}}}, nil
	}
	return nil, errors.New("unexpected kind")
}
func TestClusterReport(t *testing.T) {
	f := &fakeKube{}
	report, err := ClusterReport(f)(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"node/b NotReady", "CrashLoopBackOff", "Infrastructure pod", "deployment/app", "FailedScheduling", "Healthy=1, unhealthy=1"} {
		if !strings.Contains(report, part) {
			t.Errorf("missing %q in %s", part, report)
		}
	}
	if strings.Contains(report, "OldWarning") || f.calls != 6 {
		t.Fatal(report, f.calls)
	}
}
func TestClusterReportPartialAndFailure(t *testing.T) {
	report, err := ClusterReport(&fakeKube{fail: "k8s_events_list"})(context.Background())
	if err != nil || !strings.Contains(report, "Unavailable") {
		t.Fatal(report, err)
	}
	if _, err = ClusterReport(&fakeKube{fail: "all"})(context.Background()); err == nil {
		t.Fatal("expected failure")
	}
}
func TestInvalidMCPResponse(t *testing.T) {
	if _, _, err := listRows(context.Background(), invalidKube{}, "x", nil); err == nil {
		t.Fatal("invalid response accepted")
	}
}

type invalidKube struct{}

func (invalidKube) Call(context.Context, string, map[string]any) (map[string]any, error) {
	return map[string]any{"error": "upstream tool returned an error"}, nil
}
