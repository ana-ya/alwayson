// Package scheduler runs bounded, session-owned cluster reports in memory.
package scheduler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/triageagent-dev/alwayson/internal/browsersession"
)

type State string

const (
	Pending    State = "Pending"
	Running    State = "Running"
	Persisting State = "Persisting"
	Completed  State = "Completed"
	Failed     State = "Failed"
)

type Task struct {
	ID      string    `json:"id"`
	Due     time.Time `json:"due"`
	State   State     `json:"state"`
	Report  string    `json:"report,omitempty"`
	Failure string    `json:"failure,omitempty"`
	Error   string    `json:"error,omitempty"`
	owner   string
}

type Collect func(context.Context) (string, error)
type Persist func(context.Context, string, string) error

type Scheduler struct {
	mu      sync.Mutex
	tasks   map[string]*Task
	collect Collect
	persist Persist
	running context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	workers sync.WaitGroup
	active  int
}

func New(collect Collect, persist Persist) *Scheduler {
	return &Scheduler{tasks: map[string]*Task{}, collect: collect, persist: persist}
}
func (s *Scheduler) Schedule(ctx context.Context, delay time.Duration) (Task, error) {
	owner := browsersession.FromContext(ctx)
	if owner == "" {
		return Task{}, fmt.Errorf("browser session required")
	}
	if delay < time.Second || delay > 24*time.Hour {
		return Task{}, fmt.Errorf("delay must be between 1 second and 24 hours")
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Task{}, err
	}
	t := Task{ID: hex.EncodeToString(b[:]), Due: time.Now().UTC().Add(delay), State: Pending, owner: owner}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel == nil || s.running.Err() != nil {
		return Task{}, fmt.Errorf("scheduler is not running")
	}
	if len(s.tasks) >= 100 {
		return Task{}, fmt.Errorf("task capacity reached")
	}
	if _, exists := s.tasks[t.ID]; exists {
		return Task{}, fmt.Errorf("duplicate task ID")
	}
	s.tasks[t.ID] = &t
	return t, nil
}
func (s *Scheduler) List(ctx context.Context) []Task {
	owner := browsersession.FromContext(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Task{}
	if owner != "" {
		for _, t := range s.tasks {
			if t.owner == owner {
				out = append(out, *t)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Due.Before(out[j].Due) })
	return out
}
func (s *Scheduler) Get(ctx context.Context, id string) (Task, error) {
	owner := browsersession.FromContext(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if owner == "" || !ok || t.owner != owner {
		return Task{}, fmt.Errorf("task not found")
	}
	return *t, nil
}
func (s *Scheduler) Start(parent context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.running = ctx
	done := make(chan struct{})
	s.done = done
	go func() {
		defer close(done)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				s.workers.Wait()
				return
			case <-ticker.C:
				s.dispatch(ctx)
			}
		}
	}()
}
func (s *Scheduler) dispatch(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	for _, t := range s.tasks {
		if s.active >= 2 {
			return
		}
		if t.State != Pending || time.Now().Before(t.Due) {
			continue
		}
		t.State = Running
		s.active++
		s.workers.Add(1)
		go s.execute(ctx, t)
	}
}
func (s *Scheduler) execute(parent context.Context, t *Task) {
	defer s.workers.Done()
	defer func() { s.mu.Lock(); s.active--; s.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	var report string
	var err error
	if s.collect == nil {
		err = fmt.Errorf("collector unavailable")
	} else {
		report, err = s.collect(ctx)
	}
	if err != nil {
		s.mu.Lock()
		t.State = Failed
		t.Failure = "execution"
		t.Error = "Cluster report execution failed."
		if ctx.Err() != nil {
			t.Error = ctx.Err().Error()
		}
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	t.Report = report
	t.State = Persisting
	s.mu.Unlock()
	if s.persist == nil {
		err = fmt.Errorf("x-ray unavailable")
	} else {
		err = s.persist(ctx, t.ID, report)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		t.State = Failed
		t.Failure = "persistence"
		t.Error = "X-Ray persistence failed."
		if ctx.Err() != nil {
			t.Error = ctx.Err().Error()
		}
		return
	}
	t.State = Completed
}

// Stop cancels running work and waits for workers. Pending tasks live only in memory.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	if cancel != nil {
		cancel()
	}
	s.mu.Unlock()
	if cancel == nil {
		return
	}
	<-done
	s.mu.Lock()
	if s.done == done {
		s.cancel = nil
	}
	s.mu.Unlock()
}
