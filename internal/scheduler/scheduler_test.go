package scheduler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/triageagent-dev/alwayson/internal/browsersession"
)

func testSession(t *testing.T, m *browsersession.Manager) context.Context {
	t.Helper()
	var ctx context.Context
	m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { ctx = r.Context() })).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://localhost/", nil))
	if browsersession.FromContext(ctx) == "" {
		t.Fatal("session missing")
	}
	return ctx
}
func waitState(t *testing.T, s *Scheduler, ctx context.Context, id string, want State) Task {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		task, err := s.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State == want {
			return task
		}
		time.Sleep(5 * time.Millisecond)
	}
	task, _ := s.Get(ctx, id)
	t.Fatalf("state=%s want %s", task.State, want)
	return Task{}
}
func TestDelayedIndependentAndOwned(t *testing.T) {
	m := browsersession.New()
	owner := testSession(t, m)
	other := testSession(t, m)
	request, cancel := context.WithCancel(owner)
	var calls atomic.Int32
	s := New(func(ctx context.Context) (string, error) { calls.Add(1); return "report", ctx.Err() },
		func(ctx context.Context, id, report string) error {
			if report != "report" {
				return errors.New("bad report")
			}
			return ctx.Err()
		})
	s.Start(context.Background())
	defer s.Stop()
	task, err := s.Schedule(request, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if task.State != Pending || task.Due.Before(time.Now()) {
		t.Fatal(task)
	}
	if _, err = s.Get(other, task.ID); err == nil {
		t.Fatal("cross-session access")
	}
	if len(s.List(other)) != 0 || len(s.List(context.Background())) != 0 {
		t.Fatal("cross-session listing")
	}
	time.Sleep(150 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatal("executed early")
	}
	got := waitState(t, s, owner, task.ID, Completed)
	if got.Report != "report" || calls.Load() != 1 {
		t.Fatal(got, calls.Load())
	}
	if _, err = s.Schedule(context.Background(), time.Second); err == nil {
		t.Fatal("missing session accepted")
	}
	for _, delay := range []time.Duration{0, time.Millisecond, 25 * time.Hour} {
		if _, err = s.Schedule(owner, delay); err == nil {
			t.Fatal("invalid delay accepted", delay)
		}
	}
}
func TestTransitionsAndConcurrentDispatch(t *testing.T) {
	owner := testSession(t, browsersession.New())
	running := make(chan struct{})
	releaseRun := make(chan struct{})
	persisting := make(chan struct{})
	releasePersist := make(chan struct{})
	var calls atomic.Int32
	s := New(func(context.Context) (string, error) {
		calls.Add(1)
		close(running)
		<-releaseRun
		return "result", nil
	},
		func(context.Context, string, string) error { close(persisting); <-releasePersist; return nil })
	s.Start(context.Background())
	defer s.Stop()
	task, err := s.Schedule(owner, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.tasks[task.ID].Due = time.Now().Add(-time.Second)
	s.mu.Unlock()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.dispatch(context.Background()) }()
	}
	wg.Wait()
	select {
	case <-running:
	case <-time.After(time.Second):
		t.Fatal("not running")
	}
	waitState(t, s, owner, task.ID, Running)
	close(releaseRun)
	select {
	case <-persisting:
	case <-time.After(time.Second):
		t.Fatal("not persisting")
	}
	got := waitState(t, s, owner, task.ID, Persisting)
	if got.Report != "result" {
		t.Fatal(got)
	}
	close(releasePersist)
	waitState(t, s, owner, task.ID, Completed)
	if calls.Load() != 1 {
		t.Fatal("duplicate execution", calls.Load())
	}
}
func TestFailuresAndShutdown(t *testing.T) {
	for _, tc := range []struct {
		name    string
		collect Collect
		persist Persist
		report  string
	}{
		{"execution", func(context.Context) (string, error) { return "", errors.New("query failed") }, nil, ""},
		{"persistence", func(context.Context) (string, error) { return "retained", nil }, func(context.Context, string, string) error { return errors.New("xray failed") }, "retained"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := testSession(t, browsersession.New())
			s := New(tc.collect, tc.persist)
			s.Start(context.Background())
			defer s.Stop()
			task, err := s.Schedule(owner, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			s.mu.Lock()
			s.tasks[task.ID].Due = time.Now().Add(-time.Second)
			s.mu.Unlock()
			s.dispatch(context.Background())
			got := waitState(t, s, owner, task.ID, Failed)
			if got.Failure != tc.name || got.Report != tc.report {
				t.Fatal(got)
			}
		})
	}
	started := make(chan struct{})
	s := New(func(ctx context.Context) (string, error) { close(started); <-ctx.Done(); return "", ctx.Err() }, nil)
	s.Start(context.Background())
	owner := testSession(t, browsersession.New())
	task, err := s.Schedule(owner, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.tasks[task.ID].Due = time.Now().Add(-time.Second)
	s.mu.Unlock()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("not started")
	}
	s.Stop()
	got, _ := s.Get(owner, task.ID)
	if got.State != Failed || got.Failure != "execution" {
		t.Fatal(got)
	}
}
