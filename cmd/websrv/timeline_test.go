package websrv

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun"
)

func TestTimelineListsRunsOldestFirst(t *testing.T) {
	a, _ := newTestApp(t)
	ctx, now := context.Background(), time.Now()
	_ = a.store.CreateRun(ctx, "new", "going", "box", 1, now.Add(-time.Minute))
	_ = a.store.CreateRun(ctx, "old", "deploy", "box", 1, now.Add(-time.Hour))
	_ = a.store.AddServer(ctx, "old", "web-1", "")
	_ = a.store.FinishRun(ctx, "old", false, 2, 1, 0, 90*time.Second, now)

	var d timelineData
	if err := json.Unmarshal(get(t, a, "/history/timeline").Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Runs) != 2 || d.Runs[0].ID != "old" || d.Runs[1].ID != "new" {
		t.Fatalf("runs = %+v, want old then new", d.Runs)
	}
	if r := d.Runs[0]; r.State != "failed" || r.Took != 90_000 || r.Servers != 1 || r.Failed != 1 {
		t.Errorf("old = %+v", r)
	}
	if r := d.Runs[1]; r.State != "running" || r.Took != 0 {
		t.Errorf("new = %+v", r)
	}
	if !strings.Contains(get(t, a, "/history").Body.String(), `id="timeline"`) {
		t.Error("History should have the timeline")
	}
}

func TestComingRuns(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	night := time.Date(2026, 12, 31, 2, 0, 0, 0, time.UTC)
	schedules := []gorun.Schedule{
		{Name: "nightly", Cron: "0 2 * * *", Target: "@all"}, {Name: "paused", Cron: "0 2 * * *"},
		{Name: "skipped", Cron: "0 2 * * *"}, {Name: "once", At: "2026-12-30T18:00"}, {Name: "far", At: "2027-03-01T00:00"},
	}
	got := comingRuns(schedules, []gorun.ScheduleStatus{
		{Name: "nightly", Next: night}, {Name: "paused", Next: night, Paused: true}, {Name: "skipped", Next: night, SkipNext: true},
		{Name: "once", Next: time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC)}, {Name: "far", Next: time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)},
	}, now)
	times := map[string][]int64{}
	for i, c := range got {
		times[c.Schedule] = append(times[c.Schedule], c.At)
		if i > 0 && c.At < got[i-1].At {
			t.Errorf("%s is out of order", c.Schedule)
		}
	}
	if len(times["nightly"]) != comingEach || times["nightly"][0] != night.UnixMilli() {
		t.Errorf("nightly = %v", times["nightly"])
	}
	if s := times["skipped"]; len(s) != comingEach || s[0] != night.Add(24*time.Hour).UnixMilli() {
		t.Errorf("skipped = %v, want it to start a night later", s)
	}
	if len(times["once"]) != 1 || times["paused"] != nil || times["far"] != nil {
		t.Errorf("got %v, want once a single time, and neither paused nor far", times)
	}
}

func TestMapShowsServersByGroup(t *testing.T) {
	a, path := newTestApp(t)
	src := `[tasks.hello]
cmd = "echo hi"
[server_groups.web]
[server_groups.prod]
[servers]
tasks = ["hello"]
[servers.hosts.web-1]
groups = ["web", "prod"]
[servers.hosts.web-2]
groups = ["web"]
[servers.hosts.loose]
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.loadConfig(path); err != nil {
		t.Fatal(err)
	}
	areas := mapAreas(a.cfg)
	if len(areas) != 3 || areas[0].Name != "web" || len(areas[0].Servers) != 2 || areas[1].Name != "prod" || areas[2].Name != "" {
		t.Fatalf("areas = %+v", areas)
	}
	if len(areas[1].Servers) != 0 || len(areas[1].Also) != 1 || areas[1].Also[0] != "web-1" {
		t.Errorf("prod = %+v, want web-1 drawn in web and named here", areas[1])
	}
	body := get(t, a, "/map").Body.String()
	for _, want := range []string{`data-server="web-1"`, `data-goto="web-1"`, `/run?server=web-1&amp;server=web-2`, "No group"} {
		if !strings.Contains(body, want) {
			t.Errorf("the map lacks %s", want)
		}
	}
	if run := get(t, a, "/run?server=web-2").Body.String(); !strings.Contains(run, `value="web-2" checked`) || strings.Contains(run, `value="web-1" checked`) {
		t.Error("Run should open with only web-2 ticked")
	}
}

func TestMapDataIsPerServer(t *testing.T) {
	a, _ := newTestApp(t)
	ctx, now := context.Background(), time.Now()
	add := func(id string, ago time.Duration, states map[string]int) {
		_ = a.store.CreateRun(ctx, id, id, "box", 1, now.Add(-ago))
		for server, state := range states {
			_ = a.store.AddServer(ctx, id, server, "")
			_ = a.store.UpsertTask(ctx, id, server, "hello", state, "", "", "", 0, time.Second)
		}
	}
	add("deploy", 3*time.Hour, map[string]int{"web-1": 2, "web-2": 3})
	_ = a.store.FinishRun(ctx, "deploy", false, 2, 1, 0, time.Second, now)
	add("dry", 2*time.Hour, map[string]int{"web-2": 5})
	_ = a.store.SetRunCheckOnly(ctx, "dry")
	_ = a.store.FinishRun(ctx, "dry", true, 1, 0, 0, time.Second, now)
	add("going", time.Minute, map[string]int{"db-1": 1, "db-2": 2})

	d, err := a.mapData(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	for server, want := range map[string]string{
		"web-1": "passed", // another server's failure isn't its own
		"web-2": "failed", // a dry run since doesn't clear it
		"db-1":  "running",
		"db-2":  "passed", // done, though the run goes on
	} {
		if d[server] == nil || d[server].State != want {
			t.Errorf("%s = %+v, want %s", server, d[server], want)
		}
	}
	if r := d["web-2"].Runs; len(r) != 2 || r[0].ID != "dry" || r[0].State != "check" || r[1].State != "failed" {
		t.Errorf("web-2's runs = %+v", r)
	}
}
