package gorun

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestServerErrorEventPublishesTheMessage(t *testing.T) {
	data, err := json.Marshal(ServerErrorEvent{Type: "server_error", GorunUUID: "r1", Server: "web-1", Err: errors.New("dial tcp: connection refused")})
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Error string }
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	if !strings.Contains(got.Error, "connection refused") {
		t.Errorf("published %s, want the error message", data)
	}
}

func TestTaskEventPublishesTheSkipReason(t *testing.T) {
	data, err := json.Marshal(TaskEvent{Type: "task", Task: "deploy", State: TaskSkipped, Err: errors.New("dependency build failed")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"error":"dependency build failed"`) || !strings.Contains(string(data), `"task":"deploy"`) {
		t.Errorf("published %s, want the reason and the task's other fields", data)
	}
}

func TestTaskStateString(t *testing.T) {
	for state, want := range map[TaskState]string{TaskDone: "done", TaskUnchanged: "unchanged", TaskWouldRun: "would run", 42: "state 42"} {
		if got := state.String(); got != want {
			t.Errorf("%d: got %q, want %q", int(state), got, want)
		}
	}
}

func TestTaskEventsCarryTheStart(t *testing.T) {
	var mu sync.Mutex
	starts := map[TaskState]time.Time{}
	cfg := &Config{
		Tasks:   map[string]Task{"a": {Name: "a", Local: true, Cmd: "true"}},
		Servers: []Server{{Name: "here", TaskNames: []string{"a"}}},
		OnEvent: func(ev any) {
			if te, ok := ev.(TaskEvent); ok {
				mu.Lock()
				defer mu.Unlock()
				starts[te.State] = te.StartedAt
			}
		},
	}
	before := time.Now()
	if err := cfg.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := starts[TaskDone]; s.Before(before) || !s.Equal(starts[TaskRunning]) {
		t.Errorf("started = %v, want when it began, the same on every event", starts)
	}
	data, _ := json.Marshal(TaskEvent{State: TaskSkipped})
	if strings.Contains(string(data), "started_at") {
		t.Errorf("a task that never started has a start: %s", data)
	}
}
