package websrv

import (
	"net/http"
	"slices"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
)

// retryOfLabel names, in a retry's origin, the run on Live it was started from.
const retryOfLabel = "retry_of"

// liveDash is the live dashboard with what its failed steps can be tried again from. The caller holds
// a.mu.
func (a *app) liveDash() ui.DashboardState {
	d := a.dash
	if !a.noFile {
		d.Gorunfile, d.NoNATS = originPath(a.cfgPath), a.nc == nil
	}
	return d
}

// retryHandler tries a server's failed step on Live again, then the steps after it that didn't finish.
// It is a run of its own that moves the same card. What stops it shows on the step, so the page stays put.
func (a *app) retryHandler(w http.ResponseWriter, r *http.Request) {
	card, server := r.URL.Query().Get("run"), r.URL.Query().Get("server")
	if why := a.retry(r, card, server); why != "" {
		a.mu.Lock()
		a.dash.RetryProblem(card, server, why)
		a.mu.Unlock()
	}
	a.pushDashboard()
	w.WriteHeader(http.StatusNoContent)
}

// retry starts the run, or returns why it can't.
func (a *app) retry(r *http.Request, card, server string) string {
	a.mu.Lock()
	path := a.cfgPath
	todo, done := a.dash.Unfinished(card, server)
	var same, checkOnly bool
	if len(todo) > 0 {
		p := a.dash.Processes[card]
		same = p.Origin != nil && path != "" && p.Origin.Gorunfile == originPath(path)
		checkOnly = p.CheckOnly
	}
	a.mu.Unlock()
	switch {
	case len(todo) == 0:
		return "" // someone else just started it: the page shows that
	case !same:
		return "To try this again from here, open the Gorunfile it used first."
	case a.nc == nil:
		return "NATS is not running, so this can't be tried again from here."
	}

	cfg, servers, err := planRetry(a.newConfig(), path, ui.AgainServer{Name: server, Tasks: todo}, done)
	if err != nil {
		return err.Error()
	}
	cfg.Origin = webOrigin(r)
	cfg.Origin.Labels = map[string]string{retryOfLabel: card}
	cfg.CheckOnly = checkOnly
	run := newRunID("web")
	a.mu.Lock()
	started := a.dash.StartRetry(card, server, run) // before the run's first event arrives
	a.mu.Unlock()
	if started {
		a.launchAs(cfg, run, servers)
	}
	return ""
}

// planRetry is planAgain for one server, without running again the steps that are done, though the
// ones to run depend on them.
func planRetry(cfg *gorun.Config, path string, again ui.AgainServer, done []string) (*gorun.Config, []gorun.Server, error) {
	cfg, servers, err := planAgain(cfg, path, []ui.AgainServer{again})
	if err != nil {
		return nil, nil, err
	}
	for name, t := range cfg.Tasks {
		t.DependsOn = slices.DeleteFunc(slices.Clone(t.DependsOn), func(dep string) bool { return slices.Contains(done, dep) })
		cfg.Tasks[name] = t
	}
	return cfg, servers, nil
}

// retryNotStarted puts the steps of a retry that ended before it ran anything back, with the reason.
func (a *app) retryNotStarted(run string, err error) {
	a.mu.Lock()
	was := a.dash.RetryNotStarted(run, err.Error())
	a.mu.Unlock()
	if was {
		a.pushDashboard()
	}
}
