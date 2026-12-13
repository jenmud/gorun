package websrv

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun/internal/store"
)

func TestSignedOutPagesAreViewOnly(t *testing.T) {
	a, _ := newTestApp(t)
	a.auth = newAuth(context.Background(), "s3cret", "", "", a.store)
	a.applyEvent([]byte(`{"type":"process_started","gorun_uuid":"r1","title":"deploy"}`))
	a.applyEvent([]byte(`{"type":"plan","gorun_uuid":"r1","server":"s1","tasks":["a"]}`))
	a.applyEvent([]byte(`{"type":"process_started","gorun_uuid":"r2","title":"old"}`))
	a.applyEvent([]byte(`{"type":"process_finished","gorun_uuid":"r2","success":true}`))

	body := get(t, a, "/").Body.String()
	for _, want := range []string{`data-can-change="false"`, "view only", `title="Sign in to do this"`, "Running now", "Finished"} {
		if !strings.Contains(body, want) {
			t.Errorf("a signed-out live page does not contain %q", want)
		}
	}
	if strings.Contains(body, `@post(&#39;/clear&#39;)`) || strings.Contains(body, `action="/runs/r1/cancel"`) {
		t.Error("a signed-out live page should not offer Clear finished or Stop")
	}

	// the dashboard pushed to pages: open for those who may change things, locked for the rest
	open, locked := a.hub.addAs(false), a.hub.addAs(true)
	defer a.hub.remove(open)
	defer a.hub.remove(locked)
	a.pushDashboard()
	if o, l := <-open, <-locked; !strings.Contains(o, "/runs/r1/cancel") || strings.Contains(l, "/runs/r1/cancel") {
		t.Error("only pages that may change things should get the Stop button")
	}
}

func TestStatsDataCountsRunsTasksAndPeople(t *testing.T) {
	a, _ := newTestApp(t)
	ctx := context.Background()
	now := time.Now()
	for i, who := range []string{"alice", "bob", "alice"} {
		id := "run-" + who + string(rune('0'+i))
		_ = a.store.CreateRun(ctx, id, "deploy", "box", 1, now.Add(-time.Duration(i+1)*time.Hour))
		_ = a.store.SetRunOrigin(ctx, id, &store.Origin{WebUser: who, Trigger: "web"})
		_ = a.store.AddServer(ctx, id, "web-1", "")
		state, ok := 2, true
		if i == 2 {
			state, ok = 3, false
		}
		_ = a.store.UpsertTask(ctx, id, "web-1", "nginx", state, "", "", "", 0, time.Second)
		_ = a.store.FinishRun(ctx, id, ok, 1, 1-boolInt(ok), 0, time.Duration(i+1)*time.Second, now)
	}

	rec := get(t, a, "/stats/data?range=24h&tz=0")
	var d statsData
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.KPI.Runs != 3 || d.KPI.Failed != 1 || d.KPI.People != 2 || d.KPI.Tasks != 3 || d.KPI.TasksFailed != 1 {
		t.Errorf("kpi = %+v", d.KPI)
	}
	if len(d.Who) != 2 || d.Who[0].Name != "alice" || d.Who[0].Runs != 2 || d.Who[0].Failed != 1 {
		t.Errorf("who = %+v, want alice first with 2 runs, 1 failed", d.Who)
	}
	if len(d.Failures) != 1 || d.Failures[0].Task != "nginx" {
		t.Errorf("failures = %+v", d.Failures)
	}

	rec = get(t, a, "/stats/data?range=24h&who=bob")
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if d.KPI.Runs != 1 || len(d.Options.Who) != 2 {
		t.Errorf("filtered by bob: runs = %d, who options = %v; want 1 run and both people still offered", d.KPI.Runs, d.Options.Who)
	}
	if !strings.Contains(get(t, a, "/stats").Body.String(), `data-panel="servers"`) {
		t.Error("the stats page should have its panels")
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// The Stats page sends the header's time zone by name; an unknown name falls back to the offset.
func TestStatsQueryZone(t *testing.T) {
	now := time.Date(2026, 12, 13, 22, 0, 0, 0, time.UTC)
	r := httptest.NewRequest("GET", "/stats/data?range=24h&tz=600&zone=Australia/Sydney", nil)
	if q := parseStatsQuery(r, now); q.Zone.String() != "Australia/Sydney" {
		t.Errorf("zone = %s, want Australia/Sydney", q.Zone)
	}
	r = httptest.NewRequest("GET", "/stats/data?range=24h&tz=600&zone=Nowhere/Land", nil)
	if _, off := now.In(parseStatsQuery(r, now).Zone).Zone(); off != 600*60 {
		t.Errorf("fallback offset = %d, want %d", off, 600*60)
	}
}
