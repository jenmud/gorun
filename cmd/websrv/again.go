package websrv

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// failedServers lists the servers a run failed on, each with its tasks that didn't finish:
// failed, skipped or never started.
func failedServers(d *store.RunDetail) []ui.AgainServer {
	var out []ui.AgainServer
	for _, b := range serverBlocks(d) {
		if !b.Failed {
			continue
		}
		s := ui.AgainServer{Name: b.Name}
		for _, t := range d.Tasks { // in the order they ran
			if t.Server != b.Name {
				continue
			}
			switch t.State {
			case store.StateDone, store.StateUnchanged, store.StateWouldRun:
			default:
				s.Tasks = append(s.Tasks, t.Name)
			}
		}
		if len(s.Tasks) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// againFor lists what running d again would run, or says why it can't be run from here.
func (a *app) againFor(d *store.RunDetail) ([]ui.AgainServer, string) {
	a.mu.Lock()
	path := a.cfgPath
	a.mu.Unlock()
	servers := failedServers(d)
	switch {
	case a.noFile || len(servers) == 0:
		return nil, ""
	case !sameGorunfile(d, path):
		return nil, "To run this again from here, open the Gorunfile it used first."
	case a.nc == nil:
		return nil, "NATS is not running, so this can't be run again from here."
	}
	return servers, ""
}

// sameGorunfile reports whether d ran the Gorunfile at path: a task of the same name in another
// one may be a different command.
func sameGorunfile(d *store.RunDetail, path string) bool {
	if d.Origin == nil || d.Origin.Gorunfile == "" || path == "" {
		return false
	}
	return d.Origin.Gorunfile == originPath(path)
}

// originPath is the Gorunfile at path as a run's origin records it.
func originPath(path string) string {
	if _, stored := gorun.StoredName(path); path != "" && !stored {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
	}
	return path
}

// runAgain starts the unfinished tasks of the saved run id again, on the servers it failed on.
func (a *app) runAgain(w http.ResponseWriter, r *http.Request, id, path string) {
	if a.store == nil {
		redirectWith(w, r, "/history", "History is off, so there is no run to run again.", true)
		return
	}
	d, err := a.store.GetRun(r.Context(), id)
	if err != nil || d == nil {
		redirectWith(w, r, "/history", "That run is no longer in the history.", true)
		return
	}
	back := "/history/" + url.PathEscape(id)
	again, why := a.againFor(d)
	if len(again) == 0 {
		if why == "" {
			why = "That run has no failed server to run again."
		}
		redirectWith(w, r, back, why, true)
		return
	}
	cfg, servers, err := planAgain(a.newConfig(), path, again)
	if err != nil {
		redirectWith(w, r, back, err.Error(), true)
		return
	}
	cfg.Origin = webOrigin(r)
	cfg.CheckOnly = d.CheckOnly
	a.launchWeb(w, r, cfg, servers)
}

// runChanges runs for real what the dry run id on Live found to do, on the servers with something to
// change. It takes the dry run's place on the page.
func (a *app) runChanges(w http.ResponseWriter, r *http.Request, id, path string) {
	a.mu.Lock()
	changes, ok := a.dash.Changes(id)
	same := ok && sameGorunfile(&store.RunDetail{Origin: a.dash.Processes[id].Origin}, path)
	a.mu.Unlock()
	why := ""
	switch {
	case !ok:
		why = "That dry run is no longer on this page. Start it again from Run."
	case !same:
		why = "To run these changes from here, open the Gorunfile the dry run used first."
	case len(changes) == 0:
		why = "That dry run found nothing to change."
	}
	if why != "" {
		redirectWith(w, r, "/", why, true)
		return
	}
	cfg, servers, err := planAgain(a.newConfig(), path, changes)
	if err != nil {
		redirectWith(w, r, "/", err.Error(), true)
		return
	}
	cfg.Origin = webOrigin(r)
	a.mu.Lock()
	if !a.isWatchedRun(id) { // that one stays until gorun has looked again
		a.dash.Remove(id)
	}
	a.mu.Unlock()
	a.launchWeb(w, r, cfg, servers)
}

// planAgain loads the saved Gorunfile into cfg and gives each server in again its own tasks to
// run. It fails when a server or task is gone, rather than run part of what was asked.
func planAgain(cfg *gorun.Config, path string, again []ui.AgainServer) (*gorun.Config, []gorun.Server, error) {
	if err := cfg.LoadFile(path); err != nil {
		return nil, nil, err
	}
	cfg.ResolvePaths(filepath.Dir(cfg.Path))
	servers := make([]gorun.Server, 0, len(again))
	for _, want := range again {
		var gone []string
		for _, t := range want.Tasks {
			if _, ok := cfg.Tasks[t]; !ok {
				gone = append(gone, t)
			}
		}
		if len(gone) > 0 {
			return nil, nil, fmt.Errorf("These tasks are no longer in the Gorunfile: %s.", strings.Join(gone, ", "))
		}
		var s gorun.Server
		if i := slices.IndexFunc(cfg.Servers, func(s gorun.Server) bool { return s.Name == want.Name }); i >= 0 {
			s = cfg.Servers[i]
		} else if s = cfg.LocalServer(); s.Name != want.Name {
			return nil, nil, fmt.Errorf("The server %s is no longer in the Gorunfile.", want.Name)
		}
		s.TaskNames = slices.Clone(want.Tasks)
		s, err := cfg.ServerPipeline(s)
		if err != nil {
			return nil, nil, err
		}
		if len(s.Tasks) == 0 {
			return nil, nil, fmt.Errorf("None of its tasks can run on %s any more: a local server runs only tasks marked Local, and other servers only the rest.", s.Name)
		}
		servers = append(servers, s)
	}
	return cfg, servers, nil
}
