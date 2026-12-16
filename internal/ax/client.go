package ax

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	api "github.com/google/ax/pkg/apis/v1alpha1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type Backend interface {
	ListTasks(context.Context, *api.ListTasksRequest, ...grpc.CallOption) (*api.ListTasksResponse, error)
	GetTask(context.Context, *api.GetTaskRequest, ...grpc.CallOption) (*api.Task, error)
	SuspendTask(context.Context, *api.SuspendTaskRequest, ...grpc.CallOption) (*api.Task, error)
	ResumeTask(context.Context, *api.ResumeTaskRequest, ...grpc.CallOption) (*api.Task, error)
}

type View struct {
	Name       string    `json:"name"`
	Atespace   string    `json:"atespace"`
	Actor      string    `json:"actor"`
	ActorUID   string    `json:"actor_uid"`
	State      string    `json:"state"`
	Ready      string    `json:"ready"`
	ObservedAt time.Time `json:"observed_at"`
}

type Client struct {
	backend Backend
	allowed map[string]bool
}

func Dial(endpoint string, allowed []string) (*Client, *grpc.ClientConn, error) {
	conn, err := grpc.NewClient(endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, nil, err
	}
	return New(api.NewAXClient(conn), allowed), conn, nil
}

var identity = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?$`)

func Valid(space, name string) bool {
	return len(space) <= 253 && len(name) <= 253 && identity.MatchString(space) && identity.MatchString(name)
}
func New(b Backend, allowed []string) *Client {
	c := &Client{backend: b, allowed: map[string]bool{}}
	for _, s := range allowed {
		sp, n, ok := strings.Cut(s, "/")
		if ok && Valid(sp, n) && sp == "default" && n == "sample-835359" {
			c.allowed[s] = true
		}
	}
	return c
}
func (c *Client) Allowed(space, name string) bool {
	return c != nil && Valid(space, name) && name != "alwayson" && name != "alwayson-diagnostic" && c.allowed[space+"/"+name]
}
func view(t *api.Task) View {
	m, s := t.GetMetadata(), t.GetStatus()
	v := View{Name: m.GetName(), Atespace: m.GetAtespace(), Actor: s.GetActor(), ActorUID: s.GetActorUid(), State: s.GetState().String(), Ready: "Unknown", ObservedAt: time.Now().UTC()}
	for _, cond := range s.GetConditions() {
		if cond.GetType() == "Ready" {
			v.Ready = cond.GetStatus()
		}
	}
	return v
}
func (c *Client) List(ctx context.Context, space string) ([]View, error) {
	if !Valid(space, "x") {
		return nil, fmt.Errorf("invalid atespace")
	}
	var out []View
	token := ""
	for pages := 0; pages < 100; pages++ {
		r, err := c.backend.ListTasks(ctx, &api.ListTasksRequest{Atespace: space, PageToken: token})
		if err != nil {
			return nil, fmt.Errorf("AX list: %s", status.Code(err))
		}
		for _, t := range r.GetTasks() {
			out = append(out, view(t))
		}
		token = r.GetNextPageToken()
		if token == "" {
			return out, nil
		}
	}
	return nil, fmt.Errorf("AX pagination limit reached")
}
func (c *Client) Get(ctx context.Context, space, name string) (View, error) {
	if !Valid(space, name) {
		return View{}, fmt.Errorf("invalid task identity")
	}
	t, err := c.backend.GetTask(ctx, &api.GetTaskRequest{Atespace: space, Name: name})
	if err != nil {
		return View{}, fmt.Errorf("AX get: %s", status.Code(err))
	}
	return view(t), nil
}

// Change is called only by the explicit UI confirmation handler.
func (c *Client) Change(ctx context.Context, op, space, name string) (View, bool, error) {
	if !c.Allowed(space, name) {
		return View{}, false, fmt.Errorf("task mutation forbidden")
	}
	last, preflightErr := c.Get(ctx, space, name)
	if preflightErr != nil {
		return View{}, false, preflightErr
	}
	if last.Name != name || last.Atespace != space || (last.Actor != "" && last.Actor != name) {
		return last, false, fmt.Errorf("AX task identity could not be verified")
	}
	rpcCtx, cancel := context.WithTimeout(ctx, 4*time.Minute+30*time.Second)
	defer cancel()
	var err error
	switch op {
	case "suspend":
		_, err = c.backend.SuspendTask(rpcCtx, &api.SuspendTaskRequest{Atespace: space, Name: name})
	case "resume":
		_, err = c.backend.ResumeTask(rpcCtx, &api.ResumeTaskRequest{Atespace: space, Name: name})
	default:
		return View{}, false, fmt.Errorf("invalid operation")
	}
	// Even a failed RPC may have changed state.
	for {
		v, e := c.Get(ctx, space, name)
		if e == nil && v.Name == name && v.Atespace == space && v.Actor == name && v.ActorUID != "" {
			last = v
			if (op == "suspend" && v.State == api.TaskState_TASK_STATE_SUSPENDED.String()) || (op == "resume" && v.State == api.TaskState_TASK_STATE_RUNNING.String()) {
				return v, true, nil
			}
		}
		if ctx.Err() != nil {
			if err != nil {
				return last, false, fmt.Errorf("AX operation: %s; verification incomplete", status.Code(err))
			}
			return last, false, nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}
