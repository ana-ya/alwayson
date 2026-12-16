package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/triageagent-dev/alwayson/internal/chat"
	"github.com/triageagent-dev/alwayson/internal/llm"
	"github.com/triageagent-dev/alwayson/internal/scheduler"
)

type schedulingModel struct{}

func (schedulingModel) Generate(_ context.Context, req llm.Request) (llm.Response, error) {
	if len(req.Turns) > 0 && req.Turns[len(req.Turns)-1].Role == "tool" {
		return llm.Response{Text: "Scheduled."}, nil
	}
	return llm.Response{Calls: []llm.ToolCall{{Name: "schedule_cluster_report", Args: map[string]any{"delay_seconds": 1}}}}, nil
}
func sessionClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: 5 * time.Second}
}
func requestBody(t *testing.T, c *http.Client, method, url, body string, want int) string {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != want {
		t.Fatalf("%s: %d %s", url, res.StatusCode, b)
	}
	if strings.Contains(url, "/api/scheduled-tasks") && res.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("missing no-store")
	}
	return string(b)
}
func TestScheduledChatDeliveryAndSessionIsolation(t *testing.T) {
	s := scheduler.New(func(context.Context) (string, error) { return "<script>report</script>", nil },
		func(context.Context, string, string) error { return nil })
	s.Start(context.Background())
	defer s.Stop()
	engine := &chat.Engine{LLM: schedulingModel{}, Tools: &chat.SchedulerTools{Scheduler: s}}
	srv := httptest.NewServer(Handler(Options{Chat: engine, Scheduler: s}))
	defer srv.Close()
	owner, other := sessionClient(t), sessionClient(t)
	requestBody(t, owner, "GET", srv.URL+"/", "", 200)
	stream := requestBody(t, owner, "POST", srv.URL+"/api/chat", `{"messages":[{"role":"user","text":"Cluster report in a second"}]}`, 200)
	var ack struct {
		ID  string `json:"id"`
		Due string `json:"due"`
	}
	for _, line := range strings.Split(stream, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev struct {
			Type      string          `json:"type"`
			Scheduled json.RawMessage `json:"scheduled"`
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) == nil && ev.Type == "scheduled" {
			if err := json.Unmarshal(ev.Scheduled, &ack); err != nil {
				t.Fatal(err)
			}
		}
	}
	if ack.ID == "" || ack.Due == "" {
		t.Fatalf("missing acknowledgement: %s", stream)
	}
	requestBody(t, other, "GET", srv.URL+"/api/scheduled-tasks", "", 401)
	requestBody(t, other, "GET", srv.URL+"/", "", 200)
	if body := requestBody(t, other, "GET", srv.URL+"/api/scheduled-tasks", "", 200); !strings.Contains(body, `"tasks":[]`) {
		t.Fatal(body)
	}
	path := srv.URL + "/api/scheduled-tasks/" + ack.ID
	requestBody(t, other, "GET", path, "", 404)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		body := requestBody(t, owner, "GET", path, "", 200)
		var task scheduler.Task
		if err := json.Unmarshal([]byte(body), &task); err != nil {
			t.Fatal(err)
		}
		if task.State == scheduler.Completed {
			if task.Report != "<script>report</script>" {
				t.Fatal(task)
			}
			list := requestBody(t, owner, "GET", srv.URL+"/api/scheduled-tasks", "", 200)
			if strings.Contains(list, "script") {
				t.Fatal("list includes report")
			}
			// Reusing the same cookie jar represents a reload or reopened page.
			requestBody(t, owner, "GET", srv.URL+"/", "", 200)
			if got := requestBody(t, owner, "GET", path, "", 200); !strings.Contains(got, "report") {
				t.Fatal(got)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(fmt.Sprintf("task %s did not complete", ack.ID))
}
