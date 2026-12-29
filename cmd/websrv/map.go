package websrv

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// The Map page reads the newest mapRuns runs, and lists each server's last mapRecent.
const (
	mapRuns   = 300
	mapRecent = 5
)

// mapPage shows the servers by group; map.js colours them from mapDataHandler.
func (a *app) mapPage(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	d := ui.MapPageData{Loaded: cfg != nil, History: a.store != nil}
	if cfg != nil {
		d.Areas, d.Servers = mapAreas(cfg), len(cfg.Servers)
	}
	a.page(w, r, "Map", "map", ui.MapPage(d))
}

// mapAreas puts each server in the first group it joins, and names it in its other groups.
func mapAreas(cfg *gorun.Config) []ui.MapArea {
	options := serverOptions(cfg)
	area := map[string]*ui.MapArea{}
	for name := range cfg.Groups {
		area[name] = &ui.MapArea{Name: name}
	}
	loose := ui.MapArea{}
	for i, s := range cfg.Servers {
		node := ui.MapServer{ServerOption: options[i], GroupNames: s.Groups, Distro: s.Distro}
		home := &loose
		for _, g := range s.Groups {
			switch {
			case area[g] == nil: // Load refuses a group that isn't there
			case home == &loose:
				home = area[g]
			default:
				area[g].Also = append(area[g].Also, s.Name)
			}
		}
		home.Servers = append(home.Servers, node)
	}
	out := []ui.MapArea{}
	for _, name := range slices.Sorted(maps.Keys(area)) {
		out = append(out, *area[name])
	}
	// the groups with the most in them first, so the map fills from the top
	slices.SortStableFunc(out, func(x, y ui.MapArea) int { return len(y.Servers) - len(x.Servers) })
	if len(loose.Servers) > 0 {
		out = append(out, loose)
	}
	return out
}

// mapServer is how one server is doing: its state, and the runs behind it, newest first.
type mapServer struct {
	State string   `json:"state"` // running, passed, failed or stopped; no entry when it never ran
	Runs  []mapRun `json:"runs"`
}

// mapRun is how one run went on one server.
type mapRun struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	At    int64  `json:"at"` // milliseconds since 1970
	State string `json:"state"`
}

// mapDataHandler answers the Map page with each server's state, by name.
func (a *app) mapDataHandler(w http.ResponseWriter, r *http.Request) {
	d, err := a.mapData(r.Context(), time.Now())
	if err != nil {
		slog.ErrorContext(r.Context(), "map", "error", err)
		http.Error(w, "could not read the history: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(d)
}

func (a *app) mapData(ctx context.Context, now time.Time) (map[string]*mapServer, error) {
	out := map[string]*mapServer{}
	if a.store == nil {
		return out, nil
	}
	runs, err := a.runList(ctx)
	if err != nil {
		return nil, err
	}
	runs = runs[:min(len(runs), mapRuns)]
	ids := make([]string, len(runs))
	for i, r := range runs {
		ids[i] = r.ID
	}
	tasks, servers, err := a.store.RunRows(ctx, ids)
	if err != nil {
		return nil, err
	}
	type key struct{ run, server string }
	tasksOf := map[key][]store.TaskRow{}
	for _, t := range tasks {
		tasksOf[key{t.RunID, t.Server}] = append(tasksOf[key{t.RunID, t.Server}], t)
	}
	serversOf := map[string][]store.ServerRow{}
	for _, s := range servers {
		serversOf[s.RunID] = append(serversOf[s.RunID], s)
	}
	for _, r := range runs {
		for _, s := range serversOf[r.ID] {
			state := serverState(runState(r, now), s, tasksOf[key{r.ID, s.Name}])
			m := out[s.Name]
			if m == nil {
				m = &mapServer{}
				out[s.Name] = m
			}
			// a dry run changes nothing, so it doesn't say how the server is
			if m.State == "" && (!r.CheckOnly || state == "running") {
				m.State = state
			}
			if len(m.Runs) < mapRecent {
				if r.CheckOnly && state == "passed" {
					state = "check"
				}
				m.Runs = append(m.Runs, mapRun{ID: r.ID, Title: r.Title, At: r.StartedAt.UnixMilli(), State: state})
			}
		}
	}
	return out, nil
}

// serverState is how a run went on one of its servers: another server's failure isn't this
// one's, and a server can be done while the run goes on.
func serverState(run string, s store.ServerRow, tasks []store.TaskRow) string {
	if s.Error != "" || slices.ContainsFunc(tasks, func(t store.TaskRow) bool { return t.State == store.StateFailed }) {
		return "failed"
	}
	left := len(tasks) == 0 || slices.ContainsFunc(tasks, func(t store.TaskRow) bool { return t.State < store.StateDone })
	switch {
	case left && run == "running":
		return "running"
	case left && run != "passed" && run != "check": // it ended before this server's turn
		return "stopped"
	}
	return "passed"
}
