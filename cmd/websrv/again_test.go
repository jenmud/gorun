package websrv

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

func TestServerFormsPickTasks(t *testing.T) {
	a, path := newTestApp(t)
	if !strings.Contains(get(t, a, "/config/edit?kind=host&name=local-1").Body.String(), `name="tasks" value="hello"`) {
		t.Error("the edit form doesn't show the server's tasks")
	}
	post(t, a, "/config/add", url.Values{"kind": {"host"}, "name": {"web1"}, "ssh_user": {"u"}, "tasks": {"hello"}, "file": {path}})
	post(t, a, "/config/save", nil)
	for _, s := range a.cfg.Servers {
		if s.Name == "web1" && !slices.Equal(s.TaskNames, []string{"hello"}) {
			t.Errorf("web1's tasks = %v", s.TaskNames)
		}
	}
	if len(a.cfg.Servers) != 2 {
		t.Fatalf("servers = %+v", a.cfg.Servers)
	}
}

// tasks = [] keeps the default list off a server, so an edit that leaves the picker empty keeps it.
func TestEditingAServerKeepsItsEmptyTaskList(t *testing.T) {
	edit := func(body map[string]any, tasks ...string) map[string]any {
		t.Helper()
		form := url.Values{"hostname": {"h"}}
		if tasks != nil {
			form["tasks"] = tasks
		}
		if err := applyEdit(kindHost, body, form); err != nil {
			t.Fatal(err)
		}
		return body
	}
	if _, ok := edit(map[string]any{"tasks": []any{}}, "")["tasks"]; !ok {
		t.Error("an empty list was dropped")
	}
	if _, ok := edit(map[string]any{"tasks": []any{"a"}}, "")["tasks"]; ok {
		t.Error("a cleared picker should remove the list")
	}
	if _, ok := edit(map[string]any{"tasks": []any{"a"}})["tasks"]; !ok {
		t.Error("a form without the field should keep the list")
	}
}

func TestRunNamesServersWithNoTasks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Gorunfile")
	src := "[tasks.up]\ncmd = \"uptime\"\n[servers.hosts.web1]\n[servers.hosts.web1.ssh]\nusername = \"u\"\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := planRun(&gorun.Config{}, path, []string{"web1"}, nil, nil); err == nil || !strings.HasPrefix(err.Error(), "web1 has no tasks yet") {
		t.Errorf("error = %v", err)
	}
	a, _ := newTestApp(t)
	body := get(t, a, "/run?empty=local-1&empty=nope").Body.String()
	if !strings.Contains(body, "/config/edit?kind=host&amp;name=local-1") || strings.Contains(body, "nope") {
		t.Error("the Run page should link to the known server's tasks only")
	}
}

func TestAgainPlansOnlyWhatDidNotFinish(t *testing.T) {
	d := &store.RunDetail{
		Servers:      []string{"bad", "down", "good"},
		ServerErrors: map[string]string{"down": "connection refused"},
		Tasks: []store.TaskDetail{
			{Server: "good", Name: "a", State: store.StateDone},
			{Server: "bad", Name: "a", State: store.StateDone},
			{Server: "bad", Name: "b", State: store.StateFailed},
			{Server: "bad", Name: "c", State: store.StateSkipped},
			{Server: "down", Name: "a", State: store.StatePending},
		},
	}
	again := failedServers(d)
	if len(again) != 2 || again[0].Name != "bad" || !slices.Equal(again[0].Tasks, []string{"b", "c"}) || !slices.Equal(again[1].Tasks, []string{"a"}) {
		t.Fatalf("again = %+v", again)
	}

	path := filepath.Join(t.TempDir(), "Gorunfile")
	src := "[tasks.a]\ncmd = \"true\"\n[tasks.b]\ncmd = \"true\"\n[tasks.c]\ncmd = \"true\"\n" +
		"[servers.hosts.bad]\n[servers.hosts.bad.ssh]\nusername = \"u\"\n[servers.hosts.down]\n[servers.hosts.down.ssh]\nusername = \"u\"\n[servers.hosts.good]\n[servers.hosts.good.ssh]\nusername = \"u\"\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	_, servers, err := planAgain(&gorun.Config{}, path, again)
	if err != nil || len(servers) != 2 || !slices.Equal(servers[0].TaskNames, []string{"b", "c"}) || !slices.Equal(servers[1].TaskNames, []string{"a"}) {
		t.Errorf("servers = %+v, %v", servers, err)
	}
	if _, _, err := planAgain(&gorun.Config{}, path, []ui.AgainServer{{Name: "bad", Tasks: []string{"gone"}}}); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Errorf("a removed task: %v", err)
	}
	if _, _, err := planAgain(&gorun.Config{}, path, []ui.AgainServer{{Name: "gone", Tasks: []string{"a"}}}); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Errorf("a removed server: %v", err)
	}
}

func TestAgainOnlyForTheOpenGorunfile(t *testing.T) {
	d := &store.RunDetail{RunSummary: store.RunSummary{Origin: &store.Origin{Gorunfile: "/a/Gorunfile"}}}
	if !sameGorunfile(d, "/a/Gorunfile") || sameGorunfile(d, "/b/Gorunfile") || sameGorunfile(&store.RunDetail{}, "/a/Gorunfile") {
		t.Error("a run may run again only from the Gorunfile it used")
	}
}

func TestHistoryShowsTheLikelyFix(t *testing.T) {
	a, _ := newTestApp(t)
	ctx := t.Context()
	_ = a.store.CreateRun(ctx, "run-f", "deploy", "box", 1, time.Now())
	_ = a.store.AddServer(ctx, "run-f", "web-1", "10.0.0.1")
	_ = a.store.SetServerError(ctx, "run-f", "web-1", "dial tcp 10.0.0.1:22: connection refused")
	_ = a.store.FinishRun(ctx, "run-f", false, 1, 1, 0, time.Second, time.Now())
	if body := get(t, a, "/history/run-f").Body.String(); !strings.Contains(body, "Likely fix:") || !strings.Contains(body, "check sshd is running") {
		t.Error("the run page has no likely fix")
	}
}
