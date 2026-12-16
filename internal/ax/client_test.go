package ax

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	api "github.com/google/ax/pkg/apis/v1alpha1"
	"google.golang.org/grpc"
)

type fake struct {
	state api.TaskState
	calls int
	fail  bool
	stuck bool
}

func (f *fake) task() *api.Task {
	return &api.Task{Metadata: &api.ObjectMeta{Name: "sample-835359", Atespace: "default"}, Status: &api.TaskStatus{Actor: "sample-835359", ActorUid: "uid", State: f.state}, Spec: &api.TaskSpec{Env: []*api.EnvVar{{Name: "SECRET", Value: "sensitive"}}}}
}
func (f *fake) ListTasks(context.Context, *api.ListTasksRequest, ...grpc.CallOption) (*api.ListTasksResponse, error) {
	if f.fail {
		return nil, errors.New("connection failed")
	}
	return &api.ListTasksResponse{Tasks: []*api.Task{f.task()}}, nil
}
func (f *fake) GetTask(context.Context, *api.GetTaskRequest, ...grpc.CallOption) (*api.Task, error) {
	if f.fail {
		return nil, errors.New("connection failed")
	}
	return f.task(), nil
}
func (f *fake) SuspendTask(context.Context, *api.SuspendTaskRequest, ...grpc.CallOption) (*api.Task, error) {
	f.calls++
	if !f.stuck {
		f.state = api.TaskState_TASK_STATE_SUSPENDED
	}
	return f.task(), nil
}
func (f *fake) ResumeTask(context.Context, *api.ResumeTaskRequest, ...grpc.CallOption) (*api.Task, error) {
	f.calls++
	if !f.stuck {
		f.state = api.TaskState_TASK_STATE_RUNNING
	}
	return f.task(), nil
}
func TestLifecycle(t *testing.T) {
	f := &fake{state: api.TaskState_TASK_STATE_RUNNING}
	c := New(f, []string{"default/sample-835359", "default/alwayson", "default/alwayson-diagnostic"})
	ctx := context.Background()
	list, err := c.List(ctx, "default")
	if err != nil || len(list) != 1 || list[0].ActorUID != "uid" {
		t.Fatalf("list %v %v", list, err)
	}
	v, err := c.Get(ctx, "default", "sample-835359")
	if err != nil || v.State != f.state.String() {
		t.Fatal(v, err)
	}
	for _, op := range []string{"suspend", "resume"} {
		v, ok, err := c.Change(ctx, op, "default", "sample-835359")
		if err != nil || !ok || v.State != f.state.String() {
			t.Fatal(v, ok, err)
		}
	}
	for _, name := range []string{"alwayson", "alwayson-diagnostic", "other"} {
		if _, _, err := c.Change(ctx, "suspend", "default", name); err == nil {
			t.Fatal("allowed", name)
		}
	}
	if _, _, err := c.Change(ctx, "resume", "other", "sample-835359"); err == nil {
		t.Fatal("wrong space")
	}
	if f.calls != 2 {
		t.Fatal(f.calls)
	}
}
func TestConfirmationAndTimeout(t *testing.T) {
	f := &fake{stuck: true}
	c := &Confirmations{Client: New(f, []string{"default/sample-835359"})}
	if _, _, err := c.Confirm(context.Background(), "fake"); err == nil {
		t.Fatal("missing consent")
	}
	id, err := c.Propose("suspend", "default", "sample-835359")
	if err != nil {
		t.Fatal(err)
	}
	if f.calls != 0 {
		t.Fatal("proposal mutated")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, ok, _ := c.Confirm(ctx, id)
	if ok {
		t.Fatal("unverified state accepted")
	}
	if _, _, err := c.Confirm(context.Background(), id); err == nil {
		t.Fatal("reused token")
	}
}
func TestConnectionFailure(t *testing.T) {
	c := New(&fake{fail: true}, nil)
	if _, err := c.List(context.Background(), "default"); err == nil {
		t.Fatal("list")
	}
	if _, err := c.Get(context.Background(), "default", "sample-835359"); err == nil {
		t.Fatal("get")
	}
}

func TestSanitizedView(t *testing.T) {
	b, err := json.Marshal(view((&fake{}).task()))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"sensitive", "SECRET", "spec", "env"} {
		if strings.Contains(string(b), s) {
			t.Fatalf("sensitive field %q in %s", s, b)
		}
	}
}
